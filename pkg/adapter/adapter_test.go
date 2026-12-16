package adapter

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/1vk3y/hexmoss/pkg/sprite"
)

func TestParseSourceAndAliases(t *testing.T) {
	cases := map[string]Source{
		"":                SourceAuto,
		"auto":            SourceAuto,
		"agy":             SourceAgy,
		"antigravity-cli": SourceAgy,
		"claude":          SourceClaude,
		"claude-code":     SourceClaude,
		"gemini":          SourceGemini,
		"gemini-cli":      SourceGemini,
		"codex":           SourceCodex,
		"openai-codex":    SourceCodex,
		"opencode":        SourceOpenCode,
		"open-code":       SourceOpenCode,
		"generic":         SourceGeneric,
		"manual":          SourceGeneric,
	}
	for in, want := range cases {
		got, err := ParseSource(in)
		if err != nil || got != want {
			t.Fatalf("ParseSource(%q) = (%q, %v), want %q", in, got, err, want)
		}
	}
	if _, err := ParseSource("unknown-cli"); err == nil {
		t.Fatalf("expected error for unknown source")
	}
}

func TestNormalizeAutoDetectionAcrossCLIs(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		raw       string
		wantSrc   Source
		wantState sprite.BuddyState
		wantSub   int
		wantLabel string
	}{
		{
			name:      "agy snapshot waiting approval overrides subagents",
			raw:       `{"agent_state":"working","tool_confirmation_pending":true,"subagents":[{"status":"running"}],"context_window":{"used_percentage":42.6}}`,
			wantSrc:   SourceAgy,
			wantState: sprite.StateWaitingApproval,
			wantSub:   1,
		},
		{
			name:      "agy snapshot subagents running",
			raw:       `{"agent_state":"working","subagents":[{"name":"a","status":"running"},{"name":"b","status":"running"},{"name":"c","status":"completed"}]}`,
			wantSrc:   SourceAgy,
			wantState: sprite.StateSubagentsRunning,
			wantSub:   2,
		},
		{
			name:      "agy hook Stop with ERROR",
			raw:       `{"hook_event_name":"Stop","terminationReason":"ERROR"}`,
			wantSrc:   SourceAgy,
			wantState: sprite.StateError,
			wantLabel: "error",
		},
		{
			name:      "agy startup snapshot detected via conversation_id",
			raw:       `{"conversation_id":"conv-boot","model":{"id":"gemini-4","display_name":"Gemini 4"},"workspace":{"current_dir":"/workspace/hexmoss"}}`,
			wantSrc:   SourceAgy,
			wantState: sprite.StateIdle,
		},
		{
			name:      "claude PreToolUse MCP tool name shortened",
			raw:       `{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"mcp__github__create_issue"}`,
			wantSrc:   SourceClaude,
			wantState: sprite.StateWorking,
			wantLabel: "create_issue",
		},
		{
			name:      "claude PreToolUse Task treated as subagent",
			raw:       `{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"Task"}`,
			wantSrc:   SourceClaude,
			wantState: sprite.StateSubagentsRunning,
			wantSub:   1,
			wantLabel: "subagent",
		},
		{
			name:      "claude PermissionRequest",
			raw:       `{"hook_event_name":"PermissionRequest","tool_name":"Bash"}`,
			wantSrc:   SourceClaude,
			wantState: sprite.StateWaitingApproval,
			wantLabel: "Bash",
		},
		{
			name:      "claude Notification permission_prompt",
			raw:       `{"hook_event_name":"Notification","notification_type":"permission_prompt"}`,
			wantSrc:   SourceClaude,
			wantState: sprite.StateWaitingApproval,
		},
		{
			name:      "claude PostToolUseFailure",
			raw:       `{"hook_event_name":"PostToolUseFailure","tool_name":"Bash"}`,
			wantSrc:   SourceClaude,
			wantState: sprite.StateError,
			wantLabel: "Bash",
		},
		{
			name:      "claude StopFailure",
			raw:       `{"hook_event_name":"StopFailure","session_id":"s1","error":{"message":"rate limit"}}`,
			wantSrc:   SourceClaude,
			wantState: sprite.StateError,
			wantLabel: "error",
		},
		{
			name:      "claude SubagentStart official agent_type",
			raw:       `{"hook_event_name":"SubagentStart","session_id":"s1","agent_type":"Explore"}`,
			wantSrc:   SourceClaude,
			wantState: sprite.StateSubagentsRunning,
			wantSub:   1,
			wantLabel: "Explore",
		},
		{
			name:      "claude PostToolUse object error",
			raw:       `{"hook_event_name":"PostToolUse","tool_name":"Bash","error":{"message":"boom"}}`,
			wantSrc:   SourceClaude,
			wantState: sprite.StateError,
			wantLabel: "Bash",
		},
		{
			name:      "gemini BeforeTool",
			raw:       `{"hook_event_name":"BeforeTool","tool_name":"run_shell_command"}`,
			wantSrc:   SourceGemini,
			wantState: sprite.StateWorking,
			wantLabel: "run_shell_command",
		},
		{
			name:      "gemini AfterTool object error",
			raw:       `{"hook_event_name":"AfterTool","tool_name":"write_file","error":{"code":500,"message":"disk full"}}`,
			wantSrc:   SourceGemini,
			wantState: sprite.StateError,
			wantLabel: "write_file",
		},
		{
			name:      "gemini AfterAgent error",
			raw:       `{"hook_event_name":"AfterAgent","status":"error"}`,
			wantSrc:   SourceGemini,
			wantState: sprite.StateError,
		},
		{
			name:      "codex modern hooks PermissionRequest not misclassified as claude",
			raw:       `{"hook_event_name":"PermissionRequest","thread_id":"thr-1","turn_id":"turn-2","tool_name":"shell"}`,
			wantSrc:   SourceCodex,
			wantState: sprite.StateWaitingApproval,
			wantLabel: "shell",
		},
		{
			name:      "codex modern hooks PreToolUse with tool_input command fallback",
			raw:       `{"hook_event_name":"PreToolUse","thread_id":"thr-1","tool_input":{"command":"go test ./..."}}`,
			wantSrc:   SourceCodex,
			wantState: sprite.StateWorking,
			wantLabel: "go",
		},
		{
			name:      "codex modern hooks PostToolUseFailure",
			raw:       `{"hook_event_name":"PostToolUseFailure","thread_id":"thr-1"}`,
			wantSrc:   SourceCodex,
			wantState: sprite.StateError,
			wantLabel: "error",
		},
		{
			name:      "codex modern hooks Stop",
			raw:       `{"hook_event_name":"Stop","thread_id":"thr-1","turn_id":"turn-2"}`,
			wantSrc:   SourceCodex,
			wantState: sprite.StateIdle,
		},
		{
			name:      "codex agent-turn-complete",
			raw:       `{"type":"agent-turn-complete","thread-id":"t-123","turn-id":"1"}`,
			wantSrc:   SourceCodex,
			wantState: sprite.StateIdle,
		},
		{
			name:      "codex approval-requested",
			raw:       `{"type":"approval-requested","thread-id":"t-123"}`,
			wantSrc:   SourceCodex,
			wantState: sprite.StateWaitingApproval,
		},
		{
			name:      "opencode session.status busy object",
			raw:       `{"type":"session.status","properties":{"sessionID":"oc-1","status":{"type":"busy"}}}`,
			wantSrc:   SourceOpenCode,
			wantState: sprite.StateWorking,
			wantLabel: "busy",
		},
		{
			name:      "opencode session.status idle object",
			raw:       `{"type":"session.status","properties":{"sessionID":"oc-1","status":{"type":"idle"}}}`,
			wantSrc:   SourceOpenCode,
			wantState: sprite.StateIdle,
		},
		{
			name:      "opencode session.status error",
			raw:       `{"type":"session.status","properties":{"sessionID":"oc-1","status":{"type":"error"}}}`,
			wantSrc:   SourceOpenCode,
			wantState: sprite.StateError,
		},
		{
			name:      "opencode session.idle",
			raw:       `{"type":"session.idle","properties":{"sessionID":"oc-1"}}`,
			wantSrc:   SourceOpenCode,
			wantState: sprite.StateIdle,
		},
		{
			name:      "opencode session.error",
			raw:       `{"type":"session.error","properties":{"sessionID":"oc-1","error":{"name":"APIError"}}}`,
			wantSrc:   SourceOpenCode,
			wantState: sprite.StateError,
			wantLabel: "error",
		},
		{
			name:      "opencode permission.asked with tool",
			raw:       `{"type":"permission.asked","properties":{"sessionID":"oc-1","tool":"bash"}}`,
			wantSrc:   SourceOpenCode,
			wantState: sprite.StateWaitingApproval,
			wantLabel: "bash",
		},
		{
			name:      "opencode permission.updated with permission field",
			raw:       `{"type":"permission.updated","properties":{"sessionID":"oc-1","permission":"edit"}}`,
			wantSrc:   SourceOpenCode,
			wantState: sprite.StateWaitingApproval,
			wantLabel: "edit",
		},
		{
			name:      "opencode permission.replied",
			raw:       `{"type":"permission.replied","properties":{"sessionID":"oc-1"}}`,
			wantSrc:   SourceOpenCode,
			wantState: sprite.StateWorking,
		},
		{
			name:      "opencode tool.execute.before",
			raw:       `{"type":"tool.execute.before","properties":{"sessionID":"oc-1","tool":"grep"}}`,
			wantSrc:   SourceOpenCode,
			wantState: sprite.StateWorking,
			wantLabel: "grep",
		},
		{
			name:      "generic sanitized ANSI injection in label",
			raw:       `{"state":"working","label":"\u001b[31mrunning tests\u001b[0m","subagent_count":0}`,
			wantSrc:   SourceGeneric,
			wantState: sprite.StateWorking,
			wantLabel: "running tests",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := Normalize(SourceAuto, []byte(tc.raw), now)
			if err != nil {
				t.Fatalf("Normalize failed: %v", err)
			}
			if ev.Source != tc.wantSrc {
				t.Errorf("Source = %q, want %q", ev.Source, tc.wantSrc)
			}
			if ev.State != tc.wantState {
				t.Errorf("State = %q, want %q", ev.State, tc.wantState)
			}
			if ev.SubagentCount != tc.wantSub {
				t.Errorf("SubagentCount = %d, want %d", ev.SubagentCount, tc.wantSub)
			}
			if tc.wantLabel != "" && ev.Label != tc.wantLabel {
				t.Errorf("Label = %q, want %q", ev.Label, tc.wantLabel)
			}
			if err := sprite.ValidateRawLine(ev.Label); err != nil {
				t.Errorf("Label not sanitized: %v", err)
			}
		})
	}
}

func TestNormalizeNestedAgyOfficialSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	raw := []byte(`{
		"conversation_id": "conv-1",
		"agent_state": "working",
		"tool_confirmation_pending": false,
		"subagents": [{"name": "research", "status": "running"}],
		"model": {"id": "gemini-4", "display_name": "Gemini 4"},
		"workspace": {"current_dir": "/workspace/hexmoss", "project_dir": "/workspace/hexmoss"},
		"vcs": {"branch": "main", "dirty": true},
		"context_window": {"used_percentage": 42.6},
		"cwd": "/workspace/hexmoss"
	}`)

	ev, err := Normalize(SourceAuto, raw, now)
	if err != nil {
		t.Fatalf("Normalize nested agy failed: %v", err)
	}
	if ev.Source != SourceAgy || ev.State != sprite.StateSubagentsRunning || ev.SubagentCount != 1 {
		t.Fatalf("unexpected source/state: %+v", ev)
	}
	if ev.Model != "Gemini 4" || ev.Branch != "main" || ev.ContextPct != 43 || ev.SessionID != "conv-1" {
		t.Fatalf("unexpected metadata: model=%q branch=%q ctx=%d sid=%q", ev.Model, ev.Branch, ev.ContextPct, ev.SessionID)
	}
	if title := FormatAgyTitle(raw); title != "⚡ agy · hexmoss" {
		t.Fatalf("FormatAgyTitle nested = %q, want %q", title, "⚡ agy · hexmoss")
	}
}

func TestNormalizeGeminiNotificationPermissionMessage(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	ev, err := Normalize(SourceGemini, []byte(`{"hook_event_name":"Notification","message":"Awaiting user approval for tool call"}`), now)
	if err != nil {
		t.Fatalf("Normalize gemini Notification failed: %v", err)
	}
	if ev.State != sprite.StateWaitingApproval || ev.Label != "approve?" {
		t.Fatalf("got (%q, %q), want (waiting_approval, approve?)", ev.State, ev.Label)
	}
}

func TestFormatAgyTitle(t *testing.T) {
	title := FormatAgyTitle([]byte(`{"agent_state":"working","tool_confirmation_pending":true,"conversation_title":"Refactor auth"}`))
	if title != "◈ agy · Refactor auth" {
		t.Fatalf("FormatAgyTitle = %q, want %q", title, "◈ agy · Refactor auth")
	}
	cwdTitle := FormatAgyTitle([]byte(`{"agent_state":"thinking","cwd":"/workspace/demo-app"}`))
	if cwdTitle != "✦ agy · demo-app" {
		t.Fatalf("FormatAgyTitle cwd = %q, want %q", cwdTitle, "✦ agy · demo-app")
	}
	fallback := FormatAgyTitle([]byte(`not-json`))
	if fallback != "agy" {
		t.Fatalf("FormatAgyTitle invalid = %q, want agy", fallback)
	}
}

func TestEffectiveStateStalenessDecay(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)

	working := Event{State: sprite.StateWorking, UpdatedAt: t0}
	if st, stale := working.EffectiveState(t0.Add(30*time.Second), 45*time.Second); st != sprite.StateWorking || stale {
		t.Fatalf("expected active working at 30s, got (%q, stale=%v)", st, stale)
	}
	if st, stale := working.EffectiveState(t0.Add(50*time.Second), 45*time.Second); st != sprite.StateIdle || !stale {
		t.Fatalf("expected decayed idle at 50s, got (%q, stale=%v)", st, stale)
	}
	// Disabled timeout when idleAfter <= 0
	if st, stale := working.EffectiveState(t0.Add(time.Hour), 0); st != sprite.StateWorking || stale {
		t.Fatalf("idleAfter=0 must disable decay, got (%q, stale=%v)", st, stale)
	}

	// waiting_approval is held for at least MinApprovalHold (5m)
	approval := Event{State: sprite.StateWaitingApproval, UpdatedAt: t0}
	if st, stale := approval.EffectiveState(t0.Add(2*time.Minute), 45*time.Second); st != sprite.StateWaitingApproval || stale {
		t.Fatalf("approval should still be active at 2m, got (%q, stale=%v)", st, stale)
	}
	if st, stale := approval.EffectiveState(t0.Add(6*time.Minute), 45*time.Second); st != sprite.StateIdle || !stale {
		t.Fatalf("approval should decay after MinApprovalHold, got (%q, stale=%v)", st, stale)
	}
}

