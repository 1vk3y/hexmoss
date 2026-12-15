package adapter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/1vk3y/hexmoss/pkg/sprite"
)

// Normalize parses a raw JSON payload emitted by an AI CLI hook, notify command,
// plugin event, or session-state pipe and converts it into a sanitized canonical
// Event. When source is SourceAuto (or empty), the schema is auto-detected.
func Normalize(source Source, raw []byte, now time.Time) (Event, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return Event{}, fmt.Errorf("empty payload")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	if source == "" || source == SourceAuto {
		source = DetectSource(trimmed)
	}

	var (
		ev  Event
		err error
	)
	switch source {
	case SourceAgy:
		ev, err = parseAgy(trimmed, now)
	case SourceClaude:
		ev, err = parseClaude(trimmed, now)
	case SourceGemini:
		ev, err = parseGemini(trimmed, now)
	case SourceCodex:
		ev, err = parseCodex(trimmed, now)
	case SourceOpenCode:
		ev, err = parseOpenCode(trimmed, now)
	case SourceGeneric:
		ev, err = parseGeneric(trimmed, now)
	default:
		return Event{}, fmt.Errorf("unsupported source %q", source)
	}
	if err != nil {
		return Event{}, err
	}
	ev.Sanitize()
	return ev, nil
}

// DetectSource inspects distinct JSON field names and event names to identify
// which AI CLI produced raw. Falls back to SourceGeneric when ambiguous.
func DetectSource(raw []byte) Source {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(raw, &probe); err != nil {
		return SourceGeneric
	}
	if _, ok := probe["agent_state"]; ok {
		return SourceAgy
	}
	if _, ok := probe["tool_confirmation_pending"]; ok {
		return SourceAgy
	}
	if _, ok := probe["terminationReason"]; ok {
		return SourceAgy
	}
	if _, ok := probe["fullyIdle"]; ok {
		return SourceAgy
	}
	// Codex CLI: legacy notify uses hyphenated keys (thread-id / turn-id),
	// modern hooks.json uses snake_case keys (thread_id / turn_id).
	if _, ok := probe["thread-id"]; ok {
		return SourceCodex
	}
	if _, ok := probe["turn-id"]; ok {
		return SourceCodex
	}
	if _, ok := probe["thread_id"]; ok {
		return SourceCodex
	}
	if _, ok := probe["turn_id"]; ok {
		return SourceCodex
	}
	if rawType, ok := probe["type"]; ok {
		var typ string
		if json.Unmarshal(rawType, &typ) == nil {
			lt := strings.ToLower(strings.TrimSpace(typ))
			if strings.HasPrefix(lt, "session.") || strings.HasPrefix(lt, "permission.") || strings.HasPrefix(lt, "tool.execute.") {
				return SourceOpenCode
			}
			if strings.HasPrefix(lt, "agent-turn-") || lt == "approval-requested" || lt == "exec-approval-request" || lt == "turn_failed" {
				return SourceCodex
			}
		}
	}
	if rawHook, ok := probe["hook_event_name"]; ok {
		var name string
		if json.Unmarshal(rawHook, &name) == nil {
			switch name {
			case "BeforeAgent", "AfterAgent", "BeforeModel", "AfterModel", "BeforeTool", "AfterTool", "BeforeToolSelection":
				return SourceGemini
			case "PreInvocation", "PostInvocation":
				return SourceAgy
			default:
				return SourceClaude
			}
		}
		return SourceClaude
	}
	if rawSrc, ok := probe["source"]; ok {
		var s string
		if json.Unmarshal(rawSrc, &s) == nil {
			if parsed, err := ParseSource(s); err == nil && parsed != SourceAuto {
				return parsed
			}
		}
	}
	if _, ok := probe["conversation_id"]; ok {
		return SourceAgy
	}
	if _, ok := probe["conversation_title"]; ok {
		return SourceAgy
	}
	return SourceGeneric
}

