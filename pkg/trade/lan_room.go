package trade

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/1vk3y/nyxo/pkg/forge"
	"github.com/1vk3y/nyxo/pkg/growth"
	"github.com/1vk3y/nyxo/pkg/sprite"
)

const roomTokenHeader = "X-Nyxo-Room-Token"

// LANHostOptions configures an ephemeral zero-dependency LAN direct trade room.
type LANHostOptions struct {
	ListenAddr string // e.g. ":0" (auto-pick ephemeral port) or "127.0.0.1:0"
	Profile    *growth.Profile
	Registry   *sprite.Registry
	Species    string
	Identity   *forge.CreatorIdentity
	Handle     string
	PacksDir   string
	TradesDir  string
	Timeout    time.Duration
	OnReady    func(connectAddr, roomToken, tradeID string)
}

// LANJoinOptions configures joining a peer's LAN direct trade room.
type LANJoinOptions struct {
	PeerAddr   string // "host:port"
	RoomToken  string
	Profile    *growth.Profile
	Registry   *sprite.Registry
	Species    string
	Identity   *forge.CreatorIdentity
	Handle     string
	PacksDir   string
	TradesDir  string
	HTTPClient *http.Client
}

type lanOfferResponse struct {
	OfferCode string `json:"offer_code"`
}

type lanAcceptRequest struct {
	AcceptCode string `json:"accept_code"`
}

type lanAcceptResponse struct {
	FinalizeCode string `json:"finalize_code"`
}

