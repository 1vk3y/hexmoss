package adapter

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/1vk3y/hexmoss/pkg/sprite"
)

// SchemaVersion identifies the normalized hexmoss state file format.
const SchemaVersion = 1

// DefaultIdleAfter is how long an active non-approval state remains visible
// without receiving a newer event before gracefully decaying to idle.
const DefaultIdleAfter = 45 * time.Second

// MinApprovalHold ensures waiting_approval stays visible long enough for a user
// glancing back from an editor or browser, even when idleAfter is short.
const MinApprovalHold = 5 * time.Minute

// MaxLabelWidth caps sanitized short activity captions displayed in watch mode.
const MaxLabelWidth = 24

// Source identifies the upstream AI CLI harness that emitted a state event.
type Source string

const (
	SourceAuto     Source = "auto"
	SourceAgy      Source = "agy"
	SourceClaude   Source = "claude"
	SourceGemini   Source = "gemini"
	SourceCodex    Source = "codex"
	SourceOpenCode Source = "opencode"
	SourceGeneric  Source = "generic"
)

// AllSources returns all concrete adapter sources in canonical display order.
func AllSources() []Source {
	return []Source{
		SourceAgy,
		SourceClaude,
		SourceGemini,
		SourceCodex,
		SourceOpenCode,
	}
}

// ParseSource parses a source identifier (case-insensitive) with friendly aliases.
func ParseSource(raw string) (Source, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return SourceAuto, nil
	case "agy", "antigravity", "antigravity-cli":
		return SourceAgy, nil
	case "claude", "claude-code":
		return SourceClaude, nil
	case "gemini", "gemini-cli":
		return SourceGemini, nil
	case "codex", "codex-cli", "openai-codex":
		return SourceCodex, nil
	case "opencode", "open-code":
		return SourceOpenCode, nil
	case "generic", "manual", "custom":
		return SourceGeneric, nil
	default:
		return "", fmt.Errorf("unknown source %q (expected auto, agy, claude, gemini, codex, opencode, or generic)", raw)
	}
}

// DisplayName returns a concise human-readable name for the CLI harness.
func (s Source) DisplayName() string {
	switch s {
	case SourceAgy:
		return "Antigravity CLI (agy)"
	case SourceClaude:
		return "Claude Code"
	case SourceGemini:
		return "Gemini CLI"
	case SourceCodex:
		return "OpenAI Codex CLI"
	case SourceOpenCode:
		return "OpenCode"
	case SourceGeneric:
		return "Generic"
	default:
		return string(s)
	}
}

// InvalidTerminalIdentifier is a printable ASCII sentinel persisted when an
// upstream terminal locator (UUID or TTY) was non-empty yet failed strict
// validation. It prevents invalid values from being silently sanitized into
// valid targets AND distinguishes invalid fields from genuinely absent ones so
// downstream locators never fall back to TTY on a malformed UUID.
const InvalidTerminalIdentifier = "!invalid"

// Event is the canonical, sandbox-sanitized session state persisted by
// `hexmoss emit` and consumed by `hexmoss watch`.
type Event struct {
	Version                  int               `json:"version"`
	Source                   Source            `json:"source"`
	State                    sprite.BuddyState `json:"state"`
	SubagentCount            int               `json:"subagent_count,omitempty"`
	Label                    string            `json:"label,omitempty"`
	Model                    string            `json:"model,omitempty"`
	Branch                   string            `json:"branch,omitempty"`
	Workspace                string            `json:"workspace,omitempty"`
	ContextPct               int               `json:"context_percent,omitempty"`
	SessionID                string            `json:"session_id,omitempty"`
	SessionKey               string            `json:"session_key,omitempty"`
	TerminalProgram          string            `json:"terminal_program,omitempty"`
	TerminalSessionID        string            `json:"terminal_session_id,omitempty"`
	TerminalSessionIDInvalid bool              `json:"terminal_session_id_invalid,omitempty"`
	TerminalTTY              string            `json:"terminal_tty,omitempty"`
	TerminalTTYInvalid       bool              `json:"terminal_tty_invalid,omitempty"`
	HostPID                  int               `json:"host_pid,omitempty"`
	UpdatedAt                time.Time         `json:"updated_at"`
	RawEvent                 string            `json:"raw_event,omitempty"`

	// subagentDelta is an internal hint (+1 / -1) for hook-based CLIs (such as
	// Claude Code SubagentStart/SubagentStop) that emit lifecycle edges rather
	// than full running-subagent arrays.
	subagentDelta int
}

