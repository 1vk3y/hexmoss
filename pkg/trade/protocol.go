package trade

import (
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/1vk3y/hexmoss/pkg/adapter"
	"github.com/1vk3y/hexmoss/pkg/forge"
	"github.com/1vk3y/hexmoss/pkg/growth"
	"github.com/1vk3y/hexmoss/pkg/sprite"
)

const (
	ProtocolVersion           = 1
	PrefixOffer               = "HMO1."
	PrefixAccept              = "HMA1."
	PrefixFinalize            = "HMF1."
	MaxCodePayloadBytes       = 384 * 1024
	TradeSessionTTL           = 7 * 24 * time.Hour
	TradeLinkBonusXP          = 120
	BaseChromaPermille        = 120 // 12.0% base Chroma mutation probability
	CrossElementBonusPermille = 80  // +8.0% (20.0% total) when trading across different elements
)

// DefaultTradesDir returns ~/.cache/hexmoss/trades where pending Commit-Reveal
// trade sessions are stored atomically with 0600 permissions.
func DefaultTradesDir() string {
	return filepath.Join(filepath.Dir(adapter.DefaultStatePath()), "trades")
}

// CreatureSnapshot is the cryptographically signed payload representing one
// creature specimen transferred across an end-to-end Hexmoss trade.
type CreatureSnapshot struct {
	Species         string           `json:"species"`
	DisplayName     string           `json:"display_name,omitempty"`
	Nickname        string           `json:"nickname,omitempty"`
	Personality     string           `json:"personality,omitempty"`
	Element         string           `json:"element,omitempty"`
	Level           int              `json:"level"`
	XP              int              `json:"xp"`
	TotalXP         int              `json:"total_xp"`
	Stage           int              `json:"stage"`
	UnlockedStages  []int            `json:"unlocked_stages,omitempty"`
	Nutrients       growth.Nutrients `json:"nutrients,omitempty"`
	ActiveDays      int              `json:"active_days,omitempty"`
	Chroma          bool             `json:"chroma,omitempty"`
	ChromaHueShift  int              `json:"chroma_hue_shift,omitempty"`
	OriginalTrainer string           `json:"original_trainer,omitempty"`
	TradeCount      int              `json:"trade_count,omitempty"`
	CreatorHandle   string           `json:"creator_handle,omitempty"`
	CreatorTag      string           `json:"creator_tag,omitempty"`
	GenomeHash      string           `json:"genome_hash,omitempty"`
	CustomPackJSON  []byte           `json:"custom_pack_json,omitempty"`
}

// OfferEnvelope is Step 1 (Alice -> Bob): commits to SHA256(nonce_a) and signs Alice's creature.
type OfferEnvelope struct {
	Version    int              `json:"version"`
	TradeID    string           `json:"trade_id"`
	CommitA    string           `json:"commit_a"`
	FromHandle string           `json:"from_handle"`
	FromPubKey string           `json:"from_pubkey"`
	Creature   CreatureSnapshot `json:"creature"`
	CreatedAt  string           `json:"created_at"`
	Signature  string           `json:"signature,omitempty"`
}

// AcceptEnvelope is Step 2 (Bob -> Alice): locks in Bob's nonce_b and signs Bob's creature.
type AcceptEnvelope struct {
	Version    int              `json:"version"`
	TradeID    string           `json:"trade_id"`
	CommitA    string           `json:"commit_a"`
	NonceB     string           `json:"nonce_b"`
	FromHandle string           `json:"from_handle"`
	FromPubKey string           `json:"from_pubkey"`
	Creature   CreatureSnapshot `json:"creature"`
	CreatedAt  string           `json:"created_at"`
	Signature  string           `json:"signature,omitempty"`
}

// FinalizeEnvelope is Step 3 (Alice -> Bob): reveals nonce_a bound cryptographically
// to both parties' public keys, nonce_b, and the exact offer & accept digests so a
// finalize code can NEVER be replayed across different responders or accept envelopes.
type FinalizeEnvelope struct {
	Version         int    `json:"version"`
	TradeID         string `json:"trade_id"`
	NonceA          string `json:"nonce_a"`
	NonceB          string `json:"nonce_b"`
	OfferDigest     string `json:"offer_digest"`
	AcceptDigest    string `json:"accept_digest"`
	FromHandle      string `json:"from_handle"`
	FromPubKey      string `json:"from_pubkey"`
	ResponderPubKey string `json:"responder_pubkey"`
	CreatedAt       string `json:"created_at"`
	Signature       string `json:"signature,omitempty"`
}

// TradeSession stores local pending/settling/completed Commit-Reveal state per trade_id.
type TradeSession struct {
	Version           int              `json:"version"`
	TradeID           string           `json:"trade_id"`
	Role              string           `json:"role"`   // "initiator" | "responder"
	Status            string           `json:"status"` // "pending" | "accepted" | "settling" | "completed"
	CommitA           string           `json:"commit_a"`
	NonceA            string           `json:"nonce_a,omitempty"`
	NonceB            string           `json:"nonce_b,omitempty"`
	OfferDigest       string           `json:"offer_digest,omitempty"`
	AcceptDigest      string           `json:"accept_digest,omitempty"`
	OfferCode         string           `json:"offer_code,omitempty"`
	AcceptCode        string           `json:"accept_code,omitempty"`
	FinalCode         string           `json:"final_code,omitempty"`
	DeliveryConfirmed bool             `json:"delivery_confirmed,omitempty"`
	SettledResult     *TradeResult     `json:"settled_result,omitempty"`
	MyHandle          string           `json:"my_handle"`
	MyPubKey          string           `json:"my_pubkey"`
	MyCreature        CreatureSnapshot `json:"my_creature"`
	PeerHandle        string           `json:"peer_handle,omitempty"`
	PeerPubKey        string           `json:"peer_pubkey,omitempty"`
	PeerCreature      CreatureSnapshot `json:"peer_creature,omitempty"`
	TradeSeedHex      string           `json:"trade_seed_hex,omitempty"`
	CreatedAt         time.Time        `json:"created_at"`
	CompletedAt       time.Time        `json:"completed_at,omitempty"`
}

// MutationOutcome describes the deterministic mutation and link resonance
// derived from the shared Commit-Reveal trade seed.
type MutationOutcome struct {
	TradeSeedHex      string `json:"trade_seed_hex"`
	RollPermille      int    `json:"roll_permille"`
	ThresholdPermille int    `json:"threshold_permille"`
	CrossElementBonus bool   `json:"cross_element_bonus"`
	ChromaTriggered   bool   `json:"chroma_triggered"`
	ChromaHueShift    int    `json:"chroma_hue_shift"`
	BonusXP           int    `json:"bonus_xp"`
	MutationTag       string `json:"mutation_tag"`
	EvolutionReadyTo  int    `json:"evolution_ready_to,omitempty"`
}

// TradeResult summarizes the outcome of a finalized signed trade on one side.
type TradeResult struct {
	TradeID          string                  `json:"trade_id"`
	Role             string                  `json:"role"`
	SentSpecies      string                  `json:"sent_species"`
	ReceivedSpecies  string                  `json:"received_species"`
	ReceivedName     string                  `json:"received_name"`
	OriginalTrainer  string                  `json:"original_trainer"`
	PeerHandle       string                  `json:"peer_handle"`
	InstalledPack    string                  `json:"installed_pack,omitempty"`
	Mutation         MutationOutcome         `json:"mutation"`
	LeveledUp        bool                    `json:"leveled_up"`
	NewLevel         int                     `json:"new_level"`
	PendingEvolution int                     `json:"pending_evolution,omitempty"`
	NewAchievements  []growth.AchievementDef `json:"new_achievements,omitempty"`
}

// ComputeCommit returns the SHA-256 hex commitment for a trade nonce.
func ComputeCommit(nonce string) string {
	sum := sha256.Sum256([]byte("hexmoss-commit-v1:" + strings.TrimSpace(nonce)))
	return hex.EncodeToString(sum[:])
}

// DeriveTradeSeed combines both nonces, the trade ID, and both genome hashes
// into an unmanipulable 256-bit trade seed.
func DeriveTradeSeed(tradeID, nonceA, nonceB, genomeA, genomeB string) [32]byte {
	payload := strings.Join([]string{
		"hexmoss-trade-seed-v1",
		strings.TrimSpace(tradeID),
		strings.TrimSpace(nonceA),
		strings.TrimSpace(nonceB),
		strings.TrimSpace(genomeA),
		strings.TrimSpace(genomeB),
	}, "|")
	return sha256.Sum256([]byte(payload))
}

// EvaluateTradeMutation deterministically evaluates Chroma color-shift mutation
// and Link Resonance bonus from the shared Commit-Reveal seed.
func EvaluateTradeMutation(seed [32]byte, received, offered CreatureSnapshot, roleTag string) MutationOutcome {
	hInput := make([]byte, 0, len(seed)+len(roleTag)+len(received.Species)+len(received.GenomeHash)+4)
	hInput = append(hInput, seed[:]...)
	hInput = append(hInput, '|')
	hInput = append(hInput, roleTag...)
	hInput = append(hInput, '|')
	hInput = append(hInput, strings.ToLower(strings.TrimSpace(received.Species))...)
	hInput = append(hInput, '|')
	hInput = append(hInput, strings.TrimSpace(received.GenomeHash)...)
	digest := sha256.Sum256(hInput)

	roll := int(binary.BigEndian.Uint16(digest[:2]) % 1000)
	threshold := BaseChromaPermille
	crossElem := false
	if strings.TrimSpace(received.Element) != "" && strings.TrimSpace(offered.Element) != "" &&
		!strings.EqualFold(strings.TrimSpace(received.Element), strings.TrimSpace(offered.Element)) {
		threshold += CrossElementBonusPermille
		crossElem = true
	}

	out := MutationOutcome{
		TradeSeedHex:      hex.EncodeToString(seed[:8]),
		RollPermille:      roll,
		ThresholdPermille: threshold,
		CrossElementBonus: crossElem,
		BonusXP:           TradeLinkBonusXP,
		MutationTag:       "⚡ 通信共鸣 / Link Surge",
	}

	if received.Chroma && received.ChromaHueShift != 0 {
		// Preserve an existing Chroma specimen's rare shift.
		out.ChromaHueShift = normalizeHueShift(received.ChromaHueShift)
		out.MutationTag = "✦ 棱彩传承 / Chroma Kept"
		return out
	}

	if roll < threshold {
		// Pick a dramatic cyber-prism hue shift in [105..285] degrees so Chroma
		// variants look unmistakably vibrant and never barely shifted.
		deg := 105 + int(digest[2])%181
		out.ChromaTriggered = true
		out.ChromaHueShift = deg
		out.MutationTag = "✦ 棱彩异变 / Chroma Shift"
	}
	return out
}

