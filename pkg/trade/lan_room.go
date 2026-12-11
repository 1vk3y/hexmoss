package trade

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/1vk3y/nyxo/pkg/forge"
	"github.com/1vk3y/nyxo/pkg/growth"
	"github.com/1vk3y/nyxo/pkg/sprite"
)

const (
	roomTokenHeader      = "X-Nyxo-Room-Token"
	lanCertPinBytes      = 12 // 96-bit SHA-256 fingerprint of ephemeral TLS cert
	lanCertPinHexLen     = lanCertPinBytes * 2
	lanRoomSecretLen     = 6
	lanRedirectBlockText = "refusing redirect on authenticated LAN trade request"
)

// LANHostOptions configures an ephemeral zero-dependency LAN direct trade room.
type LANHostOptions struct {
	ListenAddr  string // e.g. ":0" (auto-pick ephemeral port) or "127.0.0.1:0"
	Profile     *growth.Profile
	ProfilePath string // when set, reloads & atomically saves profile.json under lock BEFORE committing/replying
	Registry    *sprite.Registry
	Species     string
	Identity    *forge.CreatorIdentity
	Handle      string
	PacksDir    string
	TradesDir   string
	Timeout     time.Duration
	OnReady     func(connectAddr, roomToken, tradeID string)
}

// LANJoinOptions configures joining a peer's LAN direct trade room.
type LANJoinOptions struct {
	PeerAddr    string // "host:port"
	RoomToken   string // "<6-char-secret>-<24-hex-cert-pin>" printed by HostLANTrade
	Profile     *growth.Profile
	ProfilePath string // when set, reloads & atomically saves profile.json under lock BEFORE committing session
	Registry    *sprite.Registry
	Species     string
	Identity    *forge.CreatorIdentity
	Handle      string
	PacksDir    string
	TradesDir   string
	HTTPClient  *http.Client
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

func generateEphemeralLANTLS(hostIP string) (tls.Certificate, []byte, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("generate ephemeral LAN TLS key: %w", err)
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("generate TLS serial: %w", err)
	}
	now := time.Now().UTC()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			CommonName: "nyxo-lan-trade",
		},
		NotBefore:             now.Add(-5 * time.Minute),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	if ip := net.ParseIP(hostIP); ip != nil {
		tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
	}
	if hostIP != "127.0.0.1" {
		tmpl.IPAddresses = append(tmpl.IPAddresses, net.ParseIP("127.0.0.1"))
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, nil, fmt.Errorf("create ephemeral LAN TLS cert: %w", err)
	}
	sum := sha256.Sum256(der)
	pin := make([]byte, lanCertPinBytes)
	copy(pin, sum[:lanCertPinBytes])
	cert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}
	return cert, pin, nil
}

// ParseLANPairingToken splits "<ROOM_SECRET>-<CERT_FP_HEX>" into its room
// secret and pinned TLS server certificate fingerprint bytes.
func parseLANPairingToken(raw string) (secret string, pin []byte, err error) {
	cleaned := strings.ToUpper(strings.TrimSpace(raw))
	parts := strings.SplitN(cleaned, "-", 2)
	if len(parts) != 2 || len(parts[0]) < 4 || len(parts[1]) != lanCertPinHexLen {
		return "", nil, fmt.Errorf("invalid LAN pairing code format (expected <SECRET>-<24-HEX-FINGERPRINT>)")
	}
	fp, decErr := hex.DecodeString(parts[1])
	if decErr != nil || len(fp) != lanCertPinBytes {
		return "", nil, fmt.Errorf("invalid LAN pairing code certificate fingerprint")
	}
	return parts[0], fp, nil
}

func refuseLANRedirect(req *http.Request, via []*http.Request) error {
	return fmt.Errorf("%s", lanRedirectBlockText)
}

