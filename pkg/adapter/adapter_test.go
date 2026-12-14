package adapter

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
