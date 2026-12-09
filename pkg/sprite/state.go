package sprite

import (
	"encoding/json"
	"fmt"
	"strings"
)

// BuddyState represents the visual animation state of Terminal Buddy.
type BuddyState string

const (
	StateIdle             BuddyState = "idle"
	StateThinking         BuddyState = "thinking"
	StateWorking          BuddyState = "working"
	StateSubagentsRunning BuddyState = "subagents_running"
	StateWaitingApproval  BuddyState = "waiting_approval"
	StateError            BuddyState = "error"
	StateSleeping         BuddyState = "sleeping"
	StateHatching         BuddyState = "hatching"
)

// AllStates returns the 5 canonical core states in display order.
func AllStates() []BuddyState {
	return []BuddyState{
		StateIdle,
		StateWorking,
		StateSubagentsRunning,
		StateWaitingApproval,
		StateError,
	}
}

// ExtendedStates returns optional M2+ posture states supported by species & egg packs.
func ExtendedStates() []BuddyState {
	return []BuddyState{
		StateThinking,
		StateSleeping,
		StateHatching,
	}
}

// IsValid reports whether s is one of the recognized BuddyState values.
func (s BuddyState) IsValid() bool {
	switch s {
	case StateIdle, StateThinking, StateWorking, StateSubagentsRunning, StateWaitingApproval, StateError, StateSleeping, StateHatching:
		return true
	default:
		return false
	}
}

// Label returns a short human-readable status label suitable for the dock footer.
func (s BuddyState) Label() string {
	switch s {
	case StateIdle:
		return "idle"
	case StateThinking:
		return "thinking"
	case StateWorking:
		return "working"
	case StateSubagentsRunning:
		return "subagents"
	case StateWaitingApproval:
		return "approval?"
	case StateError:
		return "error!"
	case StateSleeping:
		return "sleeping"
	case StateHatching:
		return "hatching"
	default:
		return string(s)
	}
}

// ParseBuddyState parses a state string (case-insensitive) including convenient aliases.
func ParseBuddyState(raw string) (BuddyState, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "idle":
		return StateIdle, nil
	case "thinking", "think", "reasoning", "planning":
		return StateThinking, nil
	case "working", "work", "tool_use", "reviewing":
		return StateWorking, nil
	case "subagents_running", "subagents", "subagent":
		return StateSubagentsRunning, nil
	case "waiting_approval", "approval", "waiting", "confirm":
		return StateWaitingApproval, nil
	case "error", "err", "fail", "failed":
		return StateError, nil
	case "sleeping", "sleep", "zzz", "nap":
		return StateSleeping, nil
	case "hatching", "hatch", "incubating":
		return StateHatching, nil
	default:
		return "", fmt.Errorf("unknown buddy state %q", raw)
	}
}

// SubagentInfo describes an active or historical subagent reported by agy.
type SubagentInfo struct {
	ID     string `json:"id,omitempty"`
	Name   string `json:"name,omitempty"`
	Role   string `json:"role,omitempty"`
	Status string `json:"status"`
}

// SessionSnapshot models the JSON session state payload emitted by agy
// (shared with statusLine and title integrations).
type SessionSnapshot struct {
	AgentState              string         `json:"agent_state"`
	ToolConfirmationPending bool           `json:"tool_confirmation_pending"`
	Subagents               []SubagentInfo `json:"subagents,omitempty"`
	TaskCount               int            `json:"task_count,omitempty"`
	TerminalWidth           int            `json:"terminal_width,omitempty"`
	TerminalHeight          int            `json:"terminal_height,omitempty"`
	Model                   string         `json:"model,omitempty"`
	ContextPercent          int            `json:"context_percent,omitempty"`
	Branch                  string         `json:"branch,omitempty"`
	SessionID               string         `json:"session_id,omitempty"`
}

// RunningSubagentCount returns the number of subagents whose status is "running".
func RunningSubagentCount(snapshot SessionSnapshot) int {
	count := 0
	for _, sa := range snapshot.Subagents {
		if strings.ToLower(strings.TrimSpace(sa.Status)) == "running" {
			count++
		}
	}
	return count
}

// ResolveState maps an agy SessionSnapshot to a BuddyState using strict priority:
//  1. tool_confirmation_pending == true -> StateWaitingApproval
//  2. agent_state == "error" -> StateError
//  3. any subagent entry has status == "running" -> StateSubagentsRunning
//  4. agent_state in {"thinking", "reasoning", "planning"} -> StateThinking
//  5. agent_state in {"working", "tool_use", "reviewing"} -> StateWorking
//  6. default -> StateIdle
func ResolveState(snapshot SessionSnapshot) BuddyState {
	if snapshot.ToolConfirmationPending {
		return StateWaitingApproval
	}

	agentState := strings.ToLower(strings.TrimSpace(snapshot.AgentState))
	if agentState == "error" {
		return StateError
	}

	if RunningSubagentCount(snapshot) > 0 {
		return StateSubagentsRunning
	}

	switch agentState {
	case "thinking", "reasoning", "planning":
		return StateThinking
	case "working", "tool_use", "reviewing":
		return StateWorking
	default:
		return StateIdle
	}
}