func buildPinnedLANHTTPClient(base *http.Client, expectedPin []byte) *http.Client {
	tlsCfg := &tls.Config{
		MinVersion: tls.VersionTLS13,
		// Self-signed ephemeral peer certificate is authenticated exclusively by
		// constant-time pinning against the out-of-band pairing code fingerprint.
		InsecureSkipVerify: true,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return fmt.Errorf("LAN peer presented no TLS certificate")
			}
			sum := sha256.Sum256(rawCerts[0])
			if subtle.ConstantTimeCompare(sum[:lanCertPinBytes], expectedPin) != 1 {
				return fmt.Errorf("LAN peer TLS certificate fingerprint mismatch (possible MITM rejected)")
			}
			return nil
		},
	}
	if base != nil {
		cloned := *base
		cloned.CheckRedirect = refuseLANRedirect
		if tr, ok := base.Transport.(*http.Transport); ok && tr != nil {
			trCopy := tr.Clone()
			trCopy.TLSClientConfig = tlsCfg
			cloned.Transport = trCopy
		} else if base.Transport == nil {
			cloned.Transport = &http.Transport{
				TLSClientConfig:     tlsCfg,
				TLSHandshakeTimeout: 10 * time.Second,
			}
		}
		return &cloned
	}
	return &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: refuseLANRedirect,
		Transport: &http.Transport{
			TLSClientConfig:     tlsCfg,
			TLSHandshakeTimeout: 10 * time.Second,
		},
	}
}