// BuildCreatureSnapshot extracts a clean, signed snapshot of species from prof & theme.
func BuildCreatureSnapshot(prof *growth.Profile, species string, theme *sprite.Theme, ownerHandle string) (CreatureSnapshot, error) {
	if prof == nil {
		return CreatureSnapshot{}, fmt.Errorf("profile is nil")
	}
	slug := strings.ToLower(strings.TrimSpace(species))
	if theme != nil {
		// When trading a locally aliased custom species (e.g. prism_mantis-a1b2c3d4),
		// look up growth progress under the local alias slug while keeping the
		// canonical signed theme.Name inside the outbound custom pack payload.
		if eff := strings.ToLower(strings.TrimSpace(theme.EffectiveSlug())); eff != "" {
			slug = eff
		}
	}
	if slug == "" {
		slug = prof.ActiveSpecies
	}
	if theme != nil && theme.IsEgg() {
		return CreatureSnapshot{}, fmt.Errorf("神秘蛋不可直接交换，请先孵化后再交易 / mystery eggs cannot be traded before hatching")
	}
	sp := prof.EnsureSpecies(slug)
	snap := CreatureSnapshot{
		Species:         sp.Species,
		Nickname:        sp.Nickname,
		Personality:     string(sp.EffectivePersonality()),
		Level:           sp.Level,
		XP:              sp.XP,
		TotalXP:         sp.TotalXP,
		Stage:           sp.Stage,
		UnlockedStages:  append([]int(nil), sp.UnlockedStages...),
		Nutrients:       sp.Nutrients,
		ActiveDays:      sp.ActiveDays,
		Chroma:          sp.Chroma,
		ChromaHueShift:  normalizeHueShift(sp.ChromaHueShift),
		OriginalTrainer: sp.OriginalTrainer,
		TradeCount:      sp.TradeCount,
		CreatorHandle:   sp.CreatorHandle,
		CreatorTag:      sp.CreatorTag,
		GenomeHash:      sp.GenomeHash,
	}
	if snap.OriginalTrainer == "" {
		snap.OriginalTrainer = normalizeHandle(ownerHandle)
	}
	if theme != nil {
		snap.DisplayName = theme.DisplayName
		snap.Element = theme.Element
		if snap.GenomeHash == "" {
			if gh, err := forge.ComputeGenomeHash(theme); err == nil {
				snap.GenomeHash = gh
			}
		}
		if theme.Creator != nil {
			if snap.CreatorHandle == "" {
				snap.CreatorHandle = theme.Creator.Handle
			}
			if snap.CreatorTag == "" {
				snap.CreatorTag = theme.Creator.Tag
			}
		}
		// Embed custom species pack JSON so the peer automatically receives
		// original Workshop / DLC creatures without needing external file transfer.
		// Fail fast up front if a non-builtin pack lacks a verified Ed25519 creator
		// signature so the initiator never produces an offer the peer must reject!
		if theme.Source == sprite.SourceCustom {
			verified, verr := forge.VerifyThemeSignature(theme)
			if verr != nil || !verified {
				if legOK, _ := forge.VerifyLegacyNyxoThemeSignature(theme); legOK {
					return CreatureSnapshot{}, fmt.Errorf("物种 %q 仍使用旧版 Nyxo 签名域（nyxo:creator:v2），暂不支持 Hexmoss 交易：若为您本人创作，请运行 `hexmoss migrate-legacy` 自动升级签名；若为第三方或旧版示例物种，请保留原作者归属或获取 Hexmoss 签名版本", theme.Name)
				}
				return CreatureSnapshot{}, fmt.Errorf("物种 %q 缺少已验证的 Ed25519 创作者签名，暂不支持交易（仅官方内置物种或带合法 Ed25519 签名的工坊/DLC 物种可交换）", theme.Name)
			}
			// Never leak a local conflict-disambiguation alias into outbound trade payloads.
			cleanTheme := *theme
			cleanTheme.LocalAlias = ""
			raw, merr := marshalCompactPack(&cleanTheme)
			if merr != nil {
				return CreatureSnapshot{}, fmt.Errorf("marshal custom pack %q: %w", theme.Name, merr)
			}
			snap.Species = cleanTheme.Name
			snap.GenomeHash = cleanTheme.GenomeHash
			if cleanTheme.Creator != nil {
				snap.CreatorHandle = cleanTheme.Creator.Handle
				snap.CreatorTag = cleanTheme.Creator.Tag
			}
			snap.CustomPackJSON = raw
		}
	}
	if snap.DisplayName == "" {
		snap.DisplayName = snap.Species
	}
	if snap.GenomeHash == "" {
		sum := sha256.Sum256([]byte("species:" + snap.Species))
		snap.GenomeHash = "sha256:" + hex.EncodeToString(sum[:16])
	}
	return snap, nil
}

// CreateOffer executes Step 1 (Alice): generates nonce_a, commits SHA256(nonce_a),
// persists local trade session, and returns a signed HMO1.<payload> offer code.
func CreateOffer(prof *growth.Profile, species string, theme *sprite.Theme, id *forge.CreatorIdentity, handle, tradesDir string, now time.Time) (string, *TradeSession, error) {
	if id == nil || len(id.PrivateKey) != ed25519.PrivateKeySize {
		return "", nil, fmt.Errorf("missing Ed25519 identity")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}
	cleanHandle := normalizeHandle(handle)
	snap, err := BuildCreatureSnapshot(prof, species, theme, cleanHandle)
	if err != nil {
		return "", nil, err
	}

	tradeID, err := randomHex(6)
	if err != nil {
		return "", nil, err
	}
	tradeID = "tr-" + tradeID
	nonceA, err := randomHex(16)
	if err != nil {
		return "", nil, err
	}
	commitA := ComputeCommit(nonceA)

	env := OfferEnvelope{
		Version:    ProtocolVersion,
		TradeID:    tradeID,
		CommitA:    commitA,
		FromHandle: cleanHandle,
		FromPubKey: id.PubKeyB64,
		Creature:   snap,
		CreatedAt:  now.UTC().Format(time.RFC3339),
	}
	sig, err := signEnvelope(id.PrivateKey, env)
	if err != nil {
		return "", nil, err
	}
	env.Signature = sig

	code, err := encodeTradeCode(PrefixOffer, env)
	if err != nil {
		return "", nil, err
	}

	offerDigest, err := envelopeDigest(env)
	if err != nil {
		return "", nil, err
	}
	sess := &TradeSession{
		Version:     ProtocolVersion,
		TradeID:     tradeID,
		Role:        "initiator",
		Status:      "pending",
		CommitA:     commitA,
		NonceA:      nonceA,
		OfferDigest: offerDigest,
		OfferCode:   code,
		MyHandle:    cleanHandle,
		MyPubKey:    id.PubKeyB64,
		MyCreature:  snap,
		CreatedAt:   now.UTC(),
	}
	if err := saveTradeSession(tradesDir, sess); err != nil {
		return "", nil, err
	}
	return code, sess, nil
}

// AcceptOffer executes Step 2 (Bob): verifies Alice's HMO1 offer signature &
// embedded custom pack sandbox rules, generates nonce_b, persists Bob's session,
// and returns Bob's signed HMA1.<payload> accept code.
func AcceptOffer(offerCode string, prof *growth.Profile, offerSpecies string, offerTheme *sprite.Theme, id *forge.CreatorIdentity, handle, tradesDir string, now time.Time) (string, *OfferEnvelope, *TradeSession, error) {
	if id == nil || len(id.PrivateKey) != ed25519.PrivateKeySize {
		return "", nil, nil, fmt.Errorf("missing Ed25519 identity")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}

	var offer OfferEnvelope
	if err := decodeTradeCode(offerCode, PrefixOffer, &offer); err != nil {
		return "", nil, nil, fmt.Errorf("invalid offer code: %w", err)
	}
	if err := verifyOfferEnvelope(&offer, now); err != nil {
		return "", nil, nil, err
	}
	offerDigest, err := envelopeDigest(offer)
	if err != nil {
		return "", nil, nil, err
	}
	unlock, err := acquireTradeLock(tradesDir, offer.TradeID)
	if err != nil {
		return "", nil, nil, err
	}
	defer unlock()

	if existing, err := loadTradeSession(tradesDir, offer.TradeID); err == nil {
		if existing.Status == "completed" {
			return "", nil, nil, fmt.Errorf("trade %s is already completed (replay blocked)", offer.TradeID)
		}
		if existing.Role == "responder" && (existing.Status == "accepted" || existing.Status == "settling") &&
			subtle.ConstantTimeCompare([]byte(existing.OfferDigest), []byte(offerDigest)) == 1 &&
			existing.AcceptCode != "" {
			// Idempotent repeat accept for the exact same offer returns the already-bound HMA1 code.
			return existing.AcceptCode, &offer, existing, nil
		}
		return "", nil, nil, fmt.Errorf("trade %s already exists with a different offer or role (refusing to overwrite)", offer.TradeID)
	}

	cleanHandle := normalizeHandle(handle)
	mySnap, err := BuildCreatureSnapshot(prof, offerSpecies, offerTheme, cleanHandle)
	if err != nil {
		return "", nil, nil, err
	}
	nonceB, err := randomHex(16)
	if err != nil {
		return "", nil, nil, err
	}

	accept := AcceptEnvelope{
		Version:    ProtocolVersion,
		TradeID:    offer.TradeID,
		CommitA:    offer.CommitA,
		NonceB:     nonceB,
		FromHandle: cleanHandle,
		FromPubKey: id.PubKeyB64,
		Creature:   mySnap,
		CreatedAt:  now.UTC().Format(time.RFC3339),
	}
	sig, err := signEnvelope(id.PrivateKey, accept)
	if err != nil {
		return "", nil, nil, err
	}
	accept.Signature = sig

	code, err := encodeTradeCode(PrefixAccept, accept)
	if err != nil {
		return "", nil, nil, err
	}
	acceptDigest, err := envelopeDigest(accept)
	if err != nil {
		return "", nil, nil, err
	}

	sess := &TradeSession{
		Version:      ProtocolVersion,
		TradeID:      offer.TradeID,
		Role:         "responder",
		Status:       "accepted",
		CommitA:      offer.CommitA,
		NonceB:       nonceB,
		OfferDigest:  offerDigest,
		AcceptDigest: acceptDigest,
		AcceptCode:   code,
		MyHandle:     cleanHandle,
		MyPubKey:     id.PubKeyB64,
		MyCreature:   mySnap,
		PeerHandle:   offer.FromHandle,
		PeerPubKey:   offer.FromPubKey,
		PeerCreature: offer.Creature,
		CreatedAt:    now.UTC(),
	}
	if err := saveTradeSession(tradesDir, sess); err != nil {
		return "", nil, nil, err
	}
	return code, &offer, sess, nil
}

