package growth

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/1vk3y/nyxo/pkg/adapter"
	"github.com/1vk3y/nyxo/pkg/sprite"
)

func TestAntiSpamHeartbeatsAndTurnXPAndAchievements(t *testing.T) {
	reg := sprite.NewRegistry()
	monster, _ := reg.Get("astra")
	p := NewProfile()
	t0 := time.Date(2026, 12, 9, 2, 10, 0, 0, time.Local) // 02:10 local -> triggers night_owl on turn completion!

	// Rapid 300ms heartbeats (like agy title refreshes) must NOT farm XP beyond initial daily check-in.
	evWork := adapter.Event{
		Source:            adapter.SourceAgy,
		State:             sprite.StateWorking,
		Label:             "working",
		TerminalSessionID: "sess-1",
	}
	out1 := RecordEvent(p, evWork, monster, t0)
	if out1.XPGained != XPDailyCheckIn {
		t.Fatalf("first active event XP = %d, want daily check-in %d", out1.XPGained, XPDailyCheckIn)
	}
	for i := 1; i <= 10; i++ {
		out := RecordEvent(p, evWork, monster, t0.Add(time.Duration(i)*300*time.Millisecond))
		if out.XPGained != 0 {
			t.Fatalf("heartbeat #%d unexpectedly farmed %d XP", i, out.XPGained)
		}
	}

	// Completing turn after 12 seconds awards turn XP + first_spark + night_owl achievements!
	evIdle := adapter.Event{
		Source:            adapter.SourceAgy,
		State:             sprite.StateIdle,
		TerminalSessionID: "sess-1",
	}
	outDone := RecordEvent(p, evIdle, monster, t0.Add(12*time.Second))
	if !outDone.TurnCompleted {
		t.Fatalf("expected TurnCompleted=true")
	}
	if p.TotalTurns != 1 {
		t.Fatalf("TotalTurns = %d, want 1", p.TotalTurns)
	}
	if _, ok := p.Achievements["first_spark"]; !ok {
		t.Fatalf("expected first_spark achievement unlocked")
	}
	if _, ok := p.Achievements["night_owl"]; !ok {
		t.Fatalf("expected night_owl achievement unlocked at 02:10 local time")
	}
	if sp := p.EnsureSpecies("astra"); sp.Level < 2 {
		t.Fatalf("expected Lv >= 2 after daily check-in + turn + 2 achievements, got Lv.%d (xp=%d)", sp.Level, sp.XP)
	}
}

func TestEvolutionFormLockAndAtomicPersistence(t *testing.T) {
	reg := sprite.NewRegistry()
	astra, _ := reg.Get("astra")
	p := NewProfile()
	sp := p.EnsureSpecies("astra")
	now := time.Date(2026, 12, 9, 14, 0, 0, 0, time.UTC)

	// Enable form Lock -> leveling past Lv.10 must NOT evolve yet!
	sp.Locked = true
	leveled, evolved := ApplyXP(p, sp, 1500, astra, now)
	if !leveled || sp.Level < 10 {
		t.Fatalf("expected level >= 10, got Lv.%d", sp.Level)
	}
	if evolved || sp.Stage != 1 {
		t.Fatalf("Lock must block evolution, got evolved=%v stage=%d", evolved, sp.Stage)
	}

	// Remove Lock and gain 1 XP -> evolves straight to Stage 2!
	sp.Locked = false
	_, evolved = ApplyXP(p, sp, 1, astra, now)
	if !evolved || sp.Stage != 2 || !sp.HasUnlockedStage(2) {
		t.Fatalf("expected evolution to Stage 2, got evolved=%v stage=%d unlocked=%v", evolved, sp.Stage, sp.UnlockedStages)
	}
	if p.LastEvolution == nil || p.LastEvolution.ToStage != 2 {
		t.Fatalf("expected LastEvolution recorded: %+v", p.LastEvolution)
	}

	// Display override lets trainer show Stage 1 while remaining Stage 2.
	sp.DisplayStageOverride = 1
	if got := sp.EffectiveDisplayStage(); got != 1 {
		t.Fatalf("EffectiveDisplayStage = %d, want 1", got)
	}

	// Advance to Lv.25+ -> Stage 3 Astra!
	_, evolved = ApplyXP(p, sp, 6000, astra, now)
	if !evolved || sp.Level < 25 || sp.Stage != 3 || !sp.HasUnlockedStage(3) {
		t.Fatalf("expected Stage 3 at Lv.25+, got Lv.%d stage=%d unlocked=%v", sp.Level, sp.Stage, sp.UnlockedStages)
	}

	// Atomic save & reload round-trip.
	path := filepath.Join(t.TempDir(), "profile.json")
	if err := SaveProfileAtomic(path, p); err != nil {
		t.Fatalf("SaveProfileAtomic: %v", err)
	}
	loaded, err := LoadProfile(path)
	if err != nil {
		t.Fatalf("LoadProfile: %v", err)
	}
	lsp := loaded.EnsureSpecies("astra")
	if lsp.Level != sp.Level || lsp.Stage != 3 || lsp.DisplayStageOverride != 1 {
		t.Fatalf("reloaded species mismatch: %+v", lsp)
	}
}