// agyPayload supports both agy's official real-time title/statusLine JSON
// snapshot (where model, workspace, vcs, and context_window are nested objects)
// as well as legacy flat fields and agy hooks.json lifecycle payloads.
type agyPayload struct {
	AgentState              string                `json:"agent_state"`
	ToolConfirmationPending bool                  `json:"tool_confirmation_pending"`
	Subagents               []sprite.SubagentInfo `json:"subagents"`
	TaskCount               int                   `json:"task_count"`
	Model                   json.RawMessage       `json:"model"`
	ContextPercent          int                   `json:"context_percent"`
	ContextWindow           *struct {
		UsedPercentage float64 `json:"used_percentage"`
	} `json:"context_window"`
	Branch string `json:"branch"`
	VCS    *struct {
		Branch string `json:"branch"`
		Dirty  bool   `json:"dirty"`
	} `json:"vcs"`
	SessionID         string          `json:"session_id"`
	ConversationID    string          `json:"conversation_id"`
	ConversationTitle string          `json:"conversation_title"`
	Workspace         json.RawMessage `json:"workspace"`
	CWD               string          `json:"cwd"`

	// hooks.json fields
	HookEventName     string `json:"hook_event_name"`
	ToolName          string `json:"tool_name"`
	TerminationReason string `json:"terminationReason"`
	FullyIdle         *bool  `json:"fullyIdle"`
}

func parseAgy(raw []byte, now time.Time) (Event, error) {
	var p agyPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return Event{}, fmt.Errorf("parse agy payload: %w", err)
	}

	ctxPct := p.ContextPercent
	if ctxPct == 0 && p.ContextWindow != nil && p.ContextWindow.UsedPercentage > 0 {
		ctxPct = int(math.Round(p.ContextWindow.UsedPercentage))
	}
	branch := strings.TrimSpace(p.Branch)
	if branch == "" && p.VCS != nil {
		branch = strings.TrimSpace(p.VCS.Branch)
	}
	sessionID := strings.TrimSpace(p.SessionID)
	if sessionID == "" {
		sessionID = strings.TrimSpace(p.ConversationID)
	}
	modelName := extractFlexibleField(p.Model, "display_name", "name", "id")
	wsRaw := extractFlexibleField(p.Workspace, "current_dir", "project_dir", "name")
	if wsRaw == "" {
		wsRaw = p.CWD
	}

	ev := Event{
		Version:    SchemaVersion,
		Source:     SourceAgy,
		Model:      modelName,
		Branch:     branch,
		Workspace:  WorkspaceBaseName(wsRaw),
		ContextPct: ctxPct,
		SessionID:  sessionID,
		UpdatedAt:  now.UTC(),
	}

	// Prefer live snapshot schema when agent_state, tool_confirmation_pending, or subagents are present.
	if p.AgentState != "" || p.ToolConfirmationPending || len(p.Subagents) > 0 {
		snap := sprite.SessionSnapshot{
			AgentState:              p.AgentState,
			ToolConfirmationPending: p.ToolConfirmationPending,
			Subagents:               p.Subagents,
			TaskCount:               p.TaskCount,
			Model:                   modelName,
			ContextPercent:          ctxPct,
			Branch:                  branch,
			SessionID:               sessionID,
		}
		ev.State = sprite.ResolveState(snap)
		ev.SubagentCount = sprite.RunningSubagentCount(snap)
		ev.RawEvent = p.AgentState
		if p.ToolName != "" {
			ev.Label = shortToolLabel(p.ToolName)
		} else if p.AgentState != "" && ev.State == sprite.StateWorking {
			ev.Label = strings.ToLower(strings.TrimSpace(p.AgentState))
		}
		return ev, nil
	}

	// Hook event mode (hooks.json)
	ev.RawEvent = p.HookEventName
	switch strings.TrimSpace(p.HookEventName) {
	case "PreToolUse", "PostToolUse", "PreInvocation":
		ev.State = sprite.StateWorking
		ev.Label = shortToolLabel(p.ToolName)
	case "PostInvocation":
		ev.State = sprite.StateWorking
	case "Stop":
		reason := strings.ToUpper(strings.TrimSpace(p.TerminationReason))
		if reason == "ERROR" {
			ev.State = sprite.StateError
			ev.Label = "error"
		} else {
			ev.State = sprite.StateIdle
		}
	case "SessionStart":
		ev.State = sprite.StateIdle
	default:
		if strings.EqualFold(p.TerminationReason, "ERROR") {
			ev.State = sprite.StateError
		} else if p.FullyIdle != nil && !*p.FullyIdle {
			ev.State = sprite.StateWorking
		} else {
			ev.State = sprite.StateIdle
		}
	}
	return ev, nil
}