// HostLANTrade opens a single-use authenticated LAN HTTP trade room that runs
// the full Ed25519 Commit-Reveal 3-step protocol automatically with one peer.
func HostLANTrade(ctx context.Context, opts LANHostOptions) (*TradeResult, error) {
	if opts.Profile == nil || opts.Registry == nil || opts.Identity == nil {
		return nil, fmt.Errorf("missing required LAN host dependencies")
	}
	species := strings.TrimSpace(opts.Species)
	if species == "" {
		species = opts.Profile.ActiveSpecies
	}
	theme, ok := opts.Registry.Get(species)
	if !ok {
		return nil, fmt.Errorf("unknown species %q", species)
	}
	now := time.Now().UTC()
	offerCode, sess, err := CreateOffer(opts.Profile, species, theme, opts.Identity, opts.Handle, opts.TradesDir, now)
	if err != nil {
		return nil, err
	}

	roomToken, err := generateRoomToken(6)
	if err != nil {
		return nil, err
	}
	listenAddr := strings.TrimSpace(opts.ListenAddr)
	if listenAddr == "" {
		listenAddr = ":0"
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("listen LAN trade room: %w", err)
	}
	defer ln.Close()

	_, port, _ := net.SplitHostPort(ln.Addr().String())
	hostIP := detectLANIPv4()
	if strings.HasPrefix(listenAddr, "127.0.0.1:") {
		hostIP = "127.0.0.1"
	}
	connectAddr := net.JoinHostPort(hostIP, port)

	var (
		mu            sync.Mutex
		completed     bool
		cachedAccHash string
		cachedFinCode string
		resultCh      = make(chan *TradeResult, 1)
	)

	checkAuth := func(r *http.Request) bool {
		got := strings.ToUpper(strings.TrimSpace(r.Header.Get(roomTokenHeader)))
		return subtle.ConstantTimeCompare([]byte(got), []byte(roomToken)) == 1
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/offer", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !checkAuth(r) {
			http.Error(w, "invalid room token", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(lanOfferResponse{OfferCode: offerCode})
	})

	mux.HandleFunc("/v1/accept", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !checkAuth(r) {
			http.Error(w, "invalid room token", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		body, rerr := io.ReadAll(io.LimitReader(r.Body, MaxCodePayloadBytes*2))
		if rerr != nil {
			http.Error(w, "read body failed", http.StatusBadRequest)
			return
		}
		var req lanAcceptRequest
		if jerr := json.Unmarshal(body, &req); jerr != nil || strings.TrimSpace(req.AcceptCode) == "" {
			http.Error(w, "invalid accept payload", http.StatusBadRequest)
			return
		}
		var acceptPreview AcceptEnvelope
		if derr := decodeTradeCode(req.AcceptCode, PrefixAccept, &acceptPreview); derr != nil {
			http.Error(w, "invalid accept code", http.StatusBadRequest)
			return
		}
		// Enforce that this LAN room ONLY settles its own active TradeID (never arbitrary global sessions!).
		if subtle.ConstantTimeCompare([]byte(acceptPreview.TradeID), []byte(sess.TradeID)) != 1 {
			http.Error(w, "accept trade_id does not match this LAN room", http.StatusForbidden)
			return
		}
		accDigest, _ := envelopeDigest(acceptPreview)
		if completed {
			if accDigest != "" && subtle.ConstantTimeCompare([]byte(accDigest), []byte(cachedAccHash)) == 1 && cachedFinCode != "" {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(lanAcceptResponse{FinalizeCode: cachedFinCode})
				return
			}
			http.Error(w, "trade already finalized", http.StatusConflict)
			return
		}
		finCode, res, cerr := CompleteTrade(req.AcceptCode, opts.Profile, opts.Registry, opts.PacksDir, opts.Identity, opts.TradesDir, time.Now().UTC())
		if cerr != nil {
			http.Error(w, cerr.Error(), http.StatusBadRequest)
			return
		}
		completed = true
		cachedAccHash = accDigest
		cachedFinCode = finCode
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(lanAcceptResponse{FinalizeCode: finCode})
		select {
		case resultCh <- res:
		default:
		}
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if serr := srv.Serve(ln); serr != nil && serr != http.ErrServerClosed {
			errCh <- serr
		}
	}()

	if opts.OnReady != nil {
		opts.OnReady(connectAddr, roomToken, sess.TradeID)
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	shutdown := func() {
		shCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}

	select {
	case res := <-resultCh:
		// Give the HTTP response a brief moment to flush cleanly before closing.
		time.Sleep(150 * time.Millisecond)
		shutdown()
		return res, nil
	case serr := <-errCh:
		shutdown()
		return nil, serr
	case <-timer.C:
		shutdown()
		return nil, fmt.Errorf("LAN trade room timed out waiting for a peer (%s)", timeout)
	case <-ctx.Done():
		shutdown()
		return nil, ctx.Err()
	}
}

// JoinLANTrade connects to a peer's LAN direct trade room and executes the
// full Ed25519 Commit-Reveal exchange in a single automated round-trip.
func JoinLANTrade(ctx context.Context, opts LANJoinOptions) (*TradeResult, error) {
	if opts.Profile == nil || opts.Registry == nil || opts.Identity == nil {
		return nil, fmt.Errorf("missing required LAN join dependencies")
	}
	peerAddr := strings.TrimSpace(opts.PeerAddr)
	if peerAddr == "" {
		return nil, fmt.Errorf("peer address is required (e.g. 192.168.1.10:51234)")
	}
	baseURL := peerAddr
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		baseURL = "http://" + baseURL
	}
	baseURL = strings.TrimRight(baseURL, "/")
	token := strings.ToUpper(strings.TrimSpace(opts.RoomToken))
	if token == "" {
		return nil, fmt.Errorf("room token (--code) is required")
	}

	species := strings.TrimSpace(opts.Species)
	if species == "" {
		species = opts.Profile.ActiveSpecies
	}
	theme, ok := opts.Registry.Get(species)
	if !ok {
		return nil, fmt.Errorf("unknown species %q", species)
	}

	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}

	// 1. Fetch Alice's signed NXO1 offer code.
	reqOffer, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/v1/offer", nil)
	if err != nil {
		return nil, err
	}
	reqOffer.Header.Set(roomTokenHeader, token)
	respOffer, err := client.Do(reqOffer)
	if err != nil {
		return nil, fmt.Errorf("connect to LAN trade room %s: %w", peerAddr, err)
	}
	defer respOffer.Body.Close()
	if respOffer.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(respOffer.Body, 512))
		return nil, fmt.Errorf("peer rejected offer fetch (HTTP %d): %s", respOffer.StatusCode, strings.TrimSpace(string(msg)))
	}
	var offerResp lanOfferResponse
	if err := json.NewDecoder(io.LimitReader(respOffer.Body, MaxCodePayloadBytes*2)).Decode(&offerResp); err != nil {
		return nil, fmt.Errorf("decode offer response: %w", err)
	}

	// 2. Verify Alice's offer & generate Bob's signed NXA1 accept code.
	now := time.Now().UTC()
	acceptCode, _, _, err := AcceptOffer(offerResp.OfferCode, opts.Profile, species, theme, opts.Identity, opts.Handle, opts.TradesDir, now)
	if err != nil {
		return nil, err
	}

	// 3. Submit NXA1 to Alice and receive Alice's signed NXF1 finalize code (revealing nonce_a).
	payload, _ := json.Marshal(lanAcceptRequest{AcceptCode: acceptCode})
	reqAcc, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/accept", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	reqAcc.Header.Set("Content-Type", "application/json")
	reqAcc.Header.Set(roomTokenHeader, token)
	respAcc, err := client.Do(reqAcc)
	if err != nil {
		return nil, fmt.Errorf("submit accept code to %s: %w", peerAddr, err)
	}
	defer respAcc.Body.Close()
	if respAcc.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(respAcc.Body, 512))
		return nil, fmt.Errorf("peer rejected accept (HTTP %d): %s", respAcc.StatusCode, strings.TrimSpace(string(msg)))
	}
	var accResp lanAcceptResponse
	if err := json.NewDecoder(io.LimitReader(respAcc.Body, MaxCodePayloadBytes*2)).Decode(&accResp); err != nil {
		return nil, fmt.Errorf("decode finalize response: %w", err)
	}

	// 4. Cryptographically verify SHA256(nonce_a) == commit_a and finish trade locally!
	return FinishTrade(accResp.FinalizeCode, opts.Profile, opts.Registry, opts.PacksDir, opts.TradesDir, time.Now().UTC())
}

func generateRoomToken(length int) (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // omit ambiguous 0/O/1/I
	b := make([]byte, length)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	out := make([]byte, length)
	for i := 0; i < length; i++ {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out), nil
}

func detectLANIPv4() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			if v4 := ip.To4(); v4 != nil && !v4.IsLinkLocalUnicast() {
				return v4.String()
			}
		}
	}
	return "127.0.0.1"
}