// CompleteTrade executes Step 3 (Alice) and immediately commits the trade session.
func CompleteTrade(acceptCode string, prof *growth.Profile, reg *sprite.Registry, packsDir string, id *forge.CreatorIdentity, tradesDir string, now time.Time) (string, *TradeResult, error) {
	return completeTradeInternal(acceptCode, prof, reg, packsDir, id, tradesDir, now, true)
}

// CompleteTradeToProfile executes Step 3 (Alice) with unified crash-safe two-phase
// settlement and cross-process profile locking:
//  1. Verifies acceptCode and stages the trade session as "settling" with the
//     deterministic signed FinalCode persisted.
//  2. Acquires the cross-process profile lock, reloads the LATEST profile.json,
//     applies the trade idempotently (guarded by Profile.AppliedTradeIDs so a
//     retry after profile save never double-credits nutrients/XP/TotalTrades),
//     and saves profile.json atomically.
//  3. Marks the trade session "completed" ONLY after profile.json is durably saved.
func CompleteTradeToProfile(acceptCode, profilePath string, reg *sprite.Registry, packsDir string, id *forge.CreatorIdentity, tradesDir string, now time.Time) (string, *TradeResult, *growth.Profile, error) {
	if id == nil || len(id.PrivateKey) != ed25519.PrivateKeySize {
		return "", nil, nil, fmt.Errorf("missing Ed25519 identity")
	}
	if strings.TrimSpace(profilePath) == "" {
		return "", nil, nil, fmt.Errorf("profile path is empty")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}

	var accept AcceptEnvelope
	if err := decodeTradeCode(acceptCode, PrefixAccept, &accept); err != nil {
		return "", nil, nil, fmt.Errorf("invalid accept code: %w", err)
	}
	if err := verifyAcceptEnvelope(&accept, now); err != nil {
		return "", nil, nil, err
	}
	acceptDigest, err := envelopeDigest(accept)
	if err != nil {
		return "", nil, nil, err
	}

	unlock, err := acquireTradeLock(tradesDir, accept.TradeID)
	if err != nil {
		return "", nil, nil, err
	}
	defer unlock()

	sess, err := loadTradeSession(tradesDir, accept.TradeID)
	if err != nil {
		return "", nil, nil, fmt.Errorf("no matching local offer session for trade %s: %w", accept.TradeID, err)
	}
	if sess.Role != "initiator" {
		return "", nil, nil, fmt.Errorf("trade %s belongs to role %q, expected initiator", accept.TradeID, sess.Role)
	}
	if subtle.ConstantTimeCompare([]byte(sess.MyPubKey), []byte(id.PubKeyB64)) != 1 {
		return "", nil, nil, fmt.Errorf("local creator identity public key does not match trade %s initiator key", accept.TradeID)
	}
	if subtle.ConstantTimeCompare([]byte(sess.CommitA), []byte(accept.CommitA)) != 1 {
		return "", nil, nil, fmt.Errorf("commit_a mismatch for trade %s", accept.TradeID)
	}
	if sess.Status == "completed" {
		// Idempotent confirmation resend: if the exact same verified accept envelope
		// is presented again (e.g. responder lost HMF1 on disconnect), return the
		// cached FinalCode WITHOUT touching profile.json. Any different accept is blocked!
		if subtle.ConstantTimeCompare([]byte(sess.AcceptDigest), []byte(acceptDigest)) == 1 && sess.FinalCode != "" {
			prof, lerr := growth.LoadProfile(profilePath)
			if lerr != nil {
				return "", nil, nil, fmt.Errorf("load profile for confirmation resend: %w", lerr)
			}
			var resCopy *TradeResult
			if sess.SettledResult != nil {
				cp := *sess.SettledResult
				resCopy = &cp
			}
			return sess.FinalCode, resCopy, prof, nil
		}
		return "", nil, nil, fmt.Errorf("trade %s is already completed with a different accept envelope (replay blocked)", accept.TradeID)
	}

	seed := DeriveTradeSeed(sess.TradeID, sess.NonceA, accept.NonceB, sess.MyCreature.GenomeHash, accept.Creature.GenomeHash)
	mut := EvaluateTradeMutation(seed, accept.Creature, sess.MyCreature, "for-initiator")

	if sess.Status == "settling" {
		if subtle.ConstantTimeCompare([]byte(sess.AcceptDigest), []byte(acceptDigest)) != 1 || sess.FinalCode == "" {
			return "", nil, nil, fmt.Errorf("trade %s is already settling with a different accept envelope (replay blocked)", accept.TradeID)
		}
	} else {
		fin := FinalizeEnvelope{
			Version:         ProtocolVersion,
			TradeID:         sess.TradeID,
			NonceA:          sess.NonceA,
			NonceB:          accept.NonceB,
			OfferDigest:     sess.OfferDigest,
			AcceptDigest:    acceptDigest,
			FromHandle:      sess.MyHandle,
			FromPubKey:      id.PubKeyB64,
			ResponderPubKey: accept.FromPubKey,
			CreatedAt:       now.UTC().Format(time.RFC3339),
		}
		sig, err := signEnvelope(id.PrivateKey, fin)
		if err != nil {
			return "", nil, nil, err
		}
		fin.Signature = sig

		finCode, err := encodeTradeCode(PrefixFinalize, fin)
		if err != nil {
			return "", nil, nil, err
		}
		sess.Status = "settling"
		sess.NonceB = accept.NonceB
		sess.AcceptDigest = acceptDigest
		sess.AcceptCode = strings.TrimSpace(acceptCode)
		sess.FinalCode = finCode
		sess.PeerHandle = accept.FromHandle
		sess.PeerPubKey = accept.FromPubKey
		sess.PeerCreature = accept.Creature
		sess.TradeSeedHex = mut.TradeSeedHex
		sess.CompletedAt = now.UTC()
		if err := saveTradeSession(tradesDir, sess); err != nil {
			return "", nil, nil, err
		}
	}

	var settledRes *TradeResult
	updatedProf, err := growth.UpdateProfileAtomic(profilePath, func(prof *growth.Profile) (bool, error) {
		alreadyApplied := prof.HasAppliedTrade(sess.TradeID)
		res, aerr := applyReceivedCreature(prof, reg, packsDir, sess.TradeID, "initiator", sess.MyCreature.Species, accept.FromHandle, accept.Creature, mut, sess.SettledResult, now)
		if aerr != nil {
			return false, aerr
		}
		settledRes = res
		return !alreadyApplied, nil
	})
	if err != nil {
		return "", nil, nil, err
	}

	sess.Status = "completed"
	sess.SettledResult = settledRes
	if err := saveTradeSession(tradesDir, sess); err != nil {
		return "", nil, nil, err
	}
	return sess.FinalCode, settledRes, updatedProf, nil
}

// CompleteTradeStaged executes Step 3 (Alice) in crash-safe two-phase mode:
// it transitions the session to "settling" with the signed FinalCode persisted
// so the caller can atomically save profile.json before calling CommitTradeSession.
// Retrying with the exact same acceptCode after an interrupted profile save
// recovers cleanly instead of falsely failing as a replay.
func CompleteTradeStaged(acceptCode string, prof *growth.Profile, reg *sprite.Registry, packsDir string, id *forge.CreatorIdentity, tradesDir string, now time.Time) (string, *TradeResult, error) {
	return completeTradeInternal(acceptCode, prof, reg, packsDir, id, tradesDir, now, false)
}