// HostLANTrade opens a single-use TLS 1.3 authenticated LAN trade room that runs
// the full Ed25519 Commit-Reveal 3-step protocol automatically with one peer.
// When opts.ProfilePath is set, the host reloads the latest profile.json under
// the cross-process lock, applies & persists the trade atomically, and commits
// the session BEFORE sending the FinalizeCode response.
func HostLANTrade(ctx context.Context, opts LANHostOptions) (*TradeResult, error) {
	if opts.Registry == nil || opts.Identity == nil {
		return nil, fmt.Errorf("missing required LAN host dependencies")
	}
	initialProf := opts.Profile
	if initialProf == nil && strings.TrimSpace(opts.ProfilePath) != "" {
		loaded, err := growth.LoadProfile(opts.ProfilePath)
		if err != nil {
			return nil, fmt.Errorf("load host profile: %w", err)
		}
		initialProf = loaded
	}
	if initialProf == nil {
		return nil, fmt.Errorf("missing required LAN host profile")
	}
	species := strings.TrimSpace(opts.Species)
	if species == "" {
		species = initialProf.ActiveSpecies
	}
	theme, ok := opts.Registry.Get(species)
	if !ok {
		return nil, fmt.Errorf("unknown species %q", species)
	}
	now := time.Now().UTC()
	offerCode, sess, err := CreateOffer(initialProf, species, theme, opts.Identity, opts.Handle, opts.TradesDir, now)
	if err != nil {
		return nil, err
	}

	roomSecret, err := generateRoomToken(lanRoomSecretLen)
	if err != nil {
		return nil, err
	}
	listenAddr := strings.TrimSpace(opts.ListenAddr)
	if listenAddr == "" {
		listenAddr = ":0"
	}
	rawLn, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, fmt.Errorf("listen LAN trade room: %w", err)
	}
	defer rawLn.Close()

	_, port, _ := net.SplitHostPort(rawLn.Addr().String())
	hostIP := detectLANIPv4()
	if strings.HasPrefix(listenAddr, "127.0.0.1:") {
		hostIP = "127.0.0.1"
	}
	connectAddr := net.JoinHostPort(hostIP, port)

	cert, certPin, err := generateEphemeralLANTLS(hostIP)
	if err != nil {
		return nil, err
	}
	pairingToken := fmt.Sprintf("%s-%s", roomSecret, strings.ToUpper(hex.EncodeToString(certPin)))
	tlsLn := tls.NewListener(rawLn, &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS13,
	})

	var (
		mu            sync.Mutex
		completed     bool
		cachedAccHash string
		cachedFinCode string
		cachedResult  *TradeResult
		graceTimer    *time.Timer
		resultCh      = make(chan *TradeResult, 1)
	)

	signalDone := func(res *TradeResult) {
		if res == nil {
			return
		}
		select {
		case resultCh <- res:
		default:
		}
	}

	writeFinalizeResp := func(w http.ResponseWriter, r *http.Request, finCode string, res *TradeResult) {
		payload, _ := json.Marshal(lanAcceptResponse{FinalizeCode: finCode})
		payload = append(payload, '\n')
		w.Header().Set("Content-Type", "application/json")
		_, werr := w.Write(payload)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// Only start a fallback shutdown grace timer when the response bytes were
		// actually written cleanly to a live peer connection. If the write failed
		// (disconnect mid-response), keep the room open so the peer can reconnect
		// and retrieve cachedFinCode idempotently!
		if werr == nil && r.Context().Err() == nil {
			if graceTimer != nil {
				graceTimer.Stop()
			}
			graceTimer = time.AfterFunc(2*time.Second, func() {
				signalDone(res)
			})
		}
	}

	checkAuth := func(r *http.Request) bool {
		got := strings.ToUpper(strings.TrimSpace(r.Header.Get(roomTokenHeader)))
		return subtle.ConstantTimeCompare([]byte(got), []byte(roomSecret)) == 1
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
				writeFinalizeResp(w, r, cachedFinCode, cachedResult)
				return
			}
			http.Error(w, "trade already finalized", http.StatusConflict)
			return
		}

		var (
			finCode string
			res     *TradeResult
			cerr    error
		)
		if strings.TrimSpace(opts.ProfilePath) != "" {
			var updatedProf *growth.Profile
			finCode, res, updatedProf, cerr = CompleteTradeToProfile(req.AcceptCode, opts.ProfilePath, opts.Registry, opts.PacksDir, opts.Identity, opts.TradesDir, time.Now().UTC())
			if cerr == nil && opts.Profile != nil && updatedProf != nil {
				*opts.Profile = *updatedProf
			}
		} else {
			finCode, res, cerr = CompleteTrade(req.AcceptCode, opts.Profile, opts.Registry, opts.PacksDir, opts.Identity, opts.TradesDir, time.Now().UTC())
		}
		if cerr != nil {
			http.Error(w, cerr.Error(), http.StatusBadRequest)
			return
		}

		completed = true
		cachedAccHash = accDigest
		cachedFinCode = finCode
		cachedResult = res
		writeFinalizeResp(w, r, finCode, res)
	})

	mux.HandleFunc("/v1/ack", func(w http.ResponseWriter, r *http.Request) {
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
		if !completed || cachedResult == nil {
			http.Error(w, "trade not finalized yet", http.StatusConflict)
			return
		}
		if graceTimer != nil {
			graceTimer.Stop()
		}
		w.WriteHeader(http.StatusNoContent)
		signalDone(cachedResult)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if serr := srv.Serve(tlsLn); serr != nil && serr != http.ErrServerClosed {
			errCh <- serr
		}
	}()

	if opts.OnReady != nil {
		opts.OnReady(connectAddr, pairingToken, sess.TradeID)
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()

	shutdown := func() {
		mu.Lock()
		if graceTimer != nil {
			graceTimer.Stop()
		}
		mu.Unlock()
		shCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shCtx)
	}

	select {
	case res := <-resultCh:
		shutdown()
		return res, nil
	case serr := <-errCh:
		shutdown()
		return nil, serr
	case <-timer.C:
		mu.Lock()
		res := cachedResult
		mu.Unlock()
		shutdown()
		if res != nil {
			return res, nil
		}
		return nil, fmt.Errorf("LAN trade room timed out waiting for a peer (%s)", timeout)
	case <-ctx.Done():
		shutdown()
		return nil, ctx.Err()
	}
}