func TestAtomicStoreAndSubagentDeltaMerging(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "state.json")
	now := time.Now().UTC()

	start1, err := Normalize(SourceClaude, []byte(`{"hook_event_name":"SubagentStart","session_id":"abc","subagent_type":"research"}`), now)
	if err != nil {
		t.Fatalf("start1: %v", err)
	}
	if err := WriteEventAtomic(path, start1); err != nil {
		t.Fatalf("WriteEventAtomic start1: %v", err)
	}

	start2, err := Normalize(SourceClaude, []byte(`{"hook_event_name":"SubagentStart","session_id":"abc","subagent_type":"tests"}`), now)
	if err != nil {
		t.Fatalf("start2: %v", err)
	}
	if err := WriteEventAtomic(path, start2); err != nil {
		t.Fatalf("WriteEventAtomic start2: %v", err)
	}

	got, err := ReadEvent(path)
	if err != nil {
		t.Fatalf("ReadEvent: %v", err)
	}
	if got.State != sprite.StateSubagentsRunning || got.SubagentCount != 2 {
		t.Fatalf("after 2 starts got (%q, count=%d), want (subagents_running, 2)", got.State, got.SubagentCount)
	}

	stop1, _ := Normalize(SourceClaude, []byte(`{"hook_event_name":"SubagentStop","session_id":"abc"}`), now)
	if err := WriteEventAtomic(path, stop1); err != nil {
		t.Fatalf("WriteEventAtomic stop1: %v", err)
	}
	got, _ = ReadEvent(path)
	if got.State != sprite.StateSubagentsRunning || got.SubagentCount != 1 {
		t.Fatalf("after 1 stop got (%q, count=%d), want (subagents_running, 1)", got.State, got.SubagentCount)
	}

	stop2, _ := Normalize(SourceClaude, []byte(`{"hook_event_name":"SubagentStop","session_id":"abc"}`), now)
	_ = WriteEventAtomic(path, stop2)
	got, _ = ReadEvent(path)
	if got.State != sprite.StateWorking || got.SubagentCount != 0 {
		t.Fatalf("after 2nd stop got (%q, count=%d), want (working, 0)", got.State, got.SubagentCount)
	}

	// Verify oversized file is rejected cleanly.
	huge := filepath.Join(dir, "huge.json")
	if err := os.WriteFile(huge, []byte(strings.Repeat(" ", MaxStateFileBytes+16)), 0600); err != nil {
		t.Fatalf("write huge: %v", err)
	}
	if _, err := ReadEvent(huge); err == nil {
		t.Fatalf("expected error reading oversized state file")
	}
}

func TestInitSnippetsAllSources(t *testing.T) {
	for _, src := range AllSources() {
		snippet, err := InitSnippet(src, "/tmp/test-state.json")
		if err != nil {
			t.Fatalf("InitSnippet(%q) failed: %v", src, err)
		}
		if !strings.Contains(snippet, "hexmoss") || !strings.Contains(snippet, "emit") {
			t.Fatalf("InitSnippet(%q) missing hexmoss emit command:\n%s", src, snippet)
		}
	}
	if _, err := InitSnippet(SourceGeneric, ""); err == nil {
		t.Fatalf("expected error for unsupported init snippet source")
	}
}

func TestTerminalContextHelpersAndPerSessionMirroring(t *testing.T) {
	if got := ParseITermSessionUUID("w0t8p0:39488D3A-1E0B-4D12-89B5-F6DAC90F255C"); got != "39488D3A-1E0B-4D12-89B5-F6DAC90F255C" {
		t.Fatalf("ParseITermSessionUUID = %q", got)
	}
	if got := ParseITermSessionUUID("plain-uuid"); got != "plain-uuid" {
		t.Fatalf("ParseITermSessionUUID plain = %q", got)
	}

	info, ok := parsePSLine("  57610 ttys011  agy\n")
	if !ok || info.PPID != 57610 || info.TTY != "/dev/ttys011" || info.Comm != "agy" {
		t.Fatalf("parsePSLine unexpected: %+v ok=%v", info, ok)
	}
	if !isWrapperShell("-zsh") || !isWrapperShell("/bin/sh") || isWrapperShell("agy") {
		t.Fatalf("isWrapperShell classification mismatch")
	}
	if !isBoundaryProcess("/usr/bin/login") || !isBoundaryProcess("iTermServer-3.7.9") || isBoundaryProcess("agy") {
		t.Fatalf("isBoundaryProcess classification mismatch")
	}

	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	ev := Event{
		Version:           SchemaVersion,
		Source:            SourceAgy,
		State:             sprite.StateWorking,
		TerminalProgram:   "iTerm.app",
		TerminalSessionID: "39488D3A-1E0B-4D12-89B5-F6DAC90F255C",
		TerminalTTY:       "/dev/ttys011",
		HostPID:           59700,
		UpdatedAt:         time.Now().UTC(),
	}
	if err := WriteEventAtomic(statePath, ev); err != nil {
		t.Fatalf("WriteEventAtomic: %v", err)
	}
	sessionFile := filepath.Join(SessionsDir(statePath), SessionFileKey(ev)+".json")
	got, err := ReadEvent(sessionFile)
	if err != nil {
		t.Fatalf("ReadEvent session mirror: %v", err)
	}
	if got.TerminalSessionID != ev.TerminalSessionID || got.TerminalTTY != "/dev/ttys011" || got.HostPID != 59700 {
		t.Fatalf("unexpected mirrored session event: %+v", got)
	}
}

func TestEventSanitizeClampsHostPIDBounds(t *testing.T) {
	evNeg := Event{HostPID: -42}
	evNeg.Sanitize()
	if evNeg.HostPID != 0 {
		t.Fatalf("expected negative HostPID zeroed, got %d", evNeg.HostPID)
	}
	evOverflow := Event{HostPID: math.MaxInt32 + 100}
	evOverflow.Sanitize()
	if evOverflow.HostPID != 0 {
		t.Fatalf("expected >MaxInt32 HostPID zeroed, got %d", evOverflow.HostPID)
	}
	evOK := Event{HostPID: 12345}
	evOK.Sanitize()
	if evOK.HostPID != 12345 {
		t.Fatalf("expected valid HostPID preserved, got %d", evOK.HostPID)
	}
}

func TestWorkspaceBaseNamePrivacyAndAdapters(t *testing.T) {
	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		if got := WorkspaceBaseName(home); got != "~" {
			t.Fatalf("WorkspaceBaseName(home) = %q, want \"~\" (must never expose username)", got)
		}
	}
	if got := WorkspaceBaseName("/Users/alice/Code/my-project/"); got != "my-project" {
		t.Fatalf("WorkspaceBaseName project = %q, want my-project", got)
	}
	if got := WorkspaceBaseName("/"); got != "" {
		t.Fatalf("WorkspaceBaseName root = %q, want empty", got)
	}
	if got := WorkspaceBaseName("/tmp/\x1b[31mred-proj\x1b[0m"); got != "red-proj" {
		t.Fatalf("WorkspaceBaseName ANSI strip = %q, want red-proj", got)
	}

	now := time.Now().UTC()
	codexEv, err := Normalize(SourceCodex, []byte(`{"hook_event_name":"PermissionRequest","thread_id":"th-1","tool_name":"Bash","cwd":"/Users/alice/Code/hexmoss"}`), now)
	if err != nil {
		t.Fatalf("codex normalize: %v", err)
	}
	if codexEv.State != sprite.StateWaitingApproval || codexEv.Workspace != "hexmoss" || codexEv.Label != "Bash" {
		t.Fatalf("unexpected codex approval event: %+v", codexEv)
	}
	claudeEv, err := Normalize(SourceClaude, []byte(`{"hook_event_name":"PermissionRequest","session_id":"s-1","tool_name":"Edit","cwd":"/Users/alice/work/api-svc"}`), now)
	if err != nil {
		t.Fatalf("claude normalize: %v", err)
	}
	if claudeEv.State != sprite.StateWaitingApproval || claudeEv.Workspace != "api-svc" || claudeEv.Label != "Edit" {
		t.Fatalf("unexpected claude approval event: %+v", claudeEv)
	}
	agyEv, err := Normalize(SourceAgy, []byte(`{"agent_state":"working","tool_confirmation_pending":true,"workspace":{"current_dir":"/Users/alice/Code/hexmoss"}}`), now)
	if err != nil {
		t.Fatalf("agy normalize: %v", err)
	}
	if agyEv.State != sprite.StateWaitingApproval || agyEv.Workspace != "hexmoss" {
		t.Fatalf("unexpected agy approval event: %+v", agyEv)
	}
}