func completeTradeInternal(acceptCode string, prof *growth.Profile, reg *sprite.Registry, packsDir string, id *forge.CreatorIdentity, tradesDir string, now time.Time, commitNow bool) (string, *TradeResult, error) {
	if id == nil || len(id.PrivateKey) != ed25519.PrivateKeySize {
		return "", nil, fmt.Errorf("missing Ed25519 identity")
	}
	if prof == nil {
		return "", nil, fmt.Errorf("profile is nil")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}

	var accept AcceptEnvelope
	if err := decodeTradeCode(acceptCode, PrefixAccept, &accept); err != nil {
		return "", nil, fmt.Errorf("invalid accept code: %w", err)
	}
	if err := verifyAcceptEnvelope(&accept, now); err != nil {
		return "", nil, err
	}
	acceptDigest, err := envelopeDigest(accept)
	if err != nil {
		return "", nil, err
	}

	unlock, err := acquireTradeLock(tradesDir, accept.TradeID)
	if err != nil {
		return "", nil, err
	}
	defer unlock()

	sess, err := loadTradeSession(tradesDir, accept.TradeID)
	if err != nil {
		return "", nil, fmt.Errorf("no matching local offer session for trade %s: %w", accept.TradeID, err)
	}
	if sess.Role != "initiator" {
		return "", nil, fmt.Errorf("trade %s belongs to role %q, expected initiator", accept.TradeID, sess.Role)
	}
	if subtle.ConstantTimeCompare([]byte(sess.MyPubKey), []byte(id.PubKeyB64)) != 1 {
		return "", nil, fmt.Errorf("local creator identity public key does not match trade %s initiator key", accept.TradeID)
	}
	if subtle.ConstantTimeCompare([]byte(sess.CommitA), []byte(accept.CommitA)) != 1 {
		return "", nil, fmt.Errorf("commit_a mismatch for trade %s", accept.TradeID)
	}
	if sess.Status == "completed" {
		if subtle.ConstantTimeCompare([]byte(sess.AcceptDigest), []byte(acceptDigest)) == 1 && sess.FinalCode != "" {
			var resCopy *TradeResult
			if sess.SettledResult != nil {
				cp := *sess.SettledResult
				resCopy = &cp
			}
			return sess.FinalCode, resCopy, nil
		}
		return "", nil, fmt.Errorf("trade %s is already completed with a different accept envelope (replay blocked)", accept.TradeID)
	}

	if sess.Status == "settling" {
		if subtle.ConstantTimeCompare([]byte(sess.AcceptDigest), []byte(acceptDigest)) != 1 || sess.FinalCode == "" {
			return "", nil, fmt.Errorf("trade %s is already settling with a different accept envelope (replay blocked)", accept.TradeID)
		}
		seed := DeriveTradeSeed(sess.TradeID, sess.NonceA, accept.NonceB, sess.MyCreature.GenomeHash, accept.Creature.GenomeHash)
		mut := EvaluateTradeMutation(seed, accept.Creature, sess.MyCreature, "for-initiator")
		res, err := applyReceivedCreature(prof, reg, packsDir, sess.TradeID, "initiator", sess.MyCreature.Species, accept.FromHandle, accept.Creature, mut, sess.SettledResult, now)
		if err != nil {
			return "", nil, err
		}
		if commitNow {
			sess.Status = "completed"
			if err := saveTradeSession(tradesDir, sess); err != nil {
				return "", nil, err
			}
		}
		return sess.FinalCode, res, nil
	}

	seed := DeriveTradeSeed(sess.TradeID, sess.NonceA, accept.NonceB, sess.MyCreature.GenomeHash, accept.Creature.GenomeHash)
	mut := EvaluateTradeMutation(seed, accept.Creature, sess.MyCreature, "for-initiator")

	res, err := applyReceivedCreature(prof, reg, packsDir, sess.TradeID, "initiator", sess.MyCreature.Species, accept.FromHandle, accept.Creature, mut, nil, now)
	if err != nil {
		return "", nil, err
	}

	fin := FinalizeEnvelope{
		Version:         ProtocolVersion,
		TradeID:         sess.TradeID,
		NonceA:          sess.NonceA,
		NonceB:          accept.NonceB,
		OfferDigest:     sess.OfferDigest,
		AcceptDigest:    acceptDigest,
		FromHandle:      sess.MyHandle,
		FromPubKey:      id.PubKeyB64,
		ResponderPubKey: accept.FromPubKey,
		CreatedAt:       now.UTC().Format(time.RFC3339),
	}
	sig, err := signEnvelope(id.PrivateKey, fin)
	if err != nil {
		return "", nil, err
	}
	fin.Signature = sig

	finCode, err := encodeTradeCode(PrefixFinalize, fin)
	if err != nil {
		return "", nil, err
	}

	if commitNow {
		sess.Status = "completed"
	} else {
		sess.Status = "settling"
	}
	sess.NonceB = accept.NonceB
	sess.AcceptDigest = acceptDigest
	sess.AcceptCode = strings.TrimSpace(acceptCode)
	sess.FinalCode = finCode
	sess.SettledResult = res
	sess.PeerHandle = accept.FromHandle
	sess.PeerPubKey = accept.FromPubKey
	sess.PeerCreature = accept.Creature
	sess.TradeSeedHex = mut.TradeSeedHex
	sess.CompletedAt = now.UTC()
	if err := saveTradeSession(tradesDir, sess); err != nil {
		return "", nil, err
	}
	return finCode, res, nil
}

// FinishTrade executes Step 4 (Bob) and immediately commits the trade session.
func FinishTrade(finalizeCode string, prof *growth.Profile, reg *sprite.Registry, packsDir, tradesDir string, now time.Time) (*TradeResult, error) {
	return finishTradeInternal(finalizeCode, prof, reg, packsDir, tradesDir, now, true)
}

// FinishTradeToProfile executes Step 4 (Bob) with unified crash-safe two-phase
// settlement and cross-process profile locking: stages "settling", reloads and
// atomically updates profile.json idempotently via AppliedTradeIDs, and only
// marks the trade session "completed" after profile.json is durably persisted.
func FinishTradeToProfile(finalizeCode, profilePath string, reg *sprite.Registry, packsDir, tradesDir string, now time.Time) (*TradeResult, *growth.Profile, error) {
	if strings.TrimSpace(profilePath) == "" {
		return nil, nil, fmt.Errorf("profile path is empty")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}

	var fin FinalizeEnvelope
	if err := decodeTradeCode(finalizeCode, PrefixFinalize, &fin); err != nil {
		return nil, nil, fmt.Errorf("invalid finalize code: %w", err)
	}
	if err := verifyFinalizeEnvelope(&fin, now); err != nil {
		return nil, nil, err
	}

	unlock, err := acquireTradeLock(tradesDir, fin.TradeID)
	if err != nil {
		return nil, nil, err
	}
	defer unlock()

	sess, err := loadTradeSession(tradesDir, fin.TradeID)
	if err != nil {
		return nil, nil, fmt.Errorf("no matching local accepted session for trade %s: %w", fin.TradeID, err)
	}
	if sess.Role != "responder" {
		return nil, nil, fmt.Errorf("trade %s belongs to role %q, expected responder", fin.TradeID, sess.Role)
	}
	if sess.Status == "completed" {
		return nil, nil, fmt.Errorf("trade %s is already completed (replay blocked)", fin.TradeID)
	}
	if subtle.ConstantTimeCompare([]byte(sess.PeerPubKey), []byte(fin.FromPubKey)) != 1 {
		return nil, nil, fmt.Errorf("finalize signer public key does not match original offer sender")
	}
	if subtle.ConstantTimeCompare([]byte(sess.MyPubKey), []byte(fin.ResponderPubKey)) != 1 {
		return nil, nil, fmt.Errorf("finalize code is bound to a different responder public key")
	}
	if subtle.ConstantTimeCompare([]byte(sess.NonceB), []byte(fin.NonceB)) != 1 {
		return nil, nil, fmt.Errorf("finalize nonce_b does not match local accepted session")
	}
	if subtle.ConstantTimeCompare([]byte(sess.OfferDigest), []byte(fin.OfferDigest)) != 1 {
		return nil, nil, fmt.Errorf("finalize offer_digest does not match local accepted offer")
	}
	if subtle.ConstantTimeCompare([]byte(sess.AcceptDigest), []byte(fin.AcceptDigest)) != 1 {
		return nil, nil, fmt.Errorf("finalize accept_digest does not match local accept response")
	}
	gotCommit := ComputeCommit(fin.NonceA)
	if subtle.ConstantTimeCompare([]byte(gotCommit), []byte(sess.CommitA)) != 1 {
		return nil, nil, fmt.Errorf("anti-cheat verification FAILED: revealed nonce_a does not match commit_a (tampered trade rejected)")
	}

	seed := DeriveTradeSeed(sess.TradeID, fin.NonceA, sess.NonceB, sess.PeerCreature.GenomeHash, sess.MyCreature.GenomeHash)
	mut := EvaluateTradeMutation(seed, sess.PeerCreature, sess.MyCreature, "for-responder")

	if sess.Status != "settling" {
		sess.Status = "settling"
		sess.NonceA = fin.NonceA
		sess.FinalCode = stripCodeWhitespace(finalizeCode)
		sess.TradeSeedHex = mut.TradeSeedHex
		sess.CompletedAt = now.UTC()
		if err := saveTradeSession(tradesDir, sess); err != nil {
			return nil, nil, err
		}
	}

	var settledRes *TradeResult
	updatedProf, err := growth.UpdateProfileAtomic(profilePath, func(prof *growth.Profile) (bool, error) {
		alreadyApplied := prof.HasAppliedTrade(sess.TradeID)
		res, aerr := applyReceivedCreature(prof, reg, packsDir, sess.TradeID, "responder", sess.MyCreature.Species, sess.PeerHandle, sess.PeerCreature, mut, sess.SettledResult, now)
		if aerr != nil {
			return false, aerr
		}
		settledRes = res
		return !alreadyApplied, nil
	})
	if err != nil {
		return nil, nil, err
	}

	sess.Status = "completed"
	sess.SettledResult = settledRes
	if err := saveTradeSession(tradesDir, sess); err != nil {
		return nil, nil, err
	}
	return settledRes, updatedProf, nil
}

// FinishTradeStaged executes Step 4 (Bob) in crash-safe two-phase mode so the
// caller can save profile.json atomically before calling CommitTradeSession.
func FinishTradeStaged(finalizeCode string, prof *growth.Profile, reg *sprite.Registry, packsDir, tradesDir string, now time.Time) (*TradeResult, error) {
	return finishTradeInternal(finalizeCode, prof, reg, packsDir, tradesDir, now, false)
}