// HasInvalidTerminalSessionID reports whether the event carried a malformed
// non-empty terminal session UUID (distinct from genuinely absent "").
func (e Event) HasInvalidTerminalSessionID() bool {
	if e.TerminalSessionIDInvalid {
		return true
	}
	return e.TerminalSessionID != "" && !IsValidTerminalSessionID(e.TerminalSessionID)
}

// IsValidTerminalSessionID enforces the exact whole-string ASCII format
// expected by the macOS iTerm2 locator (1..96 bytes, leading ASCII alnum,
// body in [A-Za-z0-9._:-]) before any lossy cleaning or truncation.
func IsValidTerminalSessionID(s string) bool {
	if len(s) == 0 || len(s) > 96 {
		return false
	}
	if !isASCIIAlphaNum(s[0]) {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if !(isASCIIAlphaNum(b) || b == '-' || b == '_' || b == '.' || b == ':') {
			return false
		}
	}
	return true
}

// IsValidTerminalTTY enforces strict whole-string ASCII validation for macOS
// `/dev/tty*` device paths before any lossy cleaning or truncation.
func IsValidTerminalTTY(s string) bool {
	const prefix = "/dev/tty"
	if !strings.HasPrefix(s, prefix) || strings.Contains(s, "..") {
		return false
	}
	suffix := s[len(prefix):]
	if len(suffix) == 0 || len(suffix) > 32 {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		b := suffix[i]
		if !(isASCIIAlphaNum(b) || b == '-' || b == '_' || b == '.') {
			return false
		}
	}
	return true
}

// IsValidSessionKey reports whether k has the canonical logical session key
// format `lsid:<source>:<32-lowercase-hex>`.
func IsValidSessionKey(k string) bool {
	if !strings.HasPrefix(k, "lsid:") {
		return false
	}
	rest := k[len("lsid:"):]
	idx := strings.IndexByte(rest, ':')
	if idx <= 0 || idx > 32 {
		return false
	}
	src := rest[:idx]
	hexPart := rest[idx+1:]
	if len(hexPart) != 32 {
		return false
	}
	for i := 0; i < len(src); i++ {
		b := src[i]
		if !((b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-' || b == '_') {
			return false
		}
	}
	for i := 0; i < len(hexPart); i++ {
		b := hexPart[i]
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f')) {
			return false
		}
	}
	return true
}

func normalizedSourceForKey(source Source) string {
	raw := strings.ToLower(strings.TrimSpace(string(source)))
	if raw == "" {
		return string(SourceGeneric)
	}
	var b strings.Builder
	for i := 0; i < len(raw) && b.Len() < 32; i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return string(SourceGeneric)
	}
	return b.String()
}

// CanonicalLogicalSessionKey derives a collision-free, case-sensitive 128-bit
// SHA-256 identity from the normalized source and FULL untruncated session ID.
func CanonicalLogicalSessionKey(source Source, rawSessionID string) string {
	if strings.TrimSpace(sprite.SanitizeLine(rawSessionID)) == "" {
		return ""
	}
	src := normalizedSourceForKey(source)
	sum := sha256.Sum256([]byte(src + "\x00" + rawSessionID))
	return fmt.Sprintf("lsid:%s:%x", src, sum[:16])
}

// LegacySessionIDMaxWidth is the shared cross-language display-cell upper bound
// below Go's historical 64-cell truncation boundary (<= 62 cells) for safely
// recovering pre-v0.8.2 session_id mirrors without merging truncated 63-64 cell IDs.
//
// IMPORTANT: Keep isLegacySpaceRune, isLegacyForbiddenRune, legacySessionIDRuneWidth,
// and IsRecoverableLegacySessionID byte-for-byte semantically identical to Swift's
// StateEvent.isRecoverableLegacySessionID in macos/Sources/Models.swift.
const LegacySessionIDMaxWidth = 62