func TestApprovalBondErrorRecoveryAndPolyglotAchievements(t *testing.T) {
	reg := sprite.NewRegistry()
	fire, _ := reg.Get("pyro")
	p := NewProfile()
	p.ActiveSpecies = "pyro"
	t0 := time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)

	// Claude turn: working -> waiting_approval -> working -> error -> working -> idle
	RecordEvent(p, adapter.Event{Source: adapter.SourceClaude, State: sprite.StateWorking, TerminalSessionID: "c1"}, fire, t0)
	RecordEvent(p, adapter.Event{Source: adapter.SourceClaude, State: sprite.StateWaitingApproval, TerminalSessionID: "c1"}, fire, t0.Add(2*time.Second))
	RecordEvent(p, adapter.Event{Source: adapter.SourceClaude, State: sprite.StateWorking, Label: "Bash", TerminalSessionID: "c1"}, fire, t0.Add(4*time.Second))
	RecordEvent(p, adapter.Event{Source: adapter.SourceClaude, State: sprite.StateError, TerminalSessionID: "c1"}, fire, t0.Add(6*time.Second))
	RecordEvent(p, adapter.Event{Source: adapter.SourceClaude, State: sprite.StateWorking, TerminalSessionID: "c1"}, fire, t0.Add(8*time.Second))
	RecordEvent(p, adapter.Event{Source: adapter.SourceClaude, State: sprite.StateIdle, TerminalSessionID: "c1"}, fire, t0.Add(15*time.Second))

	if p.TotalApprovals != 1 || p.TotalRecoveries != 1 || p.TotalTools < 1 {
		t.Fatalf("unexpected stats: approvals=%d recoveries=%d tools=%d", p.TotalApprovals, p.TotalRecoveries, p.TotalTools)
	}

	// Second CLI (codex) turn + subagents -> unlocks swarm_rookie & polyglot_trainer!
	RecordEvent(p, adapter.Event{Source: adapter.SourceCodex, State: sprite.StateSubagentsRunning, SubagentCount: 3, TerminalSessionID: "x1"}, fire, t0.Add(20*time.Second))
	RecordEvent(p, adapter.Event{Source: adapter.SourceCodex, State: sprite.StateIdle, TerminalSessionID: "x1"}, fire, t0.Add(30*time.Second))

	for _, want := range []string{"first_spark", "swarm_rookie", "swarm_commander", "polyglot_trainer"} {
		if _, ok := p.Achievements[want]; !ok {
			t.Fatalf("expected achievement %q unlocked, have %v", want, p.Achievements)
		}
	}
}