func finishTradeInternal(finalizeCode string, prof *growth.Profile, reg *sprite.Registry, packsDir, tradesDir string, now time.Time, commitNow bool) (*TradeResult, error) {
	if prof == nil {
		return nil, fmt.Errorf("profile is nil")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}

	var fin FinalizeEnvelope
	if err := decodeTradeCode(finalizeCode, PrefixFinalize, &fin); err != nil {
		return nil, fmt.Errorf("invalid finalize code: %w", err)
	}
	if err := verifyFinalizeEnvelope(&fin, now); err != nil {
		return nil, err
	}

	unlock, err := acquireTradeLock(tradesDir, fin.TradeID)
	if err != nil {
		return nil, err
	}
	defer unlock()

	sess, err := loadTradeSession(tradesDir, fin.TradeID)
	if err != nil {
		return nil, fmt.Errorf("no matching local accepted session for trade %s: %w", fin.TradeID, err)
	}
	if sess.Role != "responder" {
		return nil, fmt.Errorf("trade %s belongs to role %q, expected responder", fin.TradeID, sess.Role)
	}
	if sess.Status == "completed" {
		return nil, fmt.Errorf("trade %s is already completed (replay blocked)", fin.TradeID)
	}
	if subtle.ConstantTimeCompare([]byte(sess.PeerPubKey), []byte(fin.FromPubKey)) != 1 {
		return nil, fmt.Errorf("finalize signer public key does not match original offer sender")
	}
	// Cryptographic binding to THIS exact responder, nonce_b, offer, and accept response:
	if subtle.ConstantTimeCompare([]byte(sess.MyPubKey), []byte(fin.ResponderPubKey)) != 1 {
		return nil, fmt.Errorf("finalize code is bound to a different responder public key")
	}
	if subtle.ConstantTimeCompare([]byte(sess.NonceB), []byte(fin.NonceB)) != 1 {
		return nil, fmt.Errorf("finalize nonce_b does not match local accepted session")
	}
	if subtle.ConstantTimeCompare([]byte(sess.OfferDigest), []byte(fin.OfferDigest)) != 1 {
		return nil, fmt.Errorf("finalize offer_digest does not match local accepted offer")
	}
	if subtle.ConstantTimeCompare([]byte(sess.AcceptDigest), []byte(fin.AcceptDigest)) != 1 {
		return nil, fmt.Errorf("finalize accept_digest does not match local accept response")
	}
	// Anti-cheat Commit-Reveal proof: SHA256(revealed nonce_a) MUST equal commit_a!
	gotCommit := ComputeCommit(fin.NonceA)
	if subtle.ConstantTimeCompare([]byte(gotCommit), []byte(sess.CommitA)) != 1 {
		return nil, fmt.Errorf("anti-cheat verification FAILED: revealed nonce_a does not match commit_a (tampered trade rejected)")
	}

	seed := DeriveTradeSeed(sess.TradeID, fin.NonceA, sess.NonceB, sess.PeerCreature.GenomeHash, sess.MyCreature.GenomeHash)
	mut := EvaluateTradeMutation(seed, sess.PeerCreature, sess.MyCreature, "for-responder")

	res, err := applyReceivedCreature(prof, reg, packsDir, sess.TradeID, "responder", sess.MyCreature.Species, sess.PeerHandle, sess.PeerCreature, mut, sess.SettledResult, now)
	if err != nil {
		return nil, err
	}

	if commitNow {
		sess.Status = "completed"
	} else {
		sess.Status = "settling"
	}
	sess.NonceA = fin.NonceA
	sess.FinalCode = stripCodeWhitespace(finalizeCode)
	sess.SettledResult = res
	sess.TradeSeedHex = mut.TradeSeedHex
	sess.CompletedAt = now.UTC()
	if err := saveTradeSession(tradesDir, sess); err != nil {
		return nil, err
	}
	return res, nil
}

// CommitTradeSession finalizes a staged ("settling") trade session as "completed"
// after the caller has durably persisted profile.json.
func CommitTradeSession(tradesDir, tradeID string) error {
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}
	unlock, err := acquireTradeLock(tradesDir, tradeID)
	if err != nil {
		return err
	}
	defer unlock()
	sess, err := loadTradeSession(tradesDir, tradeID)
	if err != nil {
		return err
	}
	if sess.Status == "completed" {
		return nil
	}
	sess.Status = "completed"
	return saveTradeSession(tradesDir, sess)
}

// MarkTradeDelivered records that the responder confirmed receipt & persistence
// of the FinalizeCode (e.g. via LAN POST /v1/ack).
func MarkTradeDelivered(tradesDir, tradeID string) error {
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}
	unlock, err := acquireTradeLock(tradesDir, tradeID)
	if err != nil {
		return err
	}
	defer unlock()
	sess, err := loadTradeSession(tradesDir, tradeID)
	if err != nil {
		return err
	}
	if sess.DeliveryConfirmed {
		return nil
	}
	sess.DeliveryConfirmed = true
	return saveTradeSession(tradesDir, sess)
}

// GetFinalizeCode retrieves the persisted HMF1 finalize code and session metadata
// for an initiator trade by tradeID without mutating profile or session state,
// allowing safe recovery if a peer missed the confirmation code over LAN/chat.
// Only sessions whose local profile settlement reached "completed" may export
// a finalize code; "settling" sessions must finish local settlement first.
func GetFinalizeCode(tradesDir, tradeID string) (string, *TradeSession, error) {
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}
	id := strings.TrimSpace(tradeID)
	if id == "" {
		return "", nil, fmt.Errorf("trade_id is required")
	}
	unlock, err := acquireTradeLock(tradesDir, id)
	if err != nil {
		return "", nil, err
	}
	defer unlock()
	sess, err := loadTradeSession(tradesDir, id)
	if err != nil {
		return "", nil, fmt.Errorf("no local trade session found for %q: %w", id, err)
	}
	if sess.Role != "initiator" {
		return "", nil, fmt.Errorf("trade %q belongs to role %q (only the initiator holds an HMF1 finalize code)", id, sess.Role)
	}
	if sess.Status != "completed" {
		return "", nil, fmt.Errorf("trade %q has not completed local settlement yet (status=%s); finish local settlement with `hexmoss trade complete --resume %s` (or `hexmoss trade complete <HMA1_CODE>`) before exporting", id, sess.Status, id)
	}
	if strings.TrimSpace(sess.FinalCode) == "" || sess.SettledResult == nil {
		return "", nil, fmt.Errorf("trade %q is missing finalized settlement metadata (status=%s)", id, sess.Status)
	}
	if !strings.HasPrefix(strings.TrimSpace(sess.FinalCode), PrefixFinalize) {
		return "", nil, fmt.Errorf("trade %q uses a legacy/incompatible finalize code prefix and cannot be exported under Hexmoss %s protocol", id, PrefixFinalize)
	}
	return sess.FinalCode, sess, nil
}

// ResumeSettlingTradeToProfile finishes an interrupted initiator trade whose
// local profile write failed while in "settling" status, using the verified
// AcceptCode persisted when entering "settling". If the trade is already
// "completed", it returns the original FinalCode and SettledResult idempotently
// without mutating the profile.
func ResumeSettlingTradeToProfile(tradeID, profilePath string, reg *sprite.Registry, packsDir string, id *forge.CreatorIdentity, tradesDir string, now time.Time) (string, *TradeResult, *growth.Profile, error) {
	if id == nil || len(id.PrivateKey) != ed25519.PrivateKeySize {
		return "", nil, nil, fmt.Errorf("missing Ed25519 identity")
	}
	if strings.TrimSpace(profilePath) == "" {
		return "", nil, nil, fmt.Errorf("profile path is required")
	}
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}
	tid := strings.TrimSpace(tradeID)
	if tid == "" {
		return "", nil, nil, fmt.Errorf("trade_id is required")
	}

	unlock, err := acquireTradeLock(tradesDir, tid)
	if err != nil {
		return "", nil, nil, err
	}
	sess, err := loadTradeSession(tradesDir, tid)
	if err != nil {
		unlock()
		return "", nil, nil, fmt.Errorf("no local trade session found for %q: %w", tid, err)
	}
	if sess.Role != "initiator" {
		unlock()
		return "", nil, nil, fmt.Errorf("trade %q belongs to role %q, expected initiator", tid, sess.Role)
	}
	if subtle.ConstantTimeCompare([]byte(sess.MyPubKey), []byte(id.PubKeyB64)) != 1 {
		unlock()
		return "", nil, nil, fmt.Errorf("local creator identity public key does not match trade %q initiator key", tid)
	}
	if sess.Status == "completed" {
		if strings.TrimSpace(sess.FinalCode) == "" || sess.SettledResult == nil {
			unlock()
			return "", nil, nil, fmt.Errorf("trade %q is missing finalized settlement metadata", tid)
		}
		if !strings.HasPrefix(strings.TrimSpace(sess.FinalCode), PrefixFinalize) {
			unlock()
			return "", nil, nil, fmt.Errorf("trade %q uses a legacy/incompatible finalize code prefix and cannot be resumed under Hexmoss %s protocol", tid, PrefixFinalize)
		}
		finCode := sess.FinalCode
		cp := *sess.SettledResult
		unlock()
		prof, perr := growth.LoadProfile(profilePath)
		if perr != nil {
			return "", nil, nil, perr
		}
		return finCode, &cp, prof, nil
	}
	if sess.Status != "settling" {
		status := sess.Status
		unlock()
		return "", nil, nil, fmt.Errorf("trade %q is in status %q (only settling or completed trades can be resumed by ID)", tid, status)
	}
	savedAccept := strings.TrimSpace(sess.AcceptCode)
	unlock()
	if savedAccept == "" {
		return "", nil, nil, fmt.Errorf("trade %q is in settling status without a saved accept code; re-run `hexmoss trade complete <HMA1_CODE>` with the peer's original accept code", tid)
	}
	if !strings.HasPrefix(savedAccept, PrefixAccept) {
		return "", nil, nil, fmt.Errorf("trade %q uses a legacy/incompatible accept code prefix and cannot be resumed under Hexmoss %s protocol", tid, PrefixAccept)
	}
	return CompleteTradeToProfile(savedAccept, profilePath, reg, packsDir, id, tradesDir, now)
}

