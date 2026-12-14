package adapter

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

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

// Event is the canonical, sandbox-sanitized session state persisted by
// `hexmoss emit` and consumed by `hexmoss watch`.
type Event struct {
	Version           int               `json:"version"`
	Source            Source            `json:"source"`
	State             sprite.BuddyState `json:"state"`
	SubagentCount     int               `json:"subagent_count,omitempty"`
	Label             string            `json:"label,omitempty"`
	Model             string            `json:"model,omitempty"`
	Branch            string            `json:"branch,omitempty"`
	Workspace         string            `json:"workspace,omitempty"`
	ContextPct        int               `json:"context_percent,omitempty"`
	SessionID         string            `json:"session_id,omitempty"`
	TerminalProgram   string            `json:"terminal_program,omitempty"`
	TerminalSessionID string            `json:"terminal_session_id,omitempty"`
	TerminalTTY       string            `json:"terminal_tty,omitempty"`
	HostPID           int               `json:"host_pid,omitempty"`
	UpdatedAt         time.Time         `json:"updated_at"`
	RawEvent          string            `json:"raw_event,omitempty"`

	// subagentDelta is an internal hint (+1 / -1) for hook-based CLIs (such as
	// Claude Code SubagentStart/SubagentStop) that emit lifecycle edges rather
	// than full running-subagent arrays.
	subagentDelta int
}

// Sanitize strips any ANSI/VT escape sequences or control characters from all
// untrusted string fields and clamps display widths safely.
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
	e.SessionID = cleanField(e.SessionID, 64)
	e.TerminalProgram = cleanField(e.TerminalProgram, 32)
	e.TerminalSessionID = cleanField(e.TerminalSessionID, 96)
	e.TerminalTTY = cleanField(e.TerminalTTY, 48)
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
		(e.SessionID == "" || prev.SessionID == "" || e.SessionID == prev.SessionID)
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