func isLegacySpaceRune(r rune) bool {
	switch {
	case r == 0x20 || (r >= 0x09 && r <= 0x0D):
		return true
	case r == 0x85 || r == 0xA0 || r == 0x1680:
		return true
	case r >= 0x2000 && r <= 0x200A:
		return true
	case r == 0x2028 || r == 0x2029 || r == 0x202F || r == 0x205F || r == 0x3000:
		return true
	default:
		return false
	}
}

func isLegacyForbiddenRune(r rune) bool {
	if r <= 0x1F || r == 0x7F || (r >= 0x80 && r <= 0x9F) {
		return true
	}
	switch {
	case r >= 0x202A && r <= 0x202E:
		return true
	case r >= 0x2066 && r <= 0x2069:
		return true
	case r == 0x200E || r == 0x200F || r == 0x061C || r == 0x200B || r == 0xFEFF:
		return true
	default:
		return false
	}
}

// legacySessionIDRuneWidth returns a deterministic, Unicode-version-independent
// conservative cell width upper bound (>= sprite.DisplayWidth(string(r))) for
// every non-forbidden Unicode scalar so Go and Swift produce 100% identical
// recoverability decisions across ASCII, accented Latin, combining marks, CJK,
// and Emoji while never falsely merging truncated legacy IDs.
func legacySessionIDRuneWidth(r rune) int {
	// Zero-width combining diacritical marks (fully allocated Unicode 1.1+ blocks).
	switch {
	case r >= 0x0300 && r <= 0x036F: // Combining Diacritical Marks
		return 0
	case r >= 0xFE20 && r <= 0xFE2F: // Combining Half Marks
		return 0
	}
	// Narrow 1-cell scripts (ASCII, Latin-1/Ext-A/B/Add, IPA, Greek, Cyrillic, narrow punctuation).
	switch {
	case r >= 0x0020 && r <= 0x007E:
		return 1
	case r >= 0x00A0 && r <= 0x02FF:
		return 1
	case r >= 0x0370 && r <= 0x052F:
		return 1
	case r >= 0x1E00 && r <= 0x1FFF:
		return 1
	case (r >= 0x2010 && r <= 0x2027) || (r >= 0x2030 && r <= 0x205E):
		return 1
	}
	// Conservative upper bound for CJK, Hangul, Fullwidth, Emoji, and all other scalars.
	return 2
}

// LegacySessionIDCellWidth computes the shared deterministic conservative cell
// width of sid. Returns -1 if sid is empty, invalid UTF-8, contains forbidden
// control/bidi scalars, or has leading/trailing whitespace.
func LegacySessionIDCellWidth(sid string) int {
	if sid == "" || !utf8.ValidString(sid) {
		return -1
	}
	firstRune := rune(-1)
	lastRune := rune(-1)
	width := 0
	for _, r := range sid {
		if firstRune == -1 {
			firstRune = r
		}
		lastRune = r
		if isLegacyForbiddenRune(r) {
			return -1
		}
		width += legacySessionIDRuneWidth(r)
	}
	if firstRune == -1 || isLegacySpaceRune(firstRune) || isLegacySpaceRune(lastRune) {
		return -1
	}
	return width
}

// IsRecoverableLegacySessionID reports whether a legacy `session_id` (lacking
// `session_key`) is strictly below the 64-cell historical display truncation
// boundary under the shared Go/Swift specification.
func IsRecoverableLegacySessionID(sid string) bool {
	w := LegacySessionIDCellWidth(sid)
	return w >= 0 && w <= LegacySessionIDMaxWidth
}

func isASCIIAlphaNum(b byte) bool {
	return isASCIIAlpha(b) || (b >= '0' && b <= '9')
}