// LookupCompletedResponderOffer checks whether this responder identity already
// completed the exact verified HMO1 offer locally. Used exclusively by LAN
// recovery so a peer whose final POST /v1/ack was lost can idempotently re-ACK
// a resumed host room without mutating profile.json or relaxing offline replay checks.
func LookupCompletedResponderOffer(offerCode, myPubKeyB64, tradesDir string, now time.Time) (acceptCode string, finalCode string, res *TradeResult, ok bool, err error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if strings.TrimSpace(tradesDir) == "" {
		tradesDir = DefaultTradesDir()
	}
	var offer OfferEnvelope
	if err := decodeTradeCode(offerCode, PrefixOffer, &offer); err != nil {
		return "", "", nil, false, fmt.Errorf("invalid offer code: %w", err)
	}
	if err := verifyOfferEnvelope(&offer, now); err != nil {
		return "", "", nil, false, err
	}
	offerDigest, err := envelopeDigest(offer)
	if err != nil {
		return "", "", nil, false, err
	}
	unlock, err := acquireTradeLock(tradesDir, offer.TradeID)
	if err != nil {
		return "", "", nil, false, err
	}
	defer unlock()
	existing, lerr := loadTradeSession(tradesDir, offer.TradeID)
	if lerr != nil {
		return "", "", nil, false, nil
	}
	if existing.Role == "responder" &&
		existing.Status == "completed" &&
		subtle.ConstantTimeCompare([]byte(existing.MyPubKey), []byte(myPubKeyB64)) == 1 &&
		subtle.ConstantTimeCompare([]byte(existing.OfferDigest), []byte(offerDigest)) == 1 &&
		strings.TrimSpace(existing.AcceptCode) != "" &&
		strings.TrimSpace(existing.FinalCode) != "" &&
		existing.SettledResult != nil {
		cp := *existing.SettledResult
		return existing.AcceptCode, existing.FinalCode, &cp, true, nil
	}
	return "", "", nil, false, nil
}

// InspectCode decodes and verifies any HMO1 / HMA1 / HMF1 trade code without
// mutating local state, returning its kind ("offer"|"accept"|"finalize") and a
// concise human-readable summary.
func InspectCode(code string, now time.Time) (kind string, summary string, err error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	clean := stripCodeWhitespace(code)
	switch {
	case strings.HasPrefix(clean, PrefixOffer):
		var env OfferEnvelope
		if err := decodeTradeCode(clean, PrefixOffer, &env); err != nil {
			return "", "", err
		}
		if err := verifyOfferEnvelope(&env, now); err != nil {
			return "", "", err
		}
		return "offer", fmt.Sprintf("Offer %s from %s · %s (%s) Lv.%d S%d · commit %s…",
			env.TradeID, env.FromHandle, env.Creature.DisplayName, env.Creature.Species, env.Creature.Level, env.Creature.Stage, shortPrefix(env.CommitA, 10)), nil
	case strings.HasPrefix(clean, PrefixAccept):
		var env AcceptEnvelope
		if err := decodeTradeCode(clean, PrefixAccept, &env); err != nil {
			return "", "", err
		}
		if err := verifyAcceptEnvelope(&env, now); err != nil {
			return "", "", err
		}
		return "accept", fmt.Sprintf("Accept %s from %s · %s (%s) Lv.%d S%d · nonce_b %s…",
			env.TradeID, env.FromHandle, env.Creature.DisplayName, env.Creature.Species, env.Creature.Level, env.Creature.Stage, shortPrefix(env.NonceB, 10)), nil
	case strings.HasPrefix(clean, PrefixFinalize):
		var env FinalizeEnvelope
		if err := decodeTradeCode(clean, PrefixFinalize, &env); err != nil {
			return "", "", err
		}
		if err := verifyFinalizeEnvelope(&env, now); err != nil {
			return "", "", err
		}
		return "finalize", fmt.Sprintf("Finalize %s from %s · reveals nonce_a %s…",
			env.TradeID, env.FromHandle, shortPrefix(env.NonceA, 10)), nil
	default:
		return "", "", fmt.Errorf("unknown trade code prefix (expected %s, %s, or %s)", PrefixOffer, PrefixAccept, PrefixFinalize)
	}
}