// FormatAgyTitle renders a clean single-line window title from an agy `title`
// JSON payload so `hexmoss emit --from agy --passthrough-title` can act as a
// drop-in `title` script without touching `statusLine`.
func FormatAgyTitle(raw []byte) string {
	var p agyPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return "agy"
	}
	snap := sprite.SessionSnapshot{
		AgentState:              p.AgentState,
		ToolConfirmationPending: p.ToolConfirmationPending,
		Subagents:               p.Subagents,
	}
	st := sprite.ResolveState(snap)
	icon := "·"
	switch st {
	case sprite.StateWaitingApproval:
		icon = "◈"
	case sprite.StateError:
		icon = "✕"
	case sprite.StateSubagentsRunning:
		icon = "⚡"
	case sprite.StateWorking, sprite.StateThinking:
		icon = "✦"
	}
	homeCtx := resolveHomeDirContext()
	title := cleanField(p.ConversationTitle, 40)
	if looksLikeUnsafePathOrHome(title, homeCtx) {
		title = ""
	}
	if title == "" {
		dir := extractFlexibleField(p.Workspace, "current_dir", "project_dir", "name")
		if dir == "" {
			dir = strings.TrimSpace(p.CWD)
		}
		if dir != "" {
			title = WorkspaceBaseName(dir)
		}
	}
	if title == "" {
		return icon + " agy"
	}
	return fmt.Sprintf("%s agy · %s", icon, title)
}

type claudePayload struct {
	HookEventName    string          `json:"hook_event_name"`
	SessionID        string          `json:"session_id"`
	CWD              string          `json:"cwd"`
	ToolName         string          `json:"tool_name"`
	NotificationType string          `json:"notification_type"`
	Message          string          `json:"message"`
	AgentType        string          `json:"agent_type"`    // official Claude Code SubagentStart field
	SubagentType     string          `json:"subagent_type"` // alias / older hook payloads
	Error            json.RawMessage `json:"error"`
}

func parseClaude(raw []byte, now time.Time) (Event, error) {
	var p claudePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return Event{}, fmt.Errorf("parse claude payload: %w", err)
	}
	ev := Event{
		Version:   SchemaVersion,
		Source:    SourceClaude,
		SessionID: p.SessionID,
		Workspace: WorkspaceBaseName(p.CWD),
		RawEvent:  p.HookEventName,
		UpdatedAt: now.UTC(),
	}

	switch strings.TrimSpace(p.HookEventName) {
	case "PermissionRequest":
		ev.State = sprite.StateWaitingApproval
		ev.Label = shortToolLabel(p.ToolName)
		if ev.Label == "" {
			ev.Label = "approve?"
		}
	case "Notification":
		nt := strings.ToLower(strings.TrimSpace(p.NotificationType))
		msg := strings.ToLower(p.Message)
		switch {
		case nt == "permission_prompt" || nt == "elicitation_dialog" || strings.Contains(msg, "permission") || strings.Contains(msg, "approval"):
			ev.State = sprite.StateWaitingApproval
			ev.Label = shortToolLabel(p.ToolName)
			if ev.Label == "" {
				ev.Label = "approve?"
			}
		case nt == "idle_prompt" || strings.Contains(msg, "waiting for input"):
			ev.State = sprite.StateIdle
		default:
			ev.State = sprite.StateWorking
		}
	case "PostToolUseFailure", "StopFailure":
		ev.State = sprite.StateError
		ev.Label = shortToolLabel(p.ToolName)
		if ev.Label == "" {
			ev.Label = "error"
		}
	case "SubagentStart":
		ev.State = sprite.StateSubagentsRunning
		ev.SubagentCount = 1
		ev.subagentDelta = 1
		agentLabel := p.AgentType
		if agentLabel == "" {
			agentLabel = p.SubagentType
		}
		ev.Label = shortToolLabel(agentLabel)
	case "SubagentStop":
		ev.State = sprite.StateWorking
		ev.subagentDelta = -1
	case "PreToolUse":
		tn := strings.ToLower(strings.TrimSpace(p.ToolName))
		if tn == "task" || tn == "agent" {
			ev.State = sprite.StateSubagentsRunning
			ev.SubagentCount = 1
			ev.Label = "subagent"
		} else {
			ev.State = sprite.StateWorking
			ev.Label = shortToolLabel(p.ToolName)
		}
	case "PostToolUse":
		if hasNonEmptyJSON(p.Error) {
			ev.State = sprite.StateError
		} else {
			ev.State = sprite.StateWorking
		}
		ev.Label = shortToolLabel(p.ToolName)
	case "UserPromptSubmit":
		ev.State = sprite.StateThinking
		ev.Label = "thinking"
	case "Stop", "SessionStart", "SessionEnd":
		ev.State = sprite.StateIdle
	default:
		ev.State = sprite.StateIdle
	}
	return ev, nil
}