func TestWorkspaceBaseNameSymlinkCaseWindowsAndAgyTitlePrivacy(t *testing.T) {
	base := t.TempDir()
	realHome := filepath.Join(base, "SyntheticUser")
	if err := os.MkdirAll(filepath.Join(realHome, "research", "field-demo"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	aliasHome := filepath.Join(base, "permitted-home-link")
	if err := os.Symlink(realHome, aliasHome); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	// 1. HOME points to symlink alias, cwd is physical path -> must map to "~"
	t.Setenv("HOME", aliasHome)
	if got := WorkspaceBaseName(realHome); got != "~" {
		t.Fatalf("physical home when HOME=alias: got %q, want ~", got)
	}
	resolvedReal, _ := filepath.EvalSymlinks(realHome)
	if got := WorkspaceBaseName(resolvedReal); got != "~" {
		t.Fatalf("eval physical home when HOME=alias: got %q, want ~", got)
	}

	// 2. HOME points to physical path, cwd is symlink alias -> must map to "~"
	t.Setenv("HOME", realHome)
	if got := WorkspaceBaseName(aliasHome); got != "~" {
		t.Fatalf("alias when HOME=physical: got %q, want ~", got)
	}

	// 3. Case-variant home path -> must map to "~"
	lowerHome := filepath.Join(base, "syntheticuser")
	if got := WorkspaceBaseName(lowerHome); got != "~" {
		t.Fatalf("case-variant home: got %q, want ~", got)
	}

	// 4. Bare home username (e.g. agy workspace.name = SyntheticUser) -> must map to "~"
	if got := WorkspaceBaseName("SyntheticUser"); got != "~" {
		t.Fatalf("bare home username: got %q, want ~", got)
	}
	if got := WorkspaceBaseName("syntheticuser"); got != "~" {
		t.Fatalf("bare lowercase home username: got %q, want ~", got)
	}

	// 5. Windows backslash & UNC paths on any OS -> never expose full path, drive, or separators
	winCases := map[string]string{
		`C:\Users\SyntheticUser\demo`:          "demo",
		`C:\Users\SyntheticUser\q\..\`:         "~",
		`C:\Users\SyntheticUser`:               "~",
		`\\?\C:\Users\SyntheticUser\nested\ok`: "ok",
		`\\fileserver\share\team-repo`:         "team-repo",
		`\\fileserver\share`:                   "",
		`C:\`:                                  "",
		`C:`:                                   "",
		`/Users/SyntheticUser`:                 "~",
		`/home/alice`:                          "~",
		`~/projects/alpha`:                     "alpha",
		`~/foo/..`:                             "~",
	}
	for in, want := range winCases {
		got := WorkspaceBaseName(in)
		if got != want {
			t.Errorf("WorkspaceBaseName(%q) = %q, want %q", in, got, want)
		}
		if strings.ContainsAny(got, `/\:`) {
			t.Errorf("WorkspaceBaseName(%q) leaked path separator/colon: %q", in, got)
		}
		if strings.Contains(strings.ToLower(got), "syntheticuser") {
			t.Errorf("WorkspaceBaseName(%q) leaked username: %q", in, got)
		}
	}

	// 6. FormatAgyTitle must never leak home username or path-like conversation titles
	if got := FormatAgyTitle([]byte(`{"agent_state":"working","tool_confirmation_pending":true,"workspace":{"current_dir":"` + realHome + `"}}`)); got != "◈ agy · ~" {
		t.Fatalf("FormatAgyTitle(home) = %q, want %q", got, "◈ agy · ~")
	}
	if got := FormatAgyTitle([]byte(`{"agent_state":"working","tool_confirmation_pending":true,"workspace":{"name":"SyntheticUser"}}`)); got != "◈ agy · ~" {
		t.Fatalf("FormatAgyTitle(bare home name) = %q, want %q", got, "◈ agy · ~")
	}
	if got := FormatAgyTitle([]byte(`{"agent_state":"working","tool_confirmation_pending":true,"workspace":{"current_dir":"` + filepath.Join(realHome, "research", "field-demo") + `"},"conversation_title":"/Users/SyntheticUser/Private"}`)); got != "◈ agy · field-demo" {
		t.Fatalf("FormatAgyTitle(path conversation title) = %q, want %q", got, "◈ agy · field-demo")
	}
}

func TestLogicalSessionIsolationSharedTerminal(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	now := time.Now().UTC()

	evA := Event{
		Version:           SchemaVersion,
		Source:            SourceCodex,
		State:             sprite.StateWaitingApproval,
		Label:             "Edit",
		Workspace:         "project-a",
		SessionID:         "thread-a",
		TerminalProgram:   "iTerm.app",
		TerminalSessionID: "ABC-001",
		TerminalTTY:       "/dev/ttys001",
		UpdatedAt:         now,
	}
	evB := Event{
		Version:           SchemaVersion,
		Source:            SourceCodex,
		State:             sprite.StateWaitingApproval,
		Label:             "Bash",
		Workspace:         "project-b",
		SessionID:         "thread-b",
		TerminalProgram:   "iTerm.app",
		TerminalSessionID: "ABC-001",
		TerminalTTY:       "/dev/ttys001",
		UpdatedAt:         now.Add(time.Second),
	}
	if err := WriteEventAtomic(statePath, evA); err != nil {
		t.Fatalf("write A: %v", err)
	}
	if err := WriteEventAtomic(statePath, evB); err != nil {
		t.Fatalf("write B: %v", err)
	}

	entries, err := os.ReadDir(SessionsDir(statePath))
	if err != nil {
		t.Fatalf("readdir sessions: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 distinct session mirrors for shared terminal, got %d", len(entries))
	}

	// Stopping thread-a must clear only thread-a, preserving thread-b waiting_approval.
	stopA := evA
	stopA.State = sprite.StateIdle
	stopA.Label = ""
	stopA.UpdatedAt = now.Add(2 * time.Second)
	if err := WriteEventAtomic(statePath, stopA); err != nil {
		t.Fatalf("write stopA: %v", err)
	}

	gotA, err := ReadEvent(filepath.Join(SessionsDir(statePath), SessionFileKey(evA)+".json"))
	if err != nil {
		t.Fatalf("read A: %v", err)
	}
	gotB, err := ReadEvent(filepath.Join(SessionsDir(statePath), SessionFileKey(evB)+".json"))
	if err != nil {
		t.Fatalf("read B: %v", err)
	}
	if gotA.State != sprite.StateIdle {
		t.Fatalf("thread-a should be idle after stop, got %q", gotA.State)
	}
	if gotB.State != sprite.StateWaitingApproval || gotB.Workspace != "project-b" {
		t.Fatalf("thread-b should remain waiting_approval, got %+v", gotB)
	}

	// Different sources with identical session ID must also stay separate.
	claudeSameID := evA
	claudeSameID.Source = SourceClaude
	if SessionFileKey(evA) == SessionFileKey(claudeSameID) {
		t.Fatalf("codex and claude with same SessionID collided: %q", SessionFileKey(evA))
	}
	// Long / punctuation-differing IDs must not collide after truncation/sanitization.
	long1 := Event{Source: SourceCodex, SessionID: strings.Repeat("x", 60) + "-1"}
	long2 := Event{Source: SourceCodex, SessionID: strings.Repeat("x", 60) + "-2"}
	if SessionFileKey(long1) == SessionFileKey(long2) {
		t.Fatalf("long SessionIDs collided: %q", SessionFileKey(long1))
	}
	punct1 := Event{Source: SourceCodex, SessionID: "a/b"}
	punct2 := Event{Source: SourceCodex, SessionID: "a:b"}
	if SessionFileKey(punct1) == SessionFileKey(punct2) {
		t.Fatalf("punctuation-differing SessionIDs collided: %q", SessionFileKey(punct1))
	}
}

func TestGeminiNotificationToolLabelAndOpenCodeInitTemplate(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	// Gemini Notification with tool_name retains concise tool label instead of generic "approve?"
	evTool, err := Normalize(SourceGemini, []byte(`{"hook_event_name":"Notification","notification_type":"permission","tool_name":"Write","cwd":"/workspace/field-demo"}`), now)
	if err != nil {
		t.Fatalf("gemini with tool_name: %v", err)
	}
	if evTool.State != sprite.StateWaitingApproval || evTool.Label != "Write" || evTool.Workspace != "field-demo" {
		t.Fatalf("unexpected gemini approval with tool: %+v", evTool)
	}

	// Claude Notification with tool_name also preserves safe tool label
	clTool, err := Normalize(SourceClaude, []byte(`{"hook_event_name":"Notification","notification_type":"permission_prompt","tool_name":"mcp__fs__edit_file","cwd":"/workspace/field-demo"}`), now)
	if err != nil {
		t.Fatalf("claude notification with tool_name: %v", err)
	}
	if clTool.State != sprite.StateWaitingApproval || clTool.Label != "edit_file" {
		t.Fatalf("unexpected claude notification approval: %+v", clTool)
	}

	// OpenCode init snippet forwards only safe metadata (sessionID, status, tool, permission, directory)
	snippet, err := InitSnippet(SourceOpenCode, "/tmp/state.json")
	if err != nil {
		t.Fatalf("InitSnippet opencode: %v", err)
	}
	for _, want := range []string{"sessionID", "tool", "permission", "directory", "status", "hexmoss emit --from opencode --quiet"} {
		if !strings.Contains(snippet, want) {
			t.Fatalf("OpenCode init snippet missing %q:\n%s", want, snippet)
		}
	}
	if strings.Contains(snippet, "JSON.stringify(event)") {
		t.Fatalf("OpenCode init snippet must not forward full raw event body")
	}

	// End-to-end check on the exact JSON shape emitted by the OpenCode template
	ocMinimal := []byte(`{"type":"permission.asked","properties":{"sessionID":"oc-77","tool":"Edit","permission":{"type":"edit","tool":"Edit"},"directory":"/workspace/field-demo"}}`)
	ocEv, err := Normalize(SourceOpenCode, ocMinimal, now)
	if err != nil {
		t.Fatalf("opencode minimal normalize: %v", err)
	}
	if ocEv.State != sprite.StateWaitingApproval || ocEv.SessionID != "oc-77" || ocEv.Label != "Edit" || ocEv.Workspace != "field-demo" {
		t.Fatalf("unexpected opencode minimal result: %+v", ocEv)
	}
}

func TestLegacyCodexApprovalNeverLeaksCommandContent(t *testing.T) {
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	payloads := []struct {
		name string
		raw  string
	}{
		{"string env assignment", `{"type":"exec-approval-request","thread-id":"t-1","command":"DEMO_KEY=OX17 task","cwd":"/work/demo"}`},
		{"string abs path", `{"type":"exec-approval-request","thread-id":"t-1","command":"/Users/Example/bin/demo --flag","cwd":"/work/demo"}`},
		{"string plain cmd", `{"type":"approval-requested","thread-id":"t-1","command":"make test","cwd":"/work/demo"}`},
		{"array env assignment", `{"type":"exec-approval-request","thread-id":"t-1","command":["DEMO_KEY=OX17","task"],"cwd":"/work/demo"}`},
		{"array abs path", `{"type":"apply-patch-approval-request","thread-id":"t-1","command":["/Users/Example/bin/demo","--flag"],"cwd":"/work/demo"}`},
		{"object command", `{"type":"exec-approval-request","thread-id":"t-1","command":{"command":"DEMO_KEY=OX17 task"},"cwd":"/work/demo"}`},
		{"object cmd abs path", `{"type":"exec-approval-request","thread-id":"t-1","command":{"cmd":"/Users/Example/bin/demo"},"cwd":"/work/demo"}`},
		{"untrusted tool_name env", `{"type":"exec-approval-request","thread-id":"t-1","tool_name":"DEMO_KEY=OX17","cwd":"/work/demo"}`},
		{"untrusted tool_name path", `{"type":"exec-approval-request","thread-id":"t-1","tool_name":"/Users/Example/bin/demo","cwd":"/work/demo"}`},
	}

	for _, tc := range payloads {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := Normalize(SourceCodex, []byte(tc.raw), now)
			if err != nil {
				t.Fatalf("Normalize failed: %v", err)
			}
			if ev.State != sprite.StateWaitingApproval || ev.Label != "approve?" {
				t.Fatalf("got (%q, %q), want (waiting_approval, approve?)", ev.State, ev.Label)
			}
			dir := t.TempDir()
			statePath := filepath.Join(dir, "state.json")
			if err := WriteEventAtomic(statePath, ev); err != nil {
				t.Fatalf("WriteEventAtomic: %v", err)
			}
			stateBytes, _ := os.ReadFile(statePath)
			mirrorBytes, _ := os.ReadFile(filepath.Join(SessionsDir(statePath), SessionFileKey(ev)+".json"))
			for _, body := range []string{string(stateBytes), string(mirrorBytes)} {
				for _, forbidden := range []string{"DEMO_KEY", "OX17", "/Users/Example", "make"} {
					if strings.Contains(body, forbidden) {
						t.Fatalf("persisted JSON leaked %q: %s", forbidden, body)
					}
				}
			}
		})
	}

	// Trusted tool_name metadata is still preserved.
	trusted, err := Normalize(SourceCodex, []byte(`{"type":"exec-approval-request","thread-id":"t-1","tool_name":"Bash","command":"DEMO_KEY=OX17 task","cwd":"/work/demo"}`), now)
	if err != nil || trusted.State != sprite.StateWaitingApproval || trusted.Label != "Bash" {
		t.Fatalf("trusted tool_name should be preserved: ev=%+v err=%v", trusted, err)
	}
}

func TestTerminalLocatorStrictValidationBeforeSanitize(t *testing.T) {
	if got := ParseITermSessionUUID("w1t1p1:AA-\nBB"); got != "AA-\nBB" {
		t.Fatalf("ParseITermSessionUUID mutated newline input: %q", got)
	}
	if got := ParseITermSessionUUID("w1t1p1:AA-\x1b[31mBB\x1b[0m"); got != "AA-\x1b[31mBB\x1b[0m" {
		t.Fatalf("ParseITermSessionUUID mutated ANSI input: %q", got)
	}
	if got := ParseITermSessionUUID("w1t1p1:"); got != InvalidTerminalIdentifier {
		t.Fatalf("ParseITermSessionUUID empty suffix = %q, want %q", got, InvalidTerminalIdentifier)
	}
	if got := ParseITermSessionUUID("bad\n:AA-BB"); got != "bad\n:AA-BB" {
		t.Fatalf("ParseITermSessionUUID stripped non-iTerm prefix: %q", got)
	}

	invalidIDs := []string{
		"AA-\nBB",
		"AA-\x1b[31mBB\x1b[0m",
		"AA- BB",
		strings.Repeat("A", 97),
		"   ",
		"你好-١",
		"-leading-dash",
	}
	for _, bad := range invalidIDs {
		ev := Event{
			Source:            SourceCodex,
			State:             sprite.StateWaitingApproval,
			TerminalSessionID: bad,
			TerminalTTY:       "/dev/ttys001",
			UpdatedAt:         time.Now().UTC(),
		}
		ev.Sanitize()
		if !ev.TerminalSessionIDInvalid || ev.TerminalSessionID != InvalidTerminalIdentifier {
			t.Fatalf("bad terminal ID %q was not quarantined: id=%q invalid=%v", bad, ev.TerminalSessionID, ev.TerminalSessionIDInvalid)
		}
		if ev.TerminalTTYInvalid || ev.TerminalTTY != "/dev/ttys001" {
			t.Fatalf("valid TTY affected by bad UUID: tty=%q invalid=%v", ev.TerminalTTY, ev.TerminalTTYInvalid)
		}
	}

	invalidTTYs := []string{"/dev/tty s001", "/dev/tty\n0", "/dev/tty../z", "tty_1", "/dev/tty", "/dev/tty" + strings.Repeat("0", 33)}
	for _, badTTY := range invalidTTYs {
		ev := Event{
			Source:      SourceCodex,
			State:       sprite.StateWaitingApproval,
			TerminalTTY: badTTY,
			UpdatedAt:   time.Now().UTC(),
		}
		ev.Sanitize()
		if !ev.TerminalTTYInvalid || ev.TerminalTTY != InvalidTerminalIdentifier {
			t.Fatalf("bad TTY %q was not quarantined: tty=%q invalid=%v", badTTY, ev.TerminalTTY, ev.TerminalTTYInvalid)
		}
	}

	// Absent values stay genuinely absent (not marked invalid).
	absent := Event{Source: SourceCodex, State: sprite.StateWaitingApproval, TerminalTTY: "/dev/ttys001", UpdatedAt: time.Now().UTC()}
	absent.Sanitize()
	if absent.TerminalSessionID != "" || absent.TerminalSessionIDInvalid || absent.TerminalTTY != "/dev/ttys001" || absent.TerminalTTYInvalid {
		t.Fatalf("absent UUID should remain empty & non-invalid: %+v", absent)
	}

	// Valid 96-char boundary UUID stays valid.
	maxValid := strings.Repeat("A", 96)
	okEv := Event{Source: SourceCodex, State: sprite.StateWaitingApproval, TerminalSessionID: maxValid, UpdatedAt: time.Now().UTC()}
	okEv.Sanitize()
	if okEv.TerminalSessionIDInvalid || okEv.TerminalSessionID != maxValid {
		t.Fatalf("96-char valid UUID rejected: id=%q invalid=%v", okEv.TerminalSessionID, okEv.TerminalSessionIDInvalid)
	}
}

func TestLogicalSessionKeyCollisionFreeOnAPFS(t *testing.T) {
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	pairs := []struct {
		name string
		idA  string
		idB  string
	}{
		{"64-char prefix + 65th diff", strings.Repeat("a", 64) + "1", strings.Repeat("a", 64) + "2"},
		{"trailing dash", "thread-x", "thread-x-"},
		{"trailing underscore", "thread-z", "thread-z_"},
		{"case sensitivity on APFS", "aZ123", "az123"},
		{"leading punctuation", "-thread", "thread"},
	}

	for _, tc := range pairs {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			statePath := filepath.Join(dir, "state.json")

			mk := func(hook, tid, ws string, ts time.Time) Event {
				raw := `{"hook_event_name":"` + hook + `","thread_id":"` + tid + `","tool_name":"Edit","cwd":"/example/` + ws + `"}`
				ev, err := Normalize(SourceCodex, []byte(raw), ts)
				if err != nil {
					t.Fatalf("Normalize(%s): %v", tid, err)
				}
				ev.TerminalProgram = "iTerm.app"
				ev.TerminalSessionID = "ABC-001"
				ev.TerminalTTY = "/dev/ttys001"
				return ev
			}

			evA := mk("PermissionRequest", tc.idA, "proj-a", now)
			evB := mk("PermissionRequest", tc.idB, "proj-b", now.Add(time.Second))
			if evA.SessionKey == "" || evB.SessionKey == "" || evA.SessionKey == evB.SessionKey {
				t.Fatalf("SessionKey collision: A=%q B=%q", evA.SessionKey, evB.SessionKey)
			}
			keyA := SessionFileKey(evA)
			keyB := SessionFileKey(evB)
			if keyA == keyB || strings.ToLower(keyA) == strings.ToLower(keyB) {
				t.Fatalf("SessionFileKey collision (incl case-insensitive FS): A=%q B=%q", keyA, keyB)
			}

			if err := WriteEventAtomic(statePath, evA); err != nil {
				t.Fatalf("write A: %v", err)
			}
			if err := WriteEventAtomic(statePath, evB); err != nil {
				t.Fatalf("write B: %v", err)
			}
			entries, err := os.ReadDir(SessionsDir(statePath))
			if err != nil {
				t.Fatalf("readdir: %v", err)
			}
			if len(entries) != 2 {
				t.Fatalf("expected 2 distinct mirror files on disk, got %d", len(entries))
			}

			// Stop(A) must clear ONLY A, leaving B in waiting_approval.
			stopA := mk("Stop", tc.idA, "proj-a", now.Add(2*time.Second))
			if err := WriteEventAtomic(statePath, stopA); err != nil {
				t.Fatalf("write Stop(A): %v", err)
			}
			gotA, err := ReadEvent(filepath.Join(SessionsDir(statePath), keyA+".json"))
			if err != nil {
				t.Fatalf("read A: %v", err)
			}
			gotB, err := ReadEvent(filepath.Join(SessionsDir(statePath), keyB+".json"))
			if err != nil {
				t.Fatalf("read B: %v", err)
			}
			if gotA.State != sprite.StateIdle {
				t.Fatalf("A should be idle after Stop(A), got %q", gotA.State)
			}
			if gotB.State != sprite.StateWaitingApproval || gotB.Workspace != "proj-b" {
				t.Fatalf("B should remain waiting_approval after Stop(A), got %+v", gotB)
			}
		})
	}
}

func TestToolNameFullStringFilteringBeforeNamespaceTrim(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	rejected := []string{
		"./bin/demo",
		"tools/build",
		"dev~old",
		"/Users/Demo/bin/test",
		"TEST=DEMO__example",
		"dir/sub__example",
		"a~b__example",
		"../escape",
		"C:demo",
		"bash -c secret",
	}
	for _, tool := range rejected {
		ev, err := Normalize(SourceCodex, []byte(`{"hook_event_name":"PermissionRequest","thread_id":"t-1","tool_name":"`+tool+`","cwd":"/work/demo"}`), now)
		if err != nil {
			t.Fatalf("Normalize(%q): %v", tool, err)
		}
		if ev.State != sprite.StateWaitingApproval || ev.Label != "approve?" {
			t.Fatalf("unsafe tool_name %q was not rejected: label=%q", tool, ev.Label)
		}
	}
	for _, tc := range []struct {
		raw  string
		want string
	}{
		{"Bash", "Bash"},
		{"Write", "Write"},
		{"mcp__github__create_issue", "create_issue"},
		{"run_shell_command", "run_shell_command"},
	} {
		ev, err := Normalize(SourceCodex, []byte(`{"hook_event_name":"PermissionRequest","thread_id":"t-1","tool_name":"`+tc.raw+`","cwd":"/work/demo"}`), now)
		if err != nil || ev.Label != tc.want {
			t.Fatalf("safe tool_name %q = (%q, %v), want %q", tc.raw, ev.Label, err, tc.want)
		}
	}
}

func TestInvalidUUIDDoesNotCollideWithAbsentUUIDViaSharedTTY(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	evA := Event{
		Version:           SchemaVersion,
		Source:            SourceCodex,
		State:             sprite.StateWaitingApproval,
		Workspace:         "proj-a",
		TerminalProgram:   "iTerm.app",
		TerminalSessionID: "AA-\nBB", // malformed non-empty UUID
		TerminalTTY:       "/dev/ttys001",
		HostPID:           10001,
		UpdatedAt:         now,
	}
	evB := Event{
		Version:           SchemaVersion,
		Source:            SourceClaude,
		State:             sprite.StateWaitingApproval,
		Workspace:         "proj-b",
		TerminalProgram:   "iTerm.app",
		TerminalSessionID: "", // genuinely absent UUID
		TerminalTTY:       "/dev/ttys001",
		HostPID:           10002,
		UpdatedAt:         now.Add(time.Second),
	}
	if err := WriteEventAtomic(statePath, evA); err != nil {
		t.Fatalf("write A: %v", err)
	}
	if err := WriteEventAtomic(statePath, evB); err != nil {
		t.Fatalf("write B: %v", err)
	}
	entries, err := os.ReadDir(SessionsDir(statePath))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("invalid-UUID A and absent-UUID B collided on shared TTY: got %d files", len(entries))
	}

	// Stop(A) must clear ONLY A, leaving B waiting_approval.
	stopA := evA
	stopA.State = sprite.StateIdle
	stopA.UpdatedAt = now.Add(2 * time.Second)
	if err := WriteEventAtomic(statePath, stopA); err != nil {
		t.Fatalf("write Stop(A): %v", err)
	}
	evA.Sanitize()
	evB.Sanitize()
	gotA, err := ReadEvent(filepath.Join(SessionsDir(statePath), SessionFileKey(evA)+".json"))
	if err != nil {
		t.Fatalf("read A: %v", err)
	}
	gotB, err := ReadEvent(filepath.Join(SessionsDir(statePath), SessionFileKey(evB)+".json"))
	if err != nil {
		t.Fatalf("read B: %v", err)
	}
	if gotA.State != sprite.StateIdle {
		t.Fatalf("A should be idle after Stop(A), got %q", gotA.State)
	}
	if gotB.State != sprite.StateWaitingApproval || gotB.Workspace != "proj-b" {
		t.Fatalf("B should remain waiting_approval after Stop(A), got %+v", gotB)
	}
}

func TestUpgradePrunesSupersededLegacyMirrorButPreservesTruncated(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "state.json")
	sdir := SessionsDir(statePath)
	if err := os.MkdirAll(sdir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

	// Simulate pre-v0.8.2 (v0.8.1 & 15d4c02) mirror files without session_key for "case-123".
	legacyV081 := filepath.Join(sdir, "ABC-001.json")
	legacy15d4 := filepath.Join(sdir, "codex__case-123.json")
	legacyPayload := `{"version":1,"source":"codex","state":"waiting_approval","session_id":"case-123","terminal_session_id":"ABC-001","workspace":"demo","updated_at":"` + now.Format(time.RFC3339Nano) + `"}`
	if err := os.WriteFile(legacyV081, []byte(legacyPayload), 0o600); err != nil {
		t.Fatalf("write legacy v081: %v", err)
	}
	if err := os.WriteFile(legacy15d4, []byte(legacyPayload), 0o600); err != nil {
		t.Fatalf("write legacy 15d4: %v", err)
	}

	// New Stop event for "case-123" supersedes both untruncated legacy mirrors.
	stopEv, err := Normalize(SourceCodex, []byte(`{"hook_event_name":"Stop","thread_id":"case-123","cwd":"/work/demo"}`), now.Add(2*time.Second))
	if err != nil {
		t.Fatalf("normalize stop: %v", err)
	}
	if err := WriteEventAtomic(statePath, stopEv); err != nil {
		t.Fatalf("write stop: %v", err)
	}
	if _, err := os.Stat(legacyV081); !os.IsNotExist(err) {
		t.Fatalf("expected superseded v0.8.1 legacy mirror to be removed")
	}
	if _, err := os.Stat(legacy15d4); !os.IsNotExist(err) {
		t.Fatalf("expected superseded 15d4c02 legacy mirror to be removed")
	}

	// Truncated 64-char legacy mirror must NOT be pruned by a 65-char new event.
	trunc64 := strings.Repeat("a", 64)
	legacyTrunc := filepath.Join(sdir, "legacy-trunc.json")
	truncPayload := `{"version":1,"source":"codex","state":"waiting_approval","session_id":"` + trunc64 + `","workspace":"demo","updated_at":"` + now.Format(time.RFC3339Nano) + `"}`
	if err := os.WriteFile(legacyTrunc, []byte(truncPayload), 0o600); err != nil {
		t.Fatalf("write legacy trunc: %v", err)
	}
	longEv, err := Normalize(SourceCodex, []byte(`{"hook_event_name":"Stop","thread_id":"`+trunc64+`1","cwd":"/work/demo"}`), now.Add(3*time.Second))
	if err != nil {
		t.Fatalf("normalize long: %v", err)
	}
	if err := WriteEventAtomic(statePath, longEv); err != nil {
		t.Fatalf("write long: %v", err)
	}
	if _, err := os.Stat(legacyTrunc); err != nil {
		t.Fatalf("truncated legacy mirror should be preserved to avoid false merge: %v", err)
	}
}

func TestUpgradeLegacyPruneRequiresExactDigestAndSuccessfulMirrorWrite(t *testing.T) {
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)

	// L-01: Distinct full IDs whose sanitized display SessionID collides must NOT prune legacy A.
	l01Cases := []struct {
		name    string
		legacyA string
		newB    string
	}{
		{"62a vs 62a + two spaces + B", strings.Repeat("a", 62), strings.Repeat("a", 62) + "  B"},
		{"case-123 vs case-123 + trailing space", "case-123", "case-123 "},
		{"62a vs 62a + BBB", strings.Repeat("a", 62), strings.Repeat("a", 62) + "BBB"},
	}
	for _, tc := range l01Cases {
		t.Run("L01/"+tc.name, func(t *testing.T) {
			dir := t.TempDir()
			statePath := filepath.Join(dir, "state.json")
			sdir := SessionsDir(statePath)
			if err := os.MkdirAll(sdir, 0o700); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			legacyPath := filepath.Join(sdir, "ABC-001.json")
			legacyJSON := `{"version":1,"source":"codex","state":"waiting_approval","session_id":"` + tc.legacyA + `","terminal_session_id":"ABC-001","workspace":"proj-a","updated_at":"` + now.Format(time.RFC3339Nano) + `"}`
			if err := os.WriteFile(legacyPath, []byte(legacyJSON), 0o600); err != nil {
				t.Fatalf("write legacy: %v", err)
			}

			stopB, err := Normalize(SourceCodex, []byte(`{"hook_event_name":"Stop","thread_id":"`+tc.newB+`","cwd":"/work/proj-b"}`), now.Add(time.Second))
			if err != nil {
				t.Fatalf("normalize B: %v", err)
			}
			if err := WriteEventAtomic(statePath, stopB); err != nil {
				t.Fatalf("write B: %v", err)
			}
			if _, err := os.Stat(legacyPath); err != nil {
				t.Fatalf("L-01 VIOLATION: legacy A (%q) was mistakenly pruned by distinct B (%q): %v", tc.legacyA, tc.newB, err)
			}
		})
	}

	// L-02: If canonical mirror write fails, existing legacy mirror MUST be preserved.
	t.Run("L02/preserve_legacy_on_mirror_write_failure", func(t *testing.T) {
		dir := t.TempDir()
		statePath := filepath.Join(dir, "state.json")
		sdir := SessionsDir(statePath)
		if err := os.MkdirAll(sdir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		legacyPath := filepath.Join(sdir, "ABC-001.json")
		legacyJSON := `{"version":1,"source":"codex","state":"waiting_approval","session_id":"case-123","terminal_session_id":"ABC-001","workspace":"demo","updated_at":"` + now.Format(time.RFC3339Nano) + `"}`
		if err := os.WriteFile(legacyPath, []byte(legacyJSON), 0o600); err != nil {
			t.Fatalf("write legacy: %v", err)
		}

		evNew, err := Normalize(SourceCodex, []byte(`{"hook_event_name":"PermissionRequest","thread_id":"case-123","tool_name":"Bash","cwd":"/work/demo"}`), now.Add(time.Second))
		if err != nil {
			t.Fatalf("normalize: %v", err)
		}
		// Place a non-empty directory at the canonical mirror path so os.Rename fails.
		canonicalPath := filepath.Join(sdir, SessionFileKey(evNew)+".json")
		if err := os.MkdirAll(filepath.Join(canonicalPath, "blocker"), 0o700); err != nil {
			t.Fatalf("mkdir blocker: %v", err)
		}
		if err := WriteEventAtomic(statePath, evNew); err != nil {
			t.Fatalf("WriteEventAtomic should still persist primary state: %v", err)
		}
		if _, err := os.Stat(legacyPath); err != nil {
			t.Fatalf("L-02 VIOLATION: legacy mirror was pruned even though canonical mirror write failed: %v", err)
		}
	})
}

func TestToolNameRejectsControlCharsAndWhitespaceBeforeSanitize(t *testing.T) {
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	badTools := []string{
		"make test",
		"make\ttest",
		"make\ntest",
		"make\r\ntest",
		"bash\t-c\tDEMO",
		"Bash\n",
		"\tBash",
		" Bash",
		"Bash ",
		"mcp__ns__make\ttest",
		"\x1b[31mBash\x1b[0m",
		"Bash\u202e",
	}
	for _, rawTool := range badTools {
		// Modern PermissionRequest
		b1, _ := json.Marshal(map[string]any{
			"hook_event_name": "PermissionRequest",
			"thread_id":       "t-1",
			"tool_name":       rawTool,
			"cwd":             "/work/demo",
		})
		ev1, err := Normalize(SourceCodex, b1, now)
		if err != nil {
			t.Fatalf("modern normalize %q: %v", rawTool, err)
		}
		if ev1.State != sprite.StateWaitingApproval || ev1.Label != "approve?" {
			t.Fatalf("L-04 modern %q leaked label=%q, want approve?", rawTool, ev1.Label)
		}

		// Legacy exec-approval-request
		b2, _ := json.Marshal(map[string]any{
			"type":      "exec-approval-request",
			"thread-id": "t-1",
			"tool_name": rawTool,
			"cwd":       "/work/demo",
		})
		ev2, err := Normalize(SourceCodex, b2, now)
		if err != nil {
			t.Fatalf("legacy normalize %q: %v", rawTool, err)
		}
		if ev2.State != sprite.StateWaitingApproval || ev2.Label != "approve?" {
			t.Fatalf("L-04 legacy %q leaked label=%q, want approve?", rawTool, ev2.Label)
		}

		// OpenCode permission.asked (raw permission field without pre-trim)
		b3, _ := json.Marshal(map[string]any{
			"type": "permission.asked",
			"properties": map[string]any{
				"sessionID":  "o-1",
				"permission": rawTool,
				"directory":  "/work/demo",
			},
		})
		ev3, err := Normalize(SourceOpenCode, b3, now)
		if err != nil {
			t.Fatalf("opencode normalize %q: %v", rawTool, err)
		}
		if ev3.State != sprite.StateWaitingApproval || ev3.Label != "approve?" {
			t.Fatalf("L-04 opencode %q leaked label=%q, want approve?", rawTool, ev3.Label)
		}
	}
}

func TestLegacySessionIDWidthUpperBoundCoversAllUnicodeRunes(t *testing.T) {
	// Exhaustively prove across ALL 1,114,112 Unicode scalars that:
	// 1) Any non-forbidden rune is untouched by sprite.SanitizeLine.
	// 2) legacySessionIDRuneWidth(r) >= sprite.DisplayWidth(string(r)), so no
	//    historically truncated 63-64 cell legacy session_id can ever pass
	//    IsRecoverableLegacySessionID (<= 62).
	for r := rune(0); r <= 0x10FFFF; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		if isLegacyForbiddenRune(r) {
			continue
		}
		s := string(r)
		if got := sprite.SanitizeLine(s); got != s {
			t.Fatalf("non-forbidden rune U+%04X mutated by SanitizeLine: %q -> %q", r, s, got)
		}
		actual := sprite.DisplayWidth(s)
		bound := legacySessionIDRuneWidth(r)
		if bound < actual {
			t.Fatalf("width upper bound violated at U+%04X (%q): bound=%d < actual DisplayWidth=%d", r, s, bound, actual)
		}
	}

	// Shared cross-language test vectors (mirrored verbatim in scripts/test_macos_regressions.py).
	cases := []struct {
		name string
		sid  string
		want bool
	}{
		{"ascii-32", strings.Repeat("a", 32), true},
		{"ascii-62", strings.Repeat("a", 62), true},
		{"ascii-63", strings.Repeat("a", 63), false},
		{"accent-31", strings.Repeat("é", 31), true},
		{"accent-32", strings.Repeat("é", 32), true},
		{"accent-prefix-30", "abc-" + strings.Repeat("é", 30), true},
		{"accent-62", strings.Repeat("é", 62), true},
		{"accent-63", strings.Repeat("é", 63), false},
		{"combining-32", strings.Repeat("e\u0301", 32), true},
		{"combining-62", strings.Repeat("e\u0301", 62), true},
		{"combining-63", strings.Repeat("e\u0301", 63), false},
		{"cjk-31", strings.Repeat("汉", 31), true},
		{"cjk-32", strings.Repeat("汉", 32), false},
		{"emoji-31", strings.Repeat("😀", 31), true},
		{"emoji-32", strings.Repeat("😀", 32), false},
		{"emoji-vs16-15", strings.Repeat("☀\uFE0F", 15), true},
		{"emoji-vs16-16", strings.Repeat("☀\uFE0F", 16), false},
		{"zwj-single", "👨‍👩‍👧‍👦", true},
		{"zwj-8", strings.Repeat("👨‍👩‍👧‍👦", 8), false},
		{"leading-space", " case-123", false},
		{"trailing-space", "case-123 ", false},
		{"control-tab", "case\t123", false},
		{"bidi-rlo", "case\u202e123", false},
	}
	for _, tc := range cases {
		if got := IsRecoverableLegacySessionID(tc.sid); got != tc.want {
			t.Fatalf("M-03 vector %s: IsRecoverableLegacySessionID=%v, want %v (cellWidth=%d, displayWidth=%d)",
				tc.name, got, tc.want, LegacySessionIDCellWidth(tc.sid), sprite.DisplayWidth(tc.sid))
		}
		if tc.want && sprite.DisplayWidth(tc.sid) > LegacySessionIDMaxWidth {
			t.Fatalf("M-03 vector %s: accepted as recoverable but DisplayWidth=%d > %d",
				tc.name, sprite.DisplayWidth(tc.sid), LegacySessionIDMaxWidth)
		}
	}
}