// RunDemoTrade executes a genuine cryptographic Commit-Reveal handshake against
// an ephemeral virtual lab trainer (@hexmoss-lab) so solo trainers can test the
// full protocol, Chroma hue shift, and Cyber-Orb animation safely.
func RunDemoTrade(prof *growth.Profile, reg *sprite.Registry, mySpecies, peerSpecies string, forceChroma bool, id *forge.CreatorIdentity, handle string, applyToProfile bool, packsDir, tradesDir string, now time.Time) (*TradeResult, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if reg == nil {
		reg = sprite.NewRegistry()
	}
	if strings.TrimSpace(mySpecies) == "" {
		mySpecies = prof.ActiveSpecies
	}
	myTheme, ok := reg.Get(mySpecies)
	if !ok {
		return nil, fmt.Errorf("unknown species %q", mySpecies)
	}
	if strings.TrimSpace(peerSpecies) == "" {
		// Pick a different starter by default so cross-element bonus (+8%) is demonstrated!
		candidates := []string{"pyro", "sylva", "astra"}
		peerSpecies = "pyro"
		for _, c := range candidates {
			if c != myTheme.Name {
				if _, exists := reg.Get(c); exists {
					peerSpecies = c
					break
				}
			}
		}
	}
	peerTheme, ok := reg.Get(peerSpecies)
	if !ok || peerTheme.IsEgg() {
		return nil, fmt.Errorf("unknown peer species %q", peerSpecies)
	}

	// Create ephemeral peer identity + temp trade dir so demo never pollutes pending sessions.
	tmpDir, err := os.MkdirTemp("", "hexmoss-trade-demo-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	peerID, err := forge.EnsureCreatorIdentity(filepath.Join(tmpDir, "peer.key"))
	if err != nil {
		return nil, err
	}
	peerProf := growth.NewProfile()
	peerProf.ActiveSpecies = peerTheme.Name
	peerSP := peerProf.EnsureSpecies(peerTheme.Name)
	peerSP.Level = 5
	peerSP.TotalXP = 320
	peerSP.AdoptedAt = now.UTC()

	// Work on a deep clone when dry-running (applyToProfile == false).
	targetProf := prof
	if !applyToProfile {
		raw, _ := json.Marshal(prof)
		var cloned growth.Profile
		_ = json.Unmarshal(raw, &cloned)
		targetProf = &cloned
	}

	aliceTrades := filepath.Join(tmpDir, "alice")
	bobTrades := filepath.Join(tmpDir, "bob")

	offerCode, _, err := CreateOffer(targetProf, myTheme.Name, myTheme, id, handle, aliceTrades, now)
	if err != nil {
		return nil, err
	}
	acceptCode, _, _, err := AcceptOffer(offerCode, peerProf, peerTheme.Name, peerTheme, peerID, "@hexmoss-lab", bobTrades, now)
	if err != nil {
		return nil, err
	}
	finCode, res, err := CompleteTrade(acceptCode, targetProf, reg, packsDir, id, aliceTrades, now)
	if err != nil {
		return nil, err
	}
	if _, err := FinishTrade(finCode, peerProf, reg, packsDir, bobTrades, now); err != nil {
		return nil, err
	}

	// Optional guaranteed Chroma preview mode for demoing the Chroma palette + FX.
	if forceChroma && !res.Mutation.ChromaTriggered {
		sp := targetProf.EnsureSpecies(res.ReceivedSpecies)
		hue := 155
		sp.Chroma = true
		sp.ChromaHueShift = hue
		sp.MutationTag = "✦ 棱彩异变 / Chroma Shift"
		res.Mutation.ChromaTriggered = true
		res.Mutation.ChromaHueShift = hue
		res.Mutation.MutationTag = sp.MutationTag
		if targetProf.LastTrade != nil {
			targetProf.LastTrade.Chroma = true
			targetProf.LastTrade.ChromaHueShift = hue
			targetProf.LastTrade.MutationTag = sp.MutationTag
		}
		if extra := growth.EvaluateTradeAchievements(targetProf, sp, peerTheme, now); len(extra) > 0 {
			res.NewAchievements = append(res.NewAchievements, extra...)
		}
	}
	_ = tradesDir
	return res, nil
}

func applyReceivedCreature(
	prof *growth.Profile,
	reg *sprite.Registry,
	packsDir string,
	tradeID, role, sentSpecies, peerHandle string,
	recv CreatureSnapshot,
	mut MutationOutcome,
	cachedResult *TradeResult,
	now time.Time,
) (*TradeResult, error) {
	slug := strings.ToLower(strings.TrimSpace(recv.Species))
	if err := sprite.ValidateThemeName(slug); err != nil {
		return nil, fmt.Errorf("invalid received species slug %q: %w", recv.Species, err)
	}

	// Idempotent recovery guard: if profile.json already recorded this tradeID
	// (e.g. crash occurred between profile save and session commit), return the
	// settled outcome without double-crediting Nutrients, XP, or TotalTrades!
	if prof.HasAppliedTrade(tradeID) {
		if cachedResult != nil {
			cp := *cachedResult
			return &cp, nil
		}
		displayName := recv.DisplayName
		if displayName == "" {
			displayName = slug
		}
		sp := prof.EnsureSpecies(slug)
		return &TradeResult{
			TradeID:          tradeID,
			Role:             role,
			SentSpecies:      sentSpecies,
			ReceivedSpecies:  slug,
			ReceivedName:     displayName,
			OriginalTrainer:  sp.OriginalTrainer,
			PeerHandle:       peerHandle,
			Mutation:         mut,
			NewLevel:         sp.Level,
			PendingEvolution: sp.PendingEvolutionStage,
		}, nil
	}

	var installedPack string
	var verifiedCustom *sprite.Theme
	var theme *sprite.Theme
	if reg != nil {
		if t, ok := reg.Get(slug); ok {
			theme = t
		}
	}

	// If the peer sent a custom Workshop pack, sandbox-validate, REQUIRE a
	// cryptographically verified Ed25519 creator signature, strip any foreign
	// local_alias, and install safely!
	if len(recv.CustomPackJSON) > 0 {
		loaded, err := sprite.LoadThemeBytes(recv.CustomPackJSON, slug+".json")
		if err != nil {
			return nil, fmt.Errorf("embedded custom pack rejected by sandbox: %w", err)
		}
		if loaded.IsEgg() {
			return nil, fmt.Errorf("embedded custom pack cannot be an egg")
		}
		if loaded.Name != slug {
			return nil, fmt.Errorf("embedded pack slug %q does not match creature species %q", loaded.Name, slug)
		}
		// Never honor an untrusted incoming local_alias; only the receiver assigns aliases on collision.
		loaded.LocalAlias = ""
		verified, verr := forge.VerifyThemeSignature(loaded)
		if verr != nil || !verified {
			return nil, fmt.Errorf("embedded custom pack must carry a verified Ed25519 creator signature (verified=%v, err=%v)", verified, verr)
		}
		if strings.TrimSpace(packsDir) == "" {
			packsDir = forge.DefaultUserPacksDir()
		}
		dst := filepath.Join(packsDir, loaded.Name+".json")
		// Avoid clobbering an existing local custom pack with a different genome,
		// while preserving the cryptographically signed loaded.Name untouched by
		// storing the conflict-disambiguation slug in LocalAlias!
		if existing, lerr := sprite.LoadThemeFile(dst); lerr == nil && existing != nil {
			existingHash, _ := forge.ComputeGenomeHash(existing)
			incomingHash, _ := forge.ComputeGenomeHash(loaded)
			if existingHash != "" && incomingHash != "" && existingHash != incomingHash {
				suffix := strings.TrimPrefix(incomingHash, "sha256:")
				if len(suffix) > 6 {
					suffix = suffix[:6]
				}
				disambigSlug := loaded.Name
				if len(disambigSlug)+1+len(suffix) > 32 {
					disambigSlug = disambigSlug[:32-1-len(suffix)]
				}
				disambigSlug = strings.TrimRight(disambigSlug, "-_") + "-" + suffix
				loaded.LocalAlias = disambigSlug
				slug = loaded.EffectiveSlug()
				dst = filepath.Join(packsDir, slug+".json")
			}
		}
		if err := forge.SaveThemePack(dst, loaded); err != nil {
			return nil, fmt.Errorf("install traded custom pack: %w", err)
		}
		installedPack = dst
		verifiedCustom = loaded
		theme = loaded
		if reg != nil {
			_ = reg.Register(loaded)
		}
	}

	sp := prof.EnsureSpecies(slug)

	// Merge unlocked stages so local Atlas progress is never lost.
	stageSet := make(map[int]bool)
	stageSet[1] = true
	for _, s := range sp.UnlockedStages {
		if s >= 1 && s <= sprite.MaxEvolutionsPerTheme {
			stageSet[s] = true
		}
	}
	for _, s := range recv.UnlockedStages {
		if s >= 1 && s <= sprite.MaxEvolutionsPerTheme {
			stageSet[s] = true
		}
	}
	recvStage := clampInt(recv.Stage, 1, sprite.MaxEvolutionsPerTheme)
	for s := 1; s <= recvStage; s++ {
		stageSet[s] = true
	}
	mergedStages := make([]int, 0, len(stageSet))
	for s := range stageSet {
		mergedStages = append(mergedStages, s)
	}
	sort.Ints(mergedStages)

	sp.Level = clampInt(recv.Level, 1, growth.MaxLevel)
	sp.XP = clampInt(recv.XP, 0, 100000)
	if recv.TotalXP > sp.TotalXP {
		sp.TotalXP = recv.TotalXP
	}
	sp.Stage = recvStage
	sp.UnlockedStages = mergedStages
	sp.DisplayStageOverride = 0
	sp.PendingEvolutionStage = 0
	if recv.ActiveDays > sp.ActiveDays {
		sp.ActiveDays = recv.ActiveDays
	}
	sp.Nutrients.Add(recv.Nutrients)
	if sp.AdoptedAt.IsZero() {
		sp.AdoptedAt = now.UTC()
	}

	// Sanitize received nickname through strict pill-safe validator.
	if cleanNick, err := growth.ValidateNickname(recv.Nickname); err == nil {
		sp.Nickname = cleanNick
	} else {
		sp.Nickname = ""
	}
	// Inherit the specimen's original personality across trades!
	if pers, ok := growth.NormalizePersonality(recv.Personality); ok {
		sp.Personality = string(pers)
	}

	// Permanent lineage & creator provenance stamp (strictly bounded & sanitized)!
	ot := normalizeHandle(recv.OriginalTrainer)
	if ot == "" {
		ot = normalizeHandle(peerHandle)
	}
	sp.OriginalTrainer = ot
	sp.TradedAt = now.UTC()
	sp.TradeCount = clampInt(recv.TradeCount, 0, 100000) + 1
	// Authoritative creator attribution & genome hash: ONLY populate from a
	// cryptographically verified custom pack (or locally trusted theme), NEVER
	// trusting unverified opponent-supplied creator claims!
	if verifiedCustom != nil {
		if verifiedCustom.Creator != nil {
			if h := sanitizeBoundedText(verifiedCustom.Creator.Handle, 32); h != "" {
				sp.CreatorHandle = h
			}
			if tag := sanitizeBoundedText(verifiedCustom.Creator.Tag, 40); tag != "" {
				sp.CreatorTag = tag
			}
		}
		if gh := sanitizeBoundedText(verifiedCustom.GenomeHash, 72); gh != "" {
			sp.GenomeHash = gh
		}
	} else if theme != nil {
		if ok, err := forge.VerifyThemeSignature(theme); err == nil && ok && theme.Creator != nil {
			if h := sanitizeBoundedText(theme.Creator.Handle, 32); h != "" {
				sp.CreatorHandle = h
			}
			if tag := sanitizeBoundedText(theme.Creator.Tag, 40); tag != "" {
				sp.CreatorTag = tag
			}
		}
		if gh, err := forge.ComputeGenomeHash(theme); err == nil && gh != "" {
			sp.GenomeHash = sanitizeBoundedText(gh, 72)
		}
	}

	// Apply Chroma mutation (or preserve incoming Chroma shift).
	if mut.ChromaTriggered {
		sp.Chroma = true
		sp.ChromaHueShift = normalizeHueShift(mut.ChromaHueShift)
	} else if recv.Chroma && recv.ChromaHueShift != 0 {
		sp.Chroma = true
		sp.ChromaHueShift = normalizeHueShift(recv.ChromaHueShift)
	}
	sp.MutationTag = mut.MutationTag

	// Apply Link Resonance bonus XP (marks PendingEvolutionStage for manual ceremony if eligible!).
	leveledUp, _ := growth.ApplyXP(prof, sp, mut.BonusXP, theme, now)
	if sp.PendingEvolutionStage > sp.Stage && !mut.ChromaTriggered {
		mut.EvolutionReadyTo = sp.PendingEvolutionStage
		mut.MutationTag = "✨ 通信进化就绪 / Link Evo Ready"
		sp.MutationTag = mut.MutationTag
	}

	prof.ActiveSpecies = slug
	prof.TotalTrades++
	displayName := recv.DisplayName
	if theme != nil && theme.DisplayName != "" {
		displayName = theme.DisplayName
	}
	if displayName == "" {
		displayName = slug
	}

	prof.LastTrade = &growth.NoticeEvent{
		Kind:            "trade",
		Species:         slug,
		StageName:       displayName,
		Level:           sp.Level,
		ID:              tradeID,
		Title:           peerHandle,
		RewardXP:        mut.BonusXP,
		OriginalTrainer: sp.OriginalTrainer,
		Chroma:          sp.Chroma,
		ChromaHueShift:  sp.ChromaHueShift,
		MutationTag:     sp.MutationTag,
		At:              now.UTC(),
	}

	newAchs := growth.EvaluateTradeAchievements(prof, sp, theme, now)
	prof.MarkAppliedTrade(tradeID)
	prof.UpdatedAt = now.UTC()

	return &TradeResult{
		TradeID:          tradeID,
		Role:             role,
		SentSpecies:      sentSpecies,
		ReceivedSpecies:  slug,
		ReceivedName:     displayName,
		OriginalTrainer:  sp.OriginalTrainer,
		PeerHandle:       peerHandle,
		InstalledPack:    installedPack,
		Mutation:         mut,
		LeveledUp:        leveledUp,
		NewLevel:         sp.Level,
		PendingEvolution: sp.PendingEvolutionStage,
		NewAchievements:  newAchs,
	}, nil
}

func verifyOfferEnvelope(env *OfferEnvelope, now time.Time) error {
	if env.Version != ProtocolVersion {
		return fmt.Errorf("unsupported trade protocol version %d", env.Version)
	}
	if strings.TrimSpace(env.TradeID) == "" || len(env.CommitA) != 64 {
		return fmt.Errorf("malformed offer envelope metadata")
	}
	if err := checkTimestampFresh(env.CreatedAt, now); err != nil {
		return err
	}
	unsigned := *env
	unsigned.Signature = ""
	if err := verifyEnvelope(env.FromPubKey, env.Signature, unsigned); err != nil {
		return fmt.Errorf("offer Ed25519 signature invalid: %w", err)
	}
	return validateCreatureSnapshot(&env.Creature)
}

func verifyAcceptEnvelope(env *AcceptEnvelope, now time.Time) error {
	if env.Version != ProtocolVersion {
		return fmt.Errorf("unsupported trade protocol version %d", env.Version)
	}
	if strings.TrimSpace(env.TradeID) == "" || len(env.CommitA) != 64 || len(env.NonceB) < 16 {
		return fmt.Errorf("malformed accept envelope metadata")
	}
	if err := checkTimestampFresh(env.CreatedAt, now); err != nil {
		return err
	}
	unsigned := *env
	unsigned.Signature = ""
	if err := verifyEnvelope(env.FromPubKey, env.Signature, unsigned); err != nil {
		return fmt.Errorf("accept Ed25519 signature invalid: %w", err)
	}
	return validateCreatureSnapshot(&env.Creature)
}

func verifyFinalizeEnvelope(env *FinalizeEnvelope, now time.Time) error {
	if env.Version != ProtocolVersion {
		return fmt.Errorf("unsupported trade protocol version %d", env.Version)
	}
	if strings.TrimSpace(env.TradeID) == "" || len(env.NonceA) < 16 || len(env.NonceB) < 16 ||
		len(env.OfferDigest) != 64 || len(env.AcceptDigest) != 64 || strings.TrimSpace(env.ResponderPubKey) == "" {
		return fmt.Errorf("malformed finalize envelope metadata")
	}
	if err := checkTimestampFresh(env.CreatedAt, now); err != nil {
		return err
	}
	unsigned := *env
	unsigned.Signature = ""
	if err := verifyEnvelope(env.FromPubKey, env.Signature, unsigned); err != nil {
		return fmt.Errorf("finalize Ed25519 signature invalid: %w", err)
	}
	return nil
}

func validateCreatureSnapshot(c *CreatureSnapshot) error {
	if err := sprite.ValidateThemeName(strings.ToLower(strings.TrimSpace(c.Species))); err != nil {
		return fmt.Errorf("invalid species in trade payload: %w", err)
	}
	if c.Level < 1 || c.Level > growth.MaxLevel {
		return fmt.Errorf("invalid creature level %d", c.Level)
	}
	if c.Stage < 1 || c.Stage > sprite.MaxEvolutionsPerTheme {
		return fmt.Errorf("invalid creature stage %d", c.Stage)
	}
	if c.XP < 0 || c.TotalXP < 0 || c.ActiveDays < 0 || c.TradeCount < 0 {
		return fmt.Errorf("invalid negative growth counter in trade payload")
	}
	if err := c.Nutrients.Validate(growth.MaxNutrientValue); err != nil {
		return fmt.Errorf("invalid nutrients in trade payload: %w", err)
	}
	if len(c.DisplayName) > 96 || len(c.CreatorHandle) > 64 || len(c.CreatorTag) > 64 ||
		len(c.GenomeHash) > 96 || len(c.OriginalTrainer) > 64 || len(c.Nickname) > 64 {
		return fmt.Errorf("creature snapshot metadata field exceeds length limit")
	}
	if len(c.CustomPackJSON) > 0 {
		if len(c.CustomPackJSON) > sprite.MaxThemeFileBytes {
			return fmt.Errorf("embedded custom pack exceeds sandbox limit (%d bytes)", sprite.MaxThemeFileBytes)
		}
		th, err := sprite.LoadThemeBytes(c.CustomPackJSON, c.Species+".json")
		if err != nil {
			return fmt.Errorf("embedded custom pack failed sandbox validation: %w", err)
		}
		if th.IsEgg() {
			return fmt.Errorf("mystery eggs cannot be traded")
		}
		if strings.TrimSpace(th.LocalAlias) != "" {
			return fmt.Errorf("embedded custom pack must not specify a foreign local_alias")
		}
		verified, err := forge.VerifyThemeSignature(th)
		if err != nil || !verified {
			return fmt.Errorf("embedded custom pack must carry a verified Ed25519 creator signature (verified=%v, err=%v)", verified, err)
		}
		if strings.TrimSpace(c.GenomeHash) != "" && th.GenomeHash != "" && c.GenomeHash != th.GenomeHash {
			return fmt.Errorf("embedded custom pack genome_hash mismatch")
		}
	}
	return nil
}

func checkTimestampFresh(tsStr string, now time.Time) error {
	ts, err := time.Parse(time.RFC3339, strings.TrimSpace(tsStr))
	if err != nil {
		return fmt.Errorf("invalid trade timestamp")
	}
	if now.Sub(ts) > TradeSessionTTL {
		return fmt.Errorf("trade code has expired (older than 7 days)")
	}
	if ts.Sub(now) > 15*time.Minute {
		return fmt.Errorf("trade code timestamp is too far in the future")
	}
	return nil
}

func signEnvelope(priv ed25519.PrivateKey, payload interface{}) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sig := ed25519.Sign(priv, raw)
	return base64.StdEncoding.EncodeToString(sig), nil
}