// Sanitize validates locator identifiers and derives canonical logical session
// keys BEFORE performing lossy display sanitization/truncation on text fields.
func (e *Event) Sanitize() {
	if e.Version <= 0 {
		e.Version = SchemaVersion
	}
	if !e.State.IsValid() {
		e.State = sprite.StateIdle
	}
	if e.SubagentCount < 0 {
		e.SubagentCount = 0
	}
	if e.ContextPct < 0 {
		e.ContextPct = 0
	}
	if e.ContextPct > 100 {
		e.ContextPct = 100
	}
	e.Label = cleanField(e.Label, MaxLabelWidth)
	e.Model = cleanField(e.Model, 32)
	e.Branch = cleanField(e.Branch, 48)
	if e.Workspace != "" {
		e.Workspace = WorkspaceBaseName(e.Workspace)
	}

	// Derive collision-free logical session key from the FULL, untruncated,
	// case-sensitive SessionID BEFORE truncating SessionID for display.
	if !IsValidSessionKey(e.SessionKey) {
		e.SessionKey = ""
	}
	if e.SessionKey == "" && e.SessionID != "" {
		e.SessionKey = CanonicalLogicalSessionKey(e.Source, e.SessionID)
	}
	e.SessionID = cleanField(e.SessionID, 64)

	e.TerminalProgram = cleanField(e.TerminalProgram, 32)

	// Validate terminal locators strictly BEFORE any lossy sanitization or
	// truncation. Malformed non-empty values are never rewritten into valid IDs
	// and never collapsed into absent ("") values.
	if e.TerminalSessionIDInvalid {
		e.TerminalSessionID = InvalidTerminalIdentifier
	} else if e.TerminalSessionID != "" && !IsValidTerminalSessionID(e.TerminalSessionID) {
		e.TerminalSessionID = InvalidTerminalIdentifier
		e.TerminalSessionIDInvalid = true
	}

	if e.TerminalTTYInvalid {
		e.TerminalTTY = InvalidTerminalIdentifier
	} else if e.TerminalTTY != "" && !IsValidTerminalTTY(e.TerminalTTY) {
		e.TerminalTTY = InvalidTerminalIdentifier
		e.TerminalTTYInvalid = true
	}

	if e.HostPID < 0 || e.HostPID > math.MaxInt32 {
		e.HostPID = 0
	}
	e.RawEvent = cleanField(e.RawEvent, 48)
}

func cleanField(raw string, maxWidth int) string {
	s := strings.TrimSpace(sprite.SanitizeLine(raw))
	if s == "" {
		return ""
	}
	return strings.TrimSpace(sprite.TruncateToWidth(s, maxWidth))
}

type homeDirContext struct {
	raw       string
	eval      string
	stat      os.FileInfo
	baseNames []string
}

func resolveHomeDirContext() homeDirContext {
	var ctx homeDirContext
	home, err := os.UserHomeDir()
	if err != nil {
		return ctx
	}
	home = strings.TrimSpace(home)
	if home == "" {
		return ctx
	}
	ctx.raw = filepath.Clean(home)
	if info, err := os.Stat(ctx.raw); err == nil {
		ctx.stat = info
	}
	if resolved, err := filepath.EvalSymlinks(ctx.raw); err == nil && strings.TrimSpace(resolved) != "" {
		ctx.eval = filepath.Clean(resolved)
	}
	addBase := func(p string) {
		if p == "" || p == "/" || p == "." {
			return
		}
		b := filepath.Base(p)
		if b == "" || b == "/" || b == "." || b == ".." {
			return
		}
		for _, ex := range ctx.baseNames {
			if strings.EqualFold(ex, b) {
				return
			}
		}
		ctx.baseNames = append(ctx.baseNames, b)
	}
	addBase(ctx.raw)
	addBase(ctx.eval)
	return ctx
}