// JoinLANTrade connects to a peer's TLS 1.3 LAN direct trade room, verifies the
// peer's ephemeral TLS certificate fingerprint from RoomToken before transmitting
// the room secret, refuses any HTTP redirects, and executes the full Ed25519
// Commit-Reveal exchange with atomic profile persistence.
func JoinLANTrade(ctx context.Context, opts LANJoinOptions) (*TradeResult, error) {
	if opts.Registry == nil || opts.Identity == nil {
		return nil, fmt.Errorf("missing required LAN join dependencies")
	}
	initialProf := opts.Profile
	if initialProf == nil && strings.TrimSpace(opts.ProfilePath) != "" {
		loaded, err := growth.LoadProfile(opts.ProfilePath)
		if err != nil {
			return nil, fmt.Errorf("load joiner profile: %w", err)
		}
		initialProf = loaded
	}
	if initialProf == nil {
		return nil, fmt.Errorf("missing required LAN join profile")
	}

	peerAddr := strings.TrimSpace(opts.PeerAddr)
	if peerAddr == "" {
		return nil, fmt.Errorf("peer address is required (e.g. 192.168.1.10:51234)")
	}
	if strings.HasPrefix(strings.ToLower(peerAddr), "http://") {
		return nil, fmt.Errorf("plaintext http:// LAN trade rooms are not allowed; use TLS peer host:port")
	}
	baseURL := peerAddr
	if !strings.HasPrefix(strings.ToLower(baseURL), "https://") {
		baseURL = "https://" + baseURL
	}
	parsedBase, err := url.Parse(baseURL)
	if err != nil || parsedBase.Host == "" || !strings.EqualFold(parsedBase.Scheme, "https") {
		return nil, fmt.Errorf("invalid LAN peer address %q", peerAddr)
	}
	baseURL = strings.TrimRight(parsedBase.String(), "/")

	roomSecret, expectedPin, err := parseLANPairingToken(opts.RoomToken)
	if err != nil {
		return nil, err
	}

	species := strings.TrimSpace(opts.Species)
	if species == "" {
		species = initialProf.ActiveSpecies
	}
	theme, ok := opts.Registry.Get(species)
	if !ok {
		return nil, fmt.Errorf("unknown species %q", species)
	}

	client := buildPinnedLANHTTPClient(opts.HTTPClient, expectedPin)

	// 1. Fetch Alice's signed NXO1 offer code over pinned TLS 1.3.
	reqOffer, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/v1/offer", nil)
	if err != nil {
		return nil, err
	}
	reqOffer.Header.Set(roomTokenHeader, roomSecret)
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
	acceptCode, _, _, err := AcceptOffer(offerResp.OfferCode, initialProf, species, theme, opts.Identity, opts.Handle, opts.TradesDir, now)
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
	reqAcc.Header.Set(roomTokenHeader, roomSecret)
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

	// 4. Cryptographically verify SHA256(nonce_a) == commit_a and finish trade atomically!
	var finalRes *TradeResult
	if strings.TrimSpace(opts.ProfilePath) != "" {
		res, updatedProf, ferr := FinishTradeToProfile(accResp.FinalizeCode, opts.ProfilePath, opts.Registry, opts.PacksDir, opts.TradesDir, time.Now().UTC())
		if ferr != nil {
			return nil, ferr
		}
		if opts.Profile != nil && updatedProf != nil {
			*opts.Profile = *updatedProf
		}
		finalRes = res
	} else {
		res, ferr := FinishTrade(accResp.FinalizeCode, opts.Profile, opts.Registry, opts.PacksDir, opts.TradesDir, time.Now().UTC())
		if ferr != nil {
			return nil, ferr
		}
		finalRes = res
	}

	// 5. Acknowledge receipt to host so the LAN room can close immediately (best-effort).
	if reqAck, aerr := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/v1/ack", nil); aerr == nil {
		reqAck.Header.Set(roomTokenHeader, roomSecret)
		if respAck, derr := client.Do(reqAck); derr == nil && respAck != nil {
			_ = respAck.Body.Close()
		}
	}
	return finalRes, nil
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
