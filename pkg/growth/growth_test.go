package growth

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1vk3y/hexmoss/pkg/adapter"
	"github.com/1vk3y/hexmoss/pkg/sprite"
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

	// Remove Lock and gain 1 XP -> marks PendingEvolutionStage = 2 (manual confirmation ceremony)!
	sp.Locked = false
	_, evolved = ApplyXP(p, sp, 1, astra, now)
	if evolved || sp.Stage != 1 || sp.PendingEvolutionStage != 2 {
		t.Fatalf("expected pending evolution to Stage 2 (not silent auto-evolve), got evolved=%v stage=%d pending=%d", evolved, sp.Stage, sp.PendingEvolutionStage)
	}
	if p.LastEvolution == nil || p.LastEvolution.Kind != "evolution_ready" || p.LastEvolution.ToStage != 2 {
		t.Fatalf("expected evolution_ready notice recorded: %+v", p.LastEvolution)
	}

	// Trainer manually confirms evolution -> executes Stage 2 evolution ceremony!
	fromS, toS, _, err := ConfirmEvolution(p, "astra", astra, now)
	if err != nil || fromS != 1 || toS != 2 || sp.Stage != 2 || !sp.HasUnlockedStage(2) || sp.PendingEvolutionStage != 0 {
		t.Fatalf("ConfirmEvolution to Stage 2 failed: err=%v from=%d to=%d stage=%d pending=%d unlocked=%v", err, fromS, toS, sp.Stage, sp.PendingEvolutionStage, sp.UnlockedStages)
	}
	if p.LastEvolution == nil || p.LastEvolution.Kind != "evolution" || p.LastEvolution.ToStage != 2 {
		t.Fatalf("expected confirmed evolution notice: %+v", p.LastEvolution)
	}
	if _, ok := p.Achievements["first_evolution"]; !ok {
		t.Fatalf("expected first_evolution achievement unlocked on ConfirmEvolution")
	}

	// Display override lets trainer show Stage 1 while remaining Stage 2.
	sp.DisplayStageOverride = 1
	if got := sp.EffectiveDisplayStage(); got != 1 {
		t.Fatalf("EffectiveDisplayStage = %d, want 1", got)
	}

	// Advance to Lv.25+ -> marks PendingEvolutionStage = 3, then confirm to Stage 3 Astra!
	_, evolved = ApplyXP(p, sp, 6000, astra, now)
	if evolved || sp.Level < 25 || sp.Stage != 2 || sp.PendingEvolutionStage != 3 {
		t.Fatalf("expected pending Stage 3 at Lv.25+, got Lv.%d stage=%d pending=%d", sp.Level, sp.Stage, sp.PendingEvolutionStage)
	}
	if _, toS, _, err := ConfirmEvolution(p, "astra", astra, now); err != nil || toS != 3 || sp.Stage != 3 || !sp.HasUnlockedStage(3) {
		t.Fatalf("ConfirmEvolution to Stage 3 failed: err=%v to=%d stage=%d unlocked=%v", err, toS, sp.Stage, sp.UnlockedStages)
	}
	// Re-apply display override for persistence round-trip test below.
	sp.DisplayStageOverride = 1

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
	if p.Nutrients.Compute <= 0 || p.Nutrients.Craft <= 0 || p.Nutrients.Swarm <= 0 || p.Nutrients.Grit <= 0 || p.Nutrients.Night <= 0 {
		t.Fatalf("expected all 5 nutrients > 0 after polyglot+tool+swarm+grit flow, got %+v", p.Nutrients)
	}
}

func TestDualFactorMysteryEggIncubationAndHatch(t *testing.T) {
	reg := sprite.NewRegistry()
	eggPack, ok := reg.Get("egg_shadow")
	if !ok || !eggPack.IsEgg() {
		t.Fatalf("expected egg_shadow pack in registry")
	}

	p := NewProfile()
	t0 := time.Date(2026, 12, 9, 2, 0, 0, 0, time.Local) // 02:00 local -> Night nutrient!
	egg, err := AdoptEgg(p, eggPack, false, t0)
	if err != nil {
		t.Fatalf("AdoptEgg failed: %v", err)
	}
	if egg.Stage != 1 || egg.ReadyToHatch {
		t.Fatalf("unexpected initial egg state: %+v", egg)
	}

	// Anti-cheese check 1: lots of AI heat in only 1 minute must NOT allow hatch!
	FeedActiveEgg(p, 150, Nutrients{Night: 30, Compute: 10}, t0.Add(1*time.Minute))
	if egg.ReadyToHatch {
		t.Fatalf("egg must not be ready before RequiredMinutes")
	}
	if _, _, err := HatchActiveEgg(p, reg, t0.Add(1*time.Minute)); err == nil {
		t.Fatalf("expected error hatching before time gate")
	}

	// Anti-cheese check 2: 3 hours elapsed with zero heat on a fresh egg must NOT allow hatch!
	p2 := NewProfile()
	egg2, _ := AdoptEgg(p2, eggPack, false, t0)
	SyncEggProgress(egg2, t0.Add(3*time.Hour))
	if egg2.ReadyToHatch {
		t.Fatalf("egg must not hatch on idle time alone without AI heat")
	}

	// Both time (2h+) AND heat (100+) satisfied -> Stage 3 & ReadyToHatch!
	tReady := t0.Add(125 * time.Minute)
	SyncEggProgress(egg, tReady)
	if !egg.ReadyToHatch || egg.Stage != 3 {
		t.Fatalf("expected ready Stage 3 egg, got stage=%d ready=%v", egg.Stage, egg.ReadyToHatch)
	}

	chosen, sp, err := HatchActiveEgg(p, reg, tReady)
	if err != nil {
		t.Fatalf("HatchActiveEgg failed: %v", err)
	}
	if chosen == nil || chosen.Name != "sylva" {
		t.Fatalf("expected egg_shadow + Night nutrient to hatch sylva, got %v", chosen)
	}
	if p.ActiveEgg != nil || p.TotalHatched != 1 || p.ActiveSpecies != "sylva" {
		t.Fatalf("post-hatch profile invalid: egg=%v hatched=%d active=%q", p.ActiveEgg, p.TotalHatched, p.ActiveSpecies)
	}
	if sp.HatchedFrom != "egg_shadow" || sp.Nutrients.Night < 30 {
		t.Fatalf("expected hatched metadata & birth nutrients transferred, got %+v", sp)
	}
	if _, ok := p.Achievements["egg_keeper"]; !ok {
		t.Fatalf("expected egg_keeper achievement unlocked")
	}
	if p.LastHatch == nil || p.LastHatch.Species != "sylva" {
		t.Fatalf("expected LastHatch recorded: %+v", p.LastHatch)
	}
}

func TestUpdateProfileAtomicPreservesCorruptFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.json")
	corrupt := []byte("{not valid json!!!")
	if err := os.WriteFile(path, corrupt, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateProfileAtomic(path, func(p *Profile) (bool, error) {
		p.ActiveSpecies = "pyro"
		return true, nil
	}); err == nil {
		t.Fatalf("expected UpdateProfileAtomic to abort on corrupt existing profile")
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(corrupt) {
		t.Fatalf("corrupt profile was overwritten! got=%q err=%v", string(got), err)
	}
}