func (h homeDirContext) isHomePath(cand string) bool {
	if cand == "" || (h.raw == "" && h.eval == "") {
		return false
	}
	cleaned := filepath.Clean(cand)
	if h.raw != "" && (cleaned == h.raw || strings.EqualFold(cleaned, h.raw)) {
		return true
	}
	if h.eval != "" && (cleaned == h.eval || strings.EqualFold(cleaned, h.eval)) {
		return true
	}
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil && resolved != "" {
		rc := filepath.Clean(resolved)
		if h.raw != "" && (rc == h.raw || strings.EqualFold(rc, h.raw)) {
			return true
		}
		if h.eval != "" && (rc == h.eval || strings.EqualFold(rc, h.eval)) {
			return true
		}
	}
	if h.stat != nil {
		if info, err := os.Stat(cleaned); err == nil && os.SameFile(info, h.stat) {
			return true
		}
	}
	return false
}

func (h homeDirContext) matchesBaseName(name string) bool {
	if name == "" {
		return false
	}
	for _, b := range h.baseNames {
		if strings.EqualFold(name, b) {
			return true
		}
	}
	return false
}

func (h homeDirContext) containsHomePath(s string) bool {
	lower := strings.ToLower(s)
	if h.raw != "" && len(h.raw) > 1 && strings.Contains(lower, strings.ToLower(h.raw)) {
		return true
	}
	if h.eval != "" && len(h.eval) > 1 && strings.Contains(lower, strings.ToLower(h.eval)) {
		return true
	}
	return false
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isWindowsUserHomePath(slashCleaned string) bool {
	trimmed := strings.TrimPrefix(slashCleaned, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) == 2 && (strings.EqualFold(parts[0], "Users") || strings.EqualFold(parts[0], "Documents and Settings")) {
		return parts[1] != "" && parts[1] != "." && parts[1] != ".."
	}
	return false
}

func isPosixUserHomePath(slashCleaned string) bool {
	trimmed := strings.TrimPrefix(slashCleaned, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) == 2 && (strings.EqualFold(parts[0], "Users") || strings.EqualFold(parts[0], "home")) {
		return parts[1] != "" && parts[1] != "." && parts[1] != ".."
	}
	return false
}

func looksLikeUnsafePathOrHome(s string, homeCtx homeDirContext) bool {
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, "\\\\") || strings.HasPrefix(s, "\\") {
		return true
	}
	if len(s) >= 2 && isASCIIAlpha(s[0]) && s[1] == ':' {
		return true
	}
	if strings.Contains(s, "\\") {
		return true
	}
	lower := strings.ToLower(s)
	if strings.Contains(lower, "/users/") || strings.Contains(lower, "/home/") {
		return true
	}
	if homeCtx.isHomePath(s) || homeCtx.matchesBaseName(s) || homeCtx.containsHomePath(s) {
		return true
	}
	return false
}