// ParseSessionSnapshot decodes a JSON payload from agy into a SessionSnapshot,
// accepting both agy's official nested schema (model.display_name, vcs.branch,
// context_window.used_percentage, conversation_id) and legacy flat strings.
func ParseSessionSnapshot(data []byte) (SessionSnapshot, error) {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return SessionSnapshot{}, fmt.Errorf("empty session snapshot payload")
	}
	var raw struct {
		AgentState              string          `json:"agent_state"`
		ToolConfirmationPending bool            `json:"tool_confirmation_pending"`
		Subagents               []SubagentInfo  `json:"subagents,omitempty"`
		TaskCount               int             `json:"task_count,omitempty"`
		TerminalWidth           int             `json:"terminal_width,omitempty"`
		TerminalHeight          int             `json:"terminal_height,omitempty"`
		Model                   json.RawMessage `json:"model,omitempty"`
		ContextPercent          int             `json:"context_percent,omitempty"`
		ContextWindow           *struct {
			UsedPercentage float64 `json:"used_percentage"`
		} `json:"context_window,omitempty"`
		Branch string `json:"branch,omitempty"`
		VCS    *struct {
			Branch string `json:"branch"`
		} `json:"vcs,omitempty"`
		SessionID      string `json:"session_id,omitempty"`
		ConversationID string `json:"conversation_id,omitempty"`
	}
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return SessionSnapshot{}, fmt.Errorf("parse session snapshot: %w", err)
	}

	modelStr := extractModelName(raw.Model)
	ctxPct := raw.ContextPercent
	if ctxPct == 0 && raw.ContextWindow != nil && raw.ContextWindow.UsedPercentage > 0 {
		ctxPct = int(raw.ContextWindow.UsedPercentage + 0.5)
	}
	branch := raw.Branch
	if branch == "" && raw.VCS != nil {
		branch = raw.VCS.Branch
	}
	sessionID := raw.SessionID
	if sessionID == "" {
		sessionID = raw.ConversationID
	}

	return SessionSnapshot{
		AgentState:              raw.AgentState,
		ToolConfirmationPending: raw.ToolConfirmationPending,
		Subagents:               raw.Subagents,
		TaskCount:               raw.TaskCount,
		TerminalWidth:           raw.TerminalWidth,
		TerminalHeight:          raw.TerminalHeight,
		Model:                   modelStr,
		ContextPercent:          ctxPct,
		Branch:                  branch,
		SessionID:               sessionID,
	}, nil
}

func extractModelName(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var obj struct {
		DisplayName string `json:"display_name"`
		Name        string `json:"name"`
		ID          string `json:"id"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		if obj.DisplayName != "" {
			return obj.DisplayName
		}
		if obj.Name != "" {
			return obj.Name
		}
		return obj.ID
	}
	return ""
}

// SpeedMode controls animation playback cadence and aligns with agy's
// runningLightSpeed setting ("fast", "medium", "slow", "off").
type SpeedMode string

const (
	SpeedFast   SpeedMode = "fast"
	SpeedMedium SpeedMode = "medium"
	SpeedSlow   SpeedMode = "slow"
	SpeedOff    SpeedMode = "off"
)

// IsValid reports whether m is a supported SpeedMode.
func (m SpeedMode) IsValid() bool {
	switch m {
	case SpeedFast, SpeedMedium, SpeedSlow, SpeedOff:
		return true
	default:
		return false
	}
}

// Multiplier returns the FPS scale factor for the speed mode.
// SpeedOff returns 0, freezing animations on frame 0 for reduced motion.
func (m SpeedMode) Multiplier() float64 {
	switch m {
	case SpeedFast:
		return 1.6
	case SpeedMedium:
		return 1.0
	case SpeedSlow:
		return 0.5
	case SpeedOff:
		return 0.0
	default:
		return 1.0
	}
}

// ParseSpeedMode parses a runningLightSpeed string into a SpeedMode.
func ParseSpeedMode(raw string) (SpeedMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "fast":
		return SpeedFast, nil
	case "medium", "normal", "":
		return SpeedMedium, nil
	case "slow":
		return SpeedSlow, nil
	case "off", "none", "reduced":
		return SpeedOff, nil
	default:
		return "", fmt.Errorf("invalid speed mode %q (expected fast, medium, slow, or off)", raw)
	}
}