type geminiPayload struct {
	HookEventName    string          `json:"hook_event_name"`
	SessionID        string          `json:"session_id"`
	CWD              string          `json:"cwd"`
	ToolName         string          `json:"tool_name"`
	NotificationType string          `json:"notification_type"`
	Message          string          `json:"message"`
	Status           string          `json:"status"`
	Error            json.RawMessage `json:"error"`
}

func parseGemini(raw []byte, now time.Time) (Event, error) {
	var p geminiPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return Event{}, fmt.Errorf("parse gemini payload: %w", err)
	}
	ev := Event{
		Version:   SchemaVersion,
		Source:    SourceGemini,
		SessionID: p.SessionID,
		Workspace: WorkspaceBaseName(p.CWD),
		RawEvent:  p.HookEventName,
		UpdatedAt: now.UTC(),
	}

	switch strings.TrimSpace(p.HookEventName) {
	case "Notification":
		nt := strings.ToLower(strings.TrimSpace(p.NotificationType))
		msg := strings.ToLower(p.Message)
		if strings.Contains(nt, "permission") || strings.Contains(nt, "confirm") || strings.Contains(nt, "approval") ||
			strings.Contains(msg, "permission") || strings.Contains(msg, "approval") {
			ev.State = sprite.StateWaitingApproval
			ev.Label = shortToolLabel(p.ToolName)
			if ev.Label == "" {
				ev.Label = "approve?"
			}
		} else {
			ev.State = sprite.StateWorking
		}
	case "BeforeTool":
		ev.State = sprite.StateWorking
		ev.Label = shortToolLabel(p.ToolName)
	case "AfterTool", "AfterModel":
		if strings.EqualFold(p.Status, "error") || hasNonEmptyJSON(p.Error) {
			ev.State = sprite.StateError
		} else {
			ev.State = sprite.StateWorking
		}
		ev.Label = shortToolLabel(p.ToolName)
	case "BeforeAgent", "BeforeModel", "BeforeToolSelection":
		ev.State = sprite.StateThinking
		ev.Label = "thinking"
	case "AfterAgent", "SessionStart", "SessionEnd":
		if strings.EqualFold(p.Status, "error") || hasNonEmptyJSON(p.Error) {
			ev.State = sprite.StateError
		} else {
			ev.State = sprite.StateIdle
		}
	default:
		ev.State = sprite.StateIdle
	}
	return ev, nil
}

// codexPayload supports both modern Codex CLI lifecycle hooks (~/.codex/hooks.json,
// sending hook_event_name + thread_id) and legacy top-level `notify` payloads
// (sending type + thread-id).
type codexPayload struct {
	// Modern hooks.json fields
	HookEventName string `json:"hook_event_name"`
	ThreadIDSnake string `json:"thread_id"`
	CWD           string `json:"cwd"`
	ToolName      string `json:"tool_name"`
	ToolInput     *struct {
		Command json.RawMessage `json:"command"`
	} `json:"tool_input"`
	NotificationType string `json:"notification_type"`
	Message          string `json:"message"`

	// Legacy notify fields
	Type     string          `json:"type"`
	ThreadID string          `json:"thread-id"`
	Command  json.RawMessage `json:"command"`
	Error    json.RawMessage `json:"error"`
}