func verifyEnvelope(pubB64, sigB64 string, payload interface{}) error {
	pubBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubB64))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("invalid Ed25519 public key")
	}
	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return fmt.Errorf("invalid Ed25519 signature encoding")
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), raw, sigBytes) {
		return fmt.Errorf("signature mismatch")
	}
	return nil
}

func encodeTradeCode(prefix string, env interface{}) (string, error) {
	raw, err := json.Marshal(env)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	gz, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return "", err
	}
	if _, err := gz.Write(raw); err != nil {
		_ = gz.Close()
		return "", err
	}
	if err := gz.Close(); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf.Bytes()), nil
}

func decodeTradeCode(code, expectedPrefix string, dst interface{}) error {
	clean := stripCodeWhitespace(code)
	if !strings.HasPrefix(clean, expectedPrefix) {
		return fmt.Errorf("expected prefix %q", expectedPrefix)
	}
	encoded := strings.TrimPrefix(clean, expectedPrefix)
	compressed, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return fmt.Errorf("base64 decode: %w", err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return fmt.Errorf("gzip header: %w", err)
	}
	defer gz.Close()

	raw, err := io.ReadAll(io.LimitReader(gz, MaxCodePayloadBytes+1))
	if err != nil {
		return fmt.Errorf("gzip inflate: %w", err)
	}
	if len(raw) > MaxCodePayloadBytes {
		return fmt.Errorf("trade payload exceeds limit (%d bytes)", MaxCodePayloadBytes)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("json decode: %w", err)
	}
	return nil
}

func saveTradeSession(tradesDir string, sess *TradeSession) error {
	if err := os.MkdirAll(tradesDir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dst := filepath.Join(tradesDir, sanitizeTradeID(sess.TradeID)+".json")
	tmp, err := os.CreateTemp(tradesDir, ".trade-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		cleanup()
		return err
	}
	return nil
}

func loadTradeSession(tradesDir, tradeID string) (*TradeSession, error) {
	path := filepath.Join(tradesDir, sanitizeTradeID(tradeID)+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var sess TradeSession
	if err := json.Unmarshal(data, &sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

func marshalCompactPack(t *sprite.Theme) ([]byte, error) {
	cp := *t
	stripStates := func(src map[sprite.BuddyState]sprite.StateAnimation) map[sprite.BuddyState]sprite.StateAnimation {
		if len(src) == 0 {
			return nil
		}
		out := make(map[sprite.BuddyState]sprite.StateAnimation, len(src))
		for st, anim := range src {
			frames := make([]sprite.Frame, 0, len(anim.Frames))
			for _, fr := range anim.Frames {
				fcp := fr
				if len(fcp.Pixels) > 0 {
					fcp.Lines = nil
				}
				frames = append(frames, fcp)
			}
			out[st] = sprite.StateAnimation{FPS: anim.FPS, Frames: frames}
		}
		return out
	}
	if len(t.Evolutions) > 0 {
		cp.States = nil
		cp.Evolutions = make([]sprite.EvolutionStage, 0, len(t.Evolutions))
		for _, ev := range t.Evolutions {
			ecp := ev
			ecp.States = stripStates(ev.States)
			cp.Evolutions = append(cp.Evolutions, ecp)
		}
	} else {
		cp.States = stripStates(t.States)
	}
	return json.Marshal(&cp)
}

func randomHex(nBytes int) (string, error) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func stripCodeWhitespace(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func sanitizeTradeID(id string) string {
	var b strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "unknown"
	}
	return b.String()
}

func normalizeHandle(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "@trainer"
	}
	if !strings.HasPrefix(s, "@") {
		s = "@" + s
	}
	var b strings.Builder
	b.WriteByte('@')
	for _, r := range s[1:] {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		}
		if b.Len() >= 24 {
			break
		}
	}
	if b.Len() <= 1 {
		return "@trainer"
	}
	return b.String()
}

func normalizeHueShift(deg int) int {
	return ((deg % 360) + 360) % 360
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func envelopeDigest(env interface{}) (string, error) {
	raw, err := json.Marshal(env)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func acquireTradeLock(tradesDir, tradeID string) (func(), error) {
	if err := os.MkdirAll(tradesDir, 0700); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(tradesDir, "."+sanitizeTradeID(tradeID)+".lock")
	for attempt := 0; attempt < 20; attempt++ {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if info, serr := os.Stat(lockPath); serr == nil && time.Since(info.ModTime()) > 30*time.Second {
			_ = os.Remove(lockPath)
			continue
		}
		time.Sleep(25 * time.Millisecond)
	}
	return nil, fmt.Errorf("trade %s is currently locked by another process; retry shortly", tradeID)
}

func sanitizeBoundedText(raw string, maxRunes int) string {
	var b strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(raw) {
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= maxRunes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func shortPrefix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