// WorkspaceBaseName converts a raw working directory path or project name into
// a concise, privacy-safe display label (basename only — never full home paths,
// Windows drive paths, or personal usernames; the user home directory maps to "~").
func WorkspaceBaseName(rawPath string) string {
	s := strings.TrimSpace(sprite.SanitizeLine(rawPath))
	if s == "" {
		return ""
	}
	if s == "~" {
		return "~"
	}

	homeCtx := resolveHomeDirContext()

	// 1. Check native local HOME equivalence (handles symlinks, physical vs alias,
	//    and case-insensitive filesystems such as macOS APFS).
	if !strings.Contains(s, "\\") && !(len(s) >= 2 && isASCIIAlpha(s[0]) && s[1] == ':') {
		if homeCtx.isHomePath(s) {
			return "~"
		}
	}

	// 2. Bare label (no path separators): never persist the local home username verbatim.
	if !strings.ContainsAny(s, "/\\") {
		if len(s) >= 2 && isASCIIAlpha(s[0]) && s[1] == ':' {
			rest := strings.TrimSpace(s[2:])
			if rest == "" || rest == "." || rest == ".." {
				return ""
			}
			if homeCtx.matchesBaseName(rest) {
				return "~"
			}
			return cleanField(rest, 28)
		}
		if s == "." || s == ".." {
			return ""
		}
		if homeCtx.matchesBaseName(s) {
			return "~"
		}
		return cleanField(s, 28)
	}

	// 3. Cross-platform lexical normalization: fold backslashes to forward slashes,
	//    strip Windows extended prefixes (\\?\), UNC roots (\\server\share), and
	//    drive prefixes (C:\...).
	norm := strings.ReplaceAll(s, "\\", "/")
	hadWindowsPrefix := false

	if strings.HasPrefix(norm, "//?/") || strings.HasPrefix(norm, "//./") {
		hadWindowsPrefix = true
		norm = norm[4:]
		if strings.HasPrefix(strings.ToUpper(norm), "UNC/") {
			norm = "//" + norm[4:]
		}
	}

	if strings.HasPrefix(norm, "//") {
		hadWindowsPrefix = true
		rest := strings.TrimLeft(norm, "/")
		parts := strings.Split(rest, "/")
		if len(parts) <= 2 {
			return ""
		}
		norm = "/" + strings.Join(parts[2:], "/")
	}

	if len(norm) >= 2 && isASCIIAlpha(norm[0]) && norm[1] == ':' {
		hadWindowsPrefix = true
		norm = norm[2:]
		if norm == "" || norm == "/" {
			return ""
		}
		if !strings.HasPrefix(norm, "/") {
			norm = "/" + norm
		}
	}

	if norm == "~" || strings.HasPrefix(norm, "~/") {
		cleaned := path.Clean(norm)
		if cleaned == "~" {
			return "~"
		}
		norm = cleaned
	}

	cleaned := path.Clean(norm)
	if cleaned == "" || cleaned == "." || cleaned == ".." || cleaned == "/" {
		return ""
	}
	if cleaned == "~" {
		return "~"
	}

	if !hadWindowsPrefix && homeCtx.isHomePath(cleaned) {
		return "~"
	}

	if hadWindowsPrefix && isWindowsUserHomePath(cleaned) {
		return "~"
	}
	if !hadWindowsPrefix && isPosixUserHomePath(cleaned) {
		return "~"
	}

	base := path.Base(cleaned)
	if base == "" || base == "." || base == ".." || base == "/" {
		return ""
	}
	if strings.ContainsAny(base, "/\\:") {
		return ""
	}
	return cleanField(base, 28)
}

// EffectiveState returns the state to display at time now, automatically
// decaying stale non-idle events to StateIdle once idleAfter elapses (e.g. if
// an AI CLI exits or crashes without firing a Stop hook). Setting idleAfter <= 0
// disables automatic staleness decay.
func (e Event) EffectiveState(now time.Time, idleAfter time.Duration) (sprite.BuddyState, bool) {
	st := e.State
	if !st.IsValid() {
		return sprite.StateIdle, false
	}
	if st == sprite.StateIdle || idleAfter <= 0 || e.UpdatedAt.IsZero() {
		return st, false
	}
	limit := idleAfter
	if st == sprite.StateWaitingApproval && limit < MinApprovalHold {
		limit = MinApprovalHold
	}
	if now.Sub(e.UpdatedAt) > limit {
		return sprite.StateIdle, true
	}
	return st, false
}

// MergeWithPrevious reconciles edge-triggered subagent counters (+1/-1) with
// the last persisted event from the same source/session.
func (e Event) MergeWithPrevious(prev *Event) Event {
	if prev == nil {
		return e
	}
	sameSession := prev.Source == e.Source &&
		((e.SessionKey != "" && prev.SessionKey != "" && e.SessionKey == prev.SessionKey) ||
			((e.SessionKey == "" || prev.SessionKey == "") &&
				(e.SessionID == "" || prev.SessionID == "" || e.SessionID == prev.SessionID)))
	if !sameSession {
		return e
	}
	if e.Workspace == "" && prev.Workspace != "" {
		e.Workspace = prev.Workspace
	}
	if e.subagentDelta == 0 {
		return e
	}
	next := prev.SubagentCount + e.subagentDelta
	if next < 0 {
		next = 0
	}
	e.SubagentCount = next
	if e.subagentDelta < 0 && next > 0 {
		e.State = sprite.StateSubagentsRunning
	}
	return e
}
