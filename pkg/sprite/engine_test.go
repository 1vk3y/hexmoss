package sprite

import (
	"testing"
	"time"
)

func TestEngineDefaultsAndFrameProgression(t *testing.T) {
	eng := NewEngine(NewRegistry())

	// Opt-in by default: disabled out of the box.
	if eng.Enabled() {
		t.Fatalf("Engine must be disabled by default")
	}
	// Ticking while disabled does not advance frames.
	eng.Tick(5 * time.Second)
	if fr := eng.CurrentFrame(); fr.FrameIndex != 0 {
		t.Fatalf("disabled engine advanced frame to %d", fr.FrameIndex)
	}

	// Enable and verify frame progression wraps cleanly.
	eng.SetEnabled(true)
	interval := eng.FrameInterval()
	if interval <= 0 {
		t.Fatalf("expected positive FrameInterval, got %v", interval)
	}

	eng.Tick(interval)
	if fr := eng.CurrentFrame(); fr.FrameIndex != 1 {
		t.Fatalf("after 1 interval FrameIndex = %d, want 1", fr.FrameIndex)
	}

	// Advance past frame count and ensure wraparound.
	count := eng.CurrentFrame().FrameCount
	eng.Tick(time.Duration(count) * interval)
	if fr := eng.CurrentFrame(); fr.FrameIndex != 1 {
		t.Fatalf("after full cycle FrameIndex = %d, want 1", fr.FrameIndex)
	}
}

func TestEngineReducedMotionFreeze(t *testing.T) {
	eng := NewEngine(NewRegistry())
	eng.SetEnabled(true)
	eng.Tick(eng.FrameInterval())
	if eng.CurrentFrame().FrameIndex == 0 {
		t.Fatalf("precondition failed: expected frame to advance before SpeedOff")
	}

	if err := eng.SetSpeed(SpeedOff); err != nil {
		t.Fatalf("SetSpeed(SpeedOff) failed: %v", err)
	}
	if eng.FrameInterval() != 0 {
		t.Fatalf("SpeedOff FrameInterval = %v, want 0", eng.FrameInterval())
	}

	for i := 0; i < 10; i++ {
		eng.Tick(500 * time.Millisecond)
		fr := eng.CurrentFrame()
		if fr.FrameIndex != 0 {
			t.Fatalf("SpeedOff must freeze on frame 0, got %d", fr.FrameIndex)
		}
		if !fr.ReducedMotion {
			t.Fatalf("SpeedOff must set ReducedMotion=true")
		}
	}
}

func TestEngineSpeedOrdering(t *testing.T) {
	eng := NewEngine(NewRegistry())
	eng.SetEnabled(true)

	_ = eng.SetSpeed(SpeedFast)
	fastInterval := eng.FrameInterval()

	_ = eng.SetSpeed(SpeedMedium)
	medInterval := eng.FrameInterval()

	_ = eng.SetSpeed(SpeedSlow)
	slowInterval := eng.FrameInterval()

	if !(fastInterval < medInterval && medInterval < slowInterval) {
		t.Fatalf("expected fast (%v) < medium (%v) < slow (%v)", fastInterval, medInterval, slowInterval)
	}
}

func TestEngineCustomThemeFallbackChain(t *testing.T) {
	reg := NewEmptyRegistry()
	err := reg.Register(&Theme{
		ThemeMetadata: ThemeMetadata{
			Name:        "minimal",
			DisplayName: "Minimal Custom",
			Width:       8,
			Height:      2,
			Source:      SourceCustom,
		},
		States: map[BuddyState]StateAnimation{
			StateIdle: {
				FPS:    2,
				Frames: []Frame{{Color: ColorMuted, Lines: []string{"[idle]", "......"}}},
			},
			StateWorking: {
				FPS:    4,
				Frames: []Frame{{Color: ColorAccent, Lines: []string{"[work]", ">>>>>>"}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("register minimal theme: %v", err)
	}

	eng := NewEngine(reg)
	eng.SetEnabled(true)

	// subagents_running falls back to working.
	eng.SetState(StateSubagentsRunning)
	if fr := eng.CurrentFrame(); fr.EffectiveState != StateWorking {
		t.Fatalf("subagents_running fallback = %q, want %q", fr.EffectiveState, StateWorking)
	}

	// waiting_approval falls back to idle.
	eng.SetState(StateWaitingApproval)
	if fr := eng.CurrentFrame(); fr.EffectiveState != StateIdle {
		t.Fatalf("waiting_approval fallback = %q, want %q", fr.EffectiveState, StateIdle)
	}

	// error falls back to idle.
	eng.SetState(StateError)
	if fr := eng.CurrentFrame(); fr.EffectiveState != StateIdle {
		t.Fatalf("error fallback = %q, want %q", fr.EffectiveState, StateIdle)
	}
}

func TestEngineDemoCarouselCycling(t *testing.T) {
	eng := NewEngine(NewRegistry())
	_, _ = eng.SelectTheme("pyro")
	eng.SetState(StateWorking)
	eng.SetDemoStateDuration(100 * time.Millisecond)

	eng.SetDemoMode(true)
	if !eng.DemoMode() || !eng.Enabled() {
		t.Fatalf("SetDemoMode(true) should enable demo mode and engine")
	}
	if eng.ActiveThemeName() != "pyro" || eng.State() != StateIdle {
		t.Fatalf("demo should start on current theme (fire) at idle, got %q / %q", eng.ActiveThemeName(), eng.State())
	}

	seenStates := map[BuddyState]bool{eng.State(): true}
	seenThemes := map[string]bool{eng.ActiveThemeName(): true}

	// Advance through all registered themes x 5 states.
	wantThemes := len(eng.Registry().List())
	totalSteps := wantThemes*len(AllStates()) + 1
	for i := 0; i < totalSteps; i++ {
		eng.Tick(100 * time.Millisecond)
		seenStates[eng.State()] = true
		seenThemes[eng.ActiveThemeName()] = true
	}

	if len(seenStates) != len(AllStates()) {
		t.Fatalf("demo visited %d states, want all %d", len(seenStates), len(AllStates()))
	}
	if len(seenThemes) != wantThemes {
		t.Fatalf("demo visited %d themes, want all %d", len(seenThemes), wantThemes)
	}

	// Exiting demo restores prior theme & state.
	eng.SetDemoMode(false)
	if eng.ActiveThemeName() != "pyro" || eng.State() != StateWorking {
		t.Fatalf("exiting demo restored %q / %q, want fire / working", eng.ActiveThemeName(), eng.State())
	}
}

func TestEngineApplySnapshotUpdatesSubagentCount(t *testing.T) {
	eng := NewEngine(NewRegistry())
	eng.SetEnabled(true)

	state := eng.ApplySnapshot(SessionSnapshot{
		AgentState: "working",
		Subagents: []SubagentInfo{
			{Name: "s1", Status: "running"},
			{Name: "s2", Status: "running"},
			{Name: "s3", Status: "completed"},
		},
	})
	if state != StateSubagentsRunning || eng.SubagentCount() != 2 {
		t.Fatalf("ApplySnapshot got state=%q count=%d, want subagents_running / 2", state, eng.SubagentCount())
	}
	if fr := eng.CurrentFrame(); fr.SubagentCount != 2 {
		t.Fatalf("CurrentFrame.SubagentCount = %d, want 2", fr.SubagentCount)
	}
}
