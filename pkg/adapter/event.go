package adapter

import (
	"fmt"
	"math"
	"os"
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
	e.Workspace = cleanField(e.Workspace, 28)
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

// WorkspaceBaseName converts a raw working directory path or project name into
// a concise, privacy-safe display label (basename only — never full home paths
// or personal usernames; the bare user home directory maps to "~").
func WorkspaceBaseName(rawPath string) string {
	s := strings.TrimSpace(sprite.SanitizeLine(rawPath))
	if s == "" {
		return ""
	}
	if s == "~" {
		return "~"
	}
	cleaned := filepath.Clean(s)
	if cleaned == "." || cleaned == string(filepath.Separator) || cleaned == "/" {
		return ""
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		if cleaned == filepath.Clean(home) {
			return "~"
		}
	}
	base := filepath.Base(cleaned)
	if base == "" || base == "." || base == string(filepath.Separator) || base == "/" {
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