func parseCodex(raw []byte, now time.Time) (Event, error) {
	var p codexPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return Event{}, fmt.Errorf("parse codex payload: %w", err)
	}
	sessionID := p.ThreadIDSnake
	if sessionID == "" {
		sessionID = p.ThreadID
	}
	ev := Event{
		Version:   SchemaVersion,
		Source:    SourceCodex,
		SessionID: sessionID,
		Workspace: WorkspaceBaseName(p.CWD),
		UpdatedAt: now.UTC(),
	}

	// Modern hooks.json lifecycle events (Codex CLI stable `hooks` feature).
	if strings.TrimSpace(p.HookEventName) != "" {
		ev.RawEvent = p.HookEventName
		switch strings.TrimSpace(p.HookEventName) {
		case "PermissionRequest":
			ev.State = sprite.StateWaitingApproval
			ev.Label = shortToolLabel(p.ToolName)
			if ev.Label == "" {
				ev.Label = "approve?"
			}
		case "Notification":
			nt := strings.ToLower(strings.TrimSpace(p.NotificationType))
			msg := strings.ToLower(p.Message)
			if strings.Contains(nt, "permission") || strings.Contains(nt, "approval") ||
				strings.Contains(msg, "permission") || strings.Contains(msg, "approval") {
				ev.State = sprite.StateWaitingApproval
				ev.Label = shortToolLabel(p.ToolName)
				if ev.Label == "" {
					ev.Label = "approve?"
				}
			} else {
				ev.State = sprite.StateWorking
			}
		case "PostToolUseFailure", "StopFailure":
			ev.State = sprite.StateError
			ev.Label = shortToolLabel(p.ToolName)
			if ev.Label == "" {
				ev.Label = "error"
			}
		case "PreToolUse", "PostToolUse":
			if hasNonEmptyJSON(p.Error) {
				ev.State = sprite.StateError
			} else {
				ev.State = sprite.StateWorking
			}
			if lbl := shortToolLabel(p.ToolName); lbl != "" {
				ev.Label = lbl
			} else if p.ToolInput != nil {
				ev.Label = firstSafeCommandToken(extractFlexibleField(p.ToolInput.Command, "command", "cmd"))
			}
		case "SubagentStart":
			ev.State = sprite.StateSubagentsRunning
			ev.SubagentCount = 1
			ev.subagentDelta = 1
		case "SubagentStop":
			ev.State = sprite.StateWorking
			ev.subagentDelta = -1
		case "UserPromptSubmit":
			ev.State = sprite.StateWorking
			ev.Label = "thinking"
		case "Stop", "SessionStart", "SessionEnd":
			ev.State = sprite.StateIdle
		default:
			ev.State = sprite.StateIdle
		}
		return ev, nil
	}

	// Legacy top-level `notify` payload.
	ev.RawEvent = p.Type
	switch strings.ToLower(strings.TrimSpace(p.Type)) {
	case "approval-requested", "exec-approval-request", "apply-patch-approval-request":
		ev.State = sprite.StateWaitingApproval
		// Only trusted tool metadata may populate approval labels; never extract
		// raw command text (which may contain env assignments, secrets, or paths).
		ev.Label = shortToolLabel(p.ToolName)
		if ev.Label == "" {
			ev.Label = "approve?"
		}
	case "error", "turn_failed", "task_failed":
		ev.State = sprite.StateError
	case "agent-turn-start", "task_started", "exec_command_begin", "patch_apply_begin":
		ev.State = sprite.StateWorking
		ev.Label = firstSafeCommandToken(extractFlexibleField(p.Command, "command", "cmd"))
	case "subagent-start", "subagents_running":
		ev.State = sprite.StateSubagentsRunning
		ev.SubagentCount = 1
	case "agent-turn-complete", "task_complete", "idle":
		ev.State = sprite.StateIdle
	default:
		if hasNonEmptyJSON(p.Error) {
			ev.State = sprite.StateError
		} else {
			ev.State = sprite.StateIdle
		}
	}
	return ev, nil
}

