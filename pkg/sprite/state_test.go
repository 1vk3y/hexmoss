package sprite

import "testing"

func TestResolveStatePriority(t *testing.T) {
	tests := []struct {
		name string
		snap SessionSnapshot
		want BuddyState
	}{
		{
			name: "approval overrides error and running subagents",
			snap: SessionSnapshot{
				AgentState:              "error",
				ToolConfirmationPending: true,
				Subagents:               []SubagentInfo{{Name: "a", Status: "running"}},
			},
			want: StateWaitingApproval,
		},
		{
			name: "error overrides running subagents and working",
			snap: SessionSnapshot{
				AgentState:              "error",
				ToolConfirmationPending: false,
				Subagents:               []SubagentInfo{{Name: "a", Status: "running"}},
			},
			want: StateError,
		},
		{
			name: "running subagents override working and idle",
			snap: SessionSnapshot{
				AgentState: "idle",
				Subagents: []SubagentInfo{
					{Name: "done", Status: "completed"},
					{Name: "worker", Status: "running"},
				},
			},
			want: StateSubagentsRunning,
		},
		{
			name: "completed subagents do not trigger subagents_running",
			snap: SessionSnapshot{
				AgentState: "thinking",
				Subagents: []SubagentInfo{
					{Name: "done", Status: "completed"},
					{Name: "stopped", Status: "idle"},
				},
			},
			want: StateThinking,
		},
		{
			name: "agent_state working",
			snap: SessionSnapshot{AgentState: "working"},
			want: StateWorking,
		},
		{
			name: "agent_state thinking",
			snap: SessionSnapshot{AgentState: "thinking"},
			want: StateThinking,
		},
		{
			name: "agent_state tool_use",
			snap: SessionSnapshot{AgentState: "tool_use"},
			want: StateWorking,
		},
		{
			name: "agent_state reviewing with mixed case and whitespace",
			snap: SessionSnapshot{AgentState: "  Reviewing "},
			want: StateWorking,
		},
		{
			name: "agent_state idle",
			snap: SessionSnapshot{AgentState: "idle"},
			want: StateIdle,
		},
		{
			name: "empty or unknown agent_state defaults to idle",
			snap: SessionSnapshot{AgentState: "unknown_future_state"},
			want: StateIdle,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveState(tc.snap)
			if got != tc.want {
				t.Fatalf("ResolveState(%+v) = %q, want %q", tc.snap, got, tc.want)
			}
		})
	}
}

func TestParseSessionSnapshot(t *testing.T) {
	payload := []byte(`{
		"agent_state": "tool_use",
		"tool_confirmation_pending": false,
		"subagents": [
			{"id": "s1", "name": "tests", "status": "running"},
			{"id": "s2", "name": "docs", "status": "completed"}
		],
		"task_count": 3,
		"terminal_width": 140,
		"model": "gemini",
		"context_percent": 42,
		"branch": "feat/terminal-buddy",
		"future_unrecognized_field": {"nested": true}
	}`)

	snap, err := ParseSessionSnapshot(payload)
	if err != nil {
		t.Fatalf("ParseSessionSnapshot valid payload failed: %v", err)
	}
	if snap.AgentState != "tool_use" {
		t.Fatalf("AgentState = %q, want tool_use", snap.AgentState)
	}
	if got := RunningSubagentCount(snap); got != 1 {
		t.Fatalf("RunningSubagentCount = %d, want 1", got)
	}
	if got := ResolveState(snap); got != StateSubagentsRunning {
		t.Fatalf("ResolveState = %q, want %q", got, StateSubagentsRunning)
	}
	if snap.TaskCount != 3 || snap.TerminalWidth != 140 || snap.ContextPercent != 42 {
		t.Fatalf("unexpected parsed fields: %+v", snap)
	}

	// Official nested agy snapshot (model/vcs/context_window objects + conversation_id).
	nestedPayload := []byte(`{
		"conversation_id": "conv-42",
		"agent_state": "thinking",
		"model": {"id": "gemini-4", "display_name": "Gemini 4"},
		"vcs": {"branch": "main", "dirty": true},
		"context_window": {"used_percentage": 42.6},
		"workspace": {"current_dir": "/workspace/hexmoss"}
	}`)
	nested, err := ParseSessionSnapshot(nestedPayload)
	if err != nil {
		t.Fatalf("ParseSessionSnapshot nested payload failed: %v", err)
	}
	if nested.Model != "Gemini 4" || nested.Branch != "main" || nested.ContextPercent != 43 || nested.SessionID != "conv-42" {
		t.Fatalf("unexpected nested parsed fields: %+v", nested)
	}
	if got := ResolveState(nested); got != StateThinking {
		t.Fatalf("ResolveState(nested) = %q, want %q", got, StateThinking)
	}

	// Minimal JSON with missing optional fields defaults cleanly.
	minimal, err := ParseSessionSnapshot([]byte(`{}`))
	if err != nil {
		t.Fatalf("ParseSessionSnapshot minimal failed: %v", err)
	}
	if ResolveState(minimal) != StateIdle {
		t.Fatalf("empty snapshot should resolve to idle")
	}

	// Invalid & empty JSON must return errors.
	if _, err := ParseSessionSnapshot([]byte("   ")); err == nil {
		t.Fatalf("expected error on empty input")
	}
	if _, err := ParseSessionSnapshot([]byte(`{"agent_state":`)); err == nil {
		t.Fatalf("expected error on malformed JSON")
	}
}

func TestSpeedModeAndBuddyStateParsing(t *testing.T) {
	speedCases := map[string]SpeedMode{
		"fast":    SpeedFast,
		"medium":  SpeedMedium,
		"":        SpeedMedium,
		"slow":    SpeedSlow,
		"off":     SpeedOff,
		"REDUCED": SpeedOff,
	}
	for in, want := range speedCases {
		got, err := ParseSpeedMode(in)
		if err != nil {
			t.Fatalf("ParseSpeedMode(%q) error: %v", in, err)
		}
		if got != want {
			t.Fatalf("ParseSpeedMode(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := ParseSpeedMode("warp9"); err == nil {
		t.Fatalf("expected error for invalid speed mode")
	}
	if SpeedOff.Multiplier() != 0 {
		t.Fatalf("SpeedOff.Multiplier() = %v, want 0", SpeedOff.Multiplier())
	}
	if !(SpeedFast.Multiplier() > SpeedMedium.Multiplier() && SpeedMedium.Multiplier() > SpeedSlow.Multiplier()) {
		t.Fatalf("expected fast > medium > slow multipliers")
	}

	stateCases := map[string]BuddyState{
		"idle":      StateIdle,
		"working":   StateWorking,
		"thinking":  StateThinking,
		"sleeping":  StateSleeping,
		"hatching":  StateHatching,
		"subagents": StateSubagentsRunning,
		"approval":  StateWaitingApproval,
		"error":     StateError,
	}
	for in, want := range stateCases {
		got, err := ParseBuddyState(in)
		if err != nil || got != want {
			t.Fatalf("ParseBuddyState(%q) = (%q, %v), want (%q, nil)", in, got, err, want)
		}
		if !got.IsValid() || got.Label() == "" {
			t.Fatalf("state %q should be valid with non-empty label", got)
		}
	}
	if _, err := ParseBuddyState("bogus"); err == nil {
		t.Fatalf("expected error for bogus state")
	}
}