// openCodePayload supports OpenCode's `@opencode-ai/plugin` event bus objects
// (`session.status`, `session.idle`, `session.error`, `permission.updated`,
// `permission.asked`, `permission.replied`, `tool.execute.before/after`).
type openCodePayload struct {
	Type       string `json:"type"`
	Properties *struct {
		SessionID  string          `json:"sessionID"`
		CWD        string          `json:"cwd"`
		Directory  string          `json:"directory"`
		Status     json.RawMessage `json:"status"`
		Tool       string          `json:"tool"`
		Permission json.RawMessage `json:"permission"`
		Title      string          `json:"title"`
		Error      json.RawMessage `json:"error"`
	} `json:"properties"`
	SessionID string          `json:"session_id"`
	CWD       string          `json:"cwd"`
	Directory string          `json:"directory"`
	Status    json.RawMessage `json:"status"`
	Tool      string          `json:"tool"`
}

func parseOpenCode(raw []byte, now time.Time) (Event, error) {
	var p openCodePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return Event{}, fmt.Errorf("parse opencode payload: %w", err)
	}
	sid := p.SessionID
	tool := p.Tool
	statusRaw := p.Status
	wsRaw := p.CWD
	if wsRaw == "" {
		wsRaw = p.Directory
	}
	if p.Properties != nil {
		if sid == "" {
			sid = p.Properties.SessionID
		}
		if tool == "" {
			tool = p.Properties.Tool
		}
		if len(statusRaw) == 0 {
			statusRaw = p.Properties.Status
		}
		if wsRaw == "" {
			wsRaw = p.Properties.CWD
		}
		if wsRaw == "" {
			wsRaw = p.Properties.Directory
		}
	}
	ev := Event{
		Version:   SchemaVersion,
		Source:    SourceOpenCode,
		SessionID: sid,
		Workspace: WorkspaceBaseName(wsRaw),
		RawEvent:  p.Type,
		UpdatedAt: now.UTC(),
	}

	switch strings.ToLower(strings.TrimSpace(p.Type)) {
	case "permission.asked", "permission.updated":
		ev.State = sprite.StateWaitingApproval
		permLabel := tool
		if permLabel == "" && p.Properties != nil {
			permLabel = extractRawFlexibleField(p.Properties.Permission, "type", "tool", "name")
			if permLabel == "" {
				permLabel = p.Properties.Title
			}
		}
		ev.Label = shortToolLabel(permLabel)
		if ev.Label == "" {
			ev.Label = "approve?"
		}
	case "permission.replied":
		ev.State = sprite.StateWorking
	case "session.error":
		ev.State = sprite.StateError
		ev.Label = "error"
	case "session.idle":
		ev.State = sprite.StateIdle
	case "session.status":
		st := strings.ToLower(extractFlexibleField(statusRaw, "type", "status", "state"))
		switch st {
		case "busy", "running", "working", "retry":
			ev.State = sprite.StateWorking
			ev.Label = st
		case "error", "failed":
			ev.State = sprite.StateError
		default:
			ev.State = sprite.StateIdle
		}
	case "tool.execute.before", "tool.execute.after":
		if p.Properties != nil && hasNonEmptyJSON(p.Properties.Error) {
			ev.State = sprite.StateError
		} else {
			ev.State = sprite.StateWorking
		}
		ev.Label = shortToolLabel(tool)
	default:
		ev.State = sprite.StateIdle
	}
	return ev, nil
}

type genericPayload struct {
	Source        string `json:"source"`
	State         string `json:"state"`
	SubagentCount int    `json:"subagent_count"`
	Label         string `json:"label"`
	Model         string `json:"model"`
	Branch        string `json:"branch"`
	ContextPct    int    `json:"context_percent"`
	SessionID     string `json:"session_id"`
}

func parseGeneric(raw []byte, now time.Time) (Event, error) {
	var p genericPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return Event{}, fmt.Errorf("parse generic payload: %w", err)
	}
	st := sprite.StateIdle
	if strings.TrimSpace(p.State) != "" {
		parsed, err := sprite.ParseBuddyState(p.State)
		if err != nil {
			return Event{}, err
		}
		st = parsed
	}
	src := SourceGeneric
	if strings.TrimSpace(p.Source) != "" {
		if ps, err := ParseSource(p.Source); err == nil && ps != SourceAuto {
			src = ps
		}
	}
	return Event{
		Version:       SchemaVersion,
		Source:        src,
		State:         st,
		SubagentCount: p.SubagentCount,
		Label:         p.Label,
		Model:         p.Model,
		Branch:        p.Branch,
		ContextPct:    p.ContextPct,
		SessionID:     p.SessionID,
		UpdatedAt:     now.UTC(),
	}, nil
}

// extractFlexibleField safely extracts a string from a json.RawMessage that may
// be either a JSON string or a JSON object containing one of the preferred keys
// (or a string slice where the first element is returned). Never errors on
// unexpected shapes so upstream CLI schema evolution cannot break event parsing.
func extractFlexibleField(raw json.RawMessage, keys ...string) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return strings.TrimSpace(s)
	}
	var arr []string
	if json.Unmarshal(trimmed, &arr) == nil && len(arr) > 0 {
		return strings.TrimSpace(arr[0])
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(trimmed, &obj) == nil {
		for _, k := range keys {
			if v, ok := obj[k]; ok {
				var vs string
				if json.Unmarshal(v, &vs) == nil && strings.TrimSpace(vs) != "" {
					return strings.TrimSpace(vs)
				}
			}
		}
	}
	return ""
}

// extractRawFlexibleField is like extractFlexibleField except it preserves raw
// leading/trailing whitespace and control characters so callers such as
// shortToolLabel can reject malformed tool names before any lossy trimming.
func extractRawFlexibleField(raw json.RawMessage, keys ...string) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return s
	}
	var arr []string
	if json.Unmarshal(trimmed, &arr) == nil && len(arr) > 0 {
		return arr[0]
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(trimmed, &obj) == nil {
		for _, k := range keys {
			if v, ok := obj[k]; ok {
				var vs string
				if json.Unmarshal(v, &vs) == nil && vs != "" {
					return vs
				}
			}
		}
	}
	return ""
}

// hasNonEmptyJSON reports whether raw holds a non-null, non-empty, non-false JSON value.
func hasNonEmptyJSON(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 ||
		bytes.Equal(trimmed, []byte("null")) ||
		bytes.Equal(trimmed, []byte("false")) ||
		bytes.Equal(trimmed, []byte(`""`)) ||
		bytes.Equal(trimmed, []byte("{}")) ||
		bytes.Equal(trimmed, []byte("[]")) {
		return false
	}
	return true
}

func isUnsafeToolToken(s string) bool {
	if s == "" {
		return true
	}
	// Reject env assignments ('='), absolute/relative paths ('/', '\', '..'),
	// tilde paths/backups ('~'), Windows drive/URL colons (':'), or leading dot.
	if strings.ContainsAny(s, "=/\\~:") || strings.Contains(s, "..") || strings.HasPrefix(s, ".") {
		return true
	}
	return false
}

func shortToolLabel(tool string) string {
	// Validate the COMPLETE raw input BEFORE any trimming, lossy cleaning (such
	// as SanitizeLine), namespace stripping, or tokenizing so whitespace or
	// control characters (\t, \n, \r, ESC, BiDi) can never be stripped and
	// concatenated into a fake valid token (e.g. "make\ttest" -> "maketest",
	// "bash\t-c\tDEMO" -> "bash-cDEMO").
	if tool == "" {
		return ""
	}
	for _, r := range tool {
		if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ""
		}
	}
	if isUnsafeToolToken(tool) {
		return ""
	}
	t := tool
	// Trim long MCP namespaces like "mcp__github__create_issue" -> "create_issue".
	if idx := strings.LastIndex(t, "__"); idx >= 0 && idx+2 < len(t) {
		t = t[idx+2:]
	}
	if isUnsafeToolToken(t) {
		return ""
	}
	return sprite.TruncateToWidth(t, 18)
}

func firstSafeCommandToken(rawCmd string) string {
	for _, r := range rawCmd {
		if (unicode.IsControl(r) && !unicode.IsSpace(r)) || unicode.Is(unicode.Cf, r) {
			return ""
		}
	}
	fields := strings.Fields(rawCmd)
	if len(fields) == 0 {
		return ""
	}
	return shortToolLabel(fields[0])
}
