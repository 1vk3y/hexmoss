package growth

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/1vk3y/hexmoss/pkg/adapter"
	"github.com/1vk3y/hexmoss/pkg/sprite"
)

const (
	ProfileVersion     = 1
	MaxLevel           = 99
	MaxProfileBytes    = 128 * 1024
	EnvProfilePath     = "HEXMOSS_PROFILE"
	MinTurnDuration    = 5 * time.Second
	ActivePulseGap     = 60 * time.Second
	SubagentXPCooldown = 60 * time.Second
)

const (
	XPTurnComplete    = 15
	XPActivePulse     = 8
	XPSubagentSynergy = 12
	XPApprovalBond    = 10
	XPErrorRecovery   = 12
	XPDailyCheckIn    = 25
)

// XPForNextLevel returns the XP needed to advance from level to level+1.
// Smooth quadratic progression: Lv.1->2 = 40 XP, Lv.9->10 = 200 XP (total 1,080 XP).
func XPForNextLevel(level int) int {
	if level < 1 {
		level = 1
	}
	return 40 + (level-1)*20
}

// DefaultProfilePath resolves the persistent partner growth profile location,
// defaulting to ~/.cache/hexmoss/profile.json (adjacent to state.json).
func DefaultProfilePath() string {
	if env := strings.TrimSpace(os.Getenv(EnvProfilePath)); env != "" {
		return env
	}
	return filepath.Join(filepath.Dir(adapter.DefaultStatePath()), "profile.json")
}

// ProfilePathForState derives the profile.json path adjacent to a given state.json path.
func ProfilePathForState(statePath string) string {
	if env := strings.TrimSpace(os.Getenv(EnvProfilePath)); env != "" {
		return env
	}
	if strings.TrimSpace(statePath) == "" {
		return DefaultProfilePath()
	}
	return filepath.Join(filepath.Dir(statePath), "profile.json")
}

// SpeciesProgress stores per-species growth, nutrient, and evolution state.
type SpeciesProgress struct {
	Species               string    `json:"species"`
	Nickname              string    `json:"nickname,omitempty"`
	Personality           string    `json:"personality,omitempty"`
	Level                 int       `json:"level"`
	XP                    int       `json:"xp"`
	TotalXP               int       `json:"total_xp"`
	Stage                 int       `json:"stage"`
	PendingEvolutionStage int       `json:"pending_evolution_stage,omitempty"`
	UnlockedStages        []int     `json:"unlocked_stages"`
	Locked                bool      `json:"locked,omitempty"`
	DisplayStageOverride  int       `json:"display_stage_override,omitempty"`
	Nutrients             Nutrients `json:"nutrients,omitempty"`
	AdoptedAt             time.Time `json:"adopted_at,omitempty"`
	ActiveDays            int       `json:"active_days,omitempty"`
	LastActiveDate        string    `json:"last_active_date,omitempty"`
	HatchedFrom           string    `json:"hatched_from,omitempty"`
	CreatorHandle         string    `json:"creator_handle,omitempty"`
	CreatorTag            string    `json:"creator_tag,omitempty"`
	GenomeHash            string    `json:"genome_hash,omitempty"`
	Chroma                bool      `json:"chroma,omitempty"`
	ChromaHueShift        int       `json:"chroma_hue_shift,omitempty"`
	OriginalTrainer       string    `json:"original_trainer,omitempty"`
	TradedAt              time.Time `json:"traded_at,omitempty"`
	TradeCount            int       `json:"trade_count,omitempty"`
	MutationTag           string    `json:"mutation_tag,omitempty"`
	EvolvedAt             time.Time `json:"evolved_at,omitempty"`
}

// EffectivePersonality returns this specimen's normalized personality, falling
// back to a deterministic default for legacy saves.
func (sp *SpeciesProgress) EffectivePersonality() Personality {
	if sp == nil {
		return PersonalityCalm
	}
	if p, ok := NormalizePersonality(sp.Personality); ok {
		return p
	}
	return DefaultPersonalityForSpecies(sp.Species, sp.AdoptedAt)
}

// EffectiveDisplayStage returns the stage to visually render (honoring any
// unlocked display override such as choosing Stage 1 while at Stage 3).
func (sp *SpeciesProgress) EffectiveDisplayStage() int {
	if sp == nil {
		return 1
	}
	if sp.DisplayStageOverride > 0 && sp.HasUnlockedStage(sp.DisplayStageOverride) {
		return sp.DisplayStageOverride
	}
	if sp.Stage < 1 {
		return 1
	}
	return sp.Stage
}

// HasUnlockedStage reports whether stage has been unlocked for this species.
func (sp *SpeciesProgress) HasUnlockedStage(stage int) bool {
	if sp == nil {
		return stage == 1
	}
	if stage == 1 {
		return true
	}
	for _, s := range sp.UnlockedStages {
		if s == stage {
			return true
		}
	}
	return false
}

func (sp *SpeciesProgress) unlockStage(stage int) {
	if stage < 1 {
		return
	}
	if !sp.HasUnlockedStage(stage) {
		sp.UnlockedStages = append(sp.UnlockedStages, stage)
		sort.Ints(sp.UnlockedStages)
	}
}

// NoticeEvent records the latest evolution or achievement unlock for gentle,
// non-intrusive visual celebration in terminal & macOS companions.
type NoticeEvent struct {
	Kind            string    `json:"kind"` // "evolution" | "evolution_ready" | "achievement" | "hatch" | "trade"
	Species         string    `json:"species,omitempty"`
	FromStage       int       `json:"from_stage,omitempty"`
	ToStage         int       `json:"to_stage,omitempty"`
	StageName       string    `json:"stage_name,omitempty"`
	Level           int       `json:"level,omitempty"`
	ID              string    `json:"id,omitempty"`
	Title           string    `json:"title,omitempty"`
	RewardXP        int       `json:"reward_xp,omitempty"`
	OriginalTrainer string    `json:"original_trainer,omitempty"`
	Chroma          bool      `json:"chroma,omitempty"`
	ChromaHueShift  int       `json:"chroma_hue_shift,omitempty"`
	MutationTag     string    `json:"mutation_tag,omitempty"`
	At              time.Time `json:"at"`
}

// SessionEdge tracks per-session state transitions to prevent heartbeat XP farming.
type SessionEdge struct {
	LastState        sprite.BuddyState `json:"last_state"`
	LastLabel        string            `json:"last_label,omitempty"`
	LastContextPct   int               `json:"last_context_pct,omitempty"`
	ActiveSince      time.Time         `json:"active_since,omitempty"`
	LastPulseAt      time.Time         `json:"last_pulse_at,omitempty"`
	LastSubagentXPAt time.Time         `json:"last_subagent_xp_at,omitempty"`
	LastToolAt       time.Time         `json:"last_tool_at,omitempty"`
	HadError         bool              `json:"had_error,omitempty"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

// Profile persists trainer stats, 5-dimension nutrients, mystery egg incubation,
// per-species levels/evolutions, and achievements.
type Profile struct {
	Version              int                         `json:"version"`
	Onboarded            bool                        `json:"onboarded,omitempty"`
	ActiveSpecies        string                      `json:"active_species"`
	Species              map[string]*SpeciesProgress `json:"species"`
	Nutrients            Nutrients                   `json:"nutrients,omitempty"`
	ActiveEgg            *ActiveEgg                  `json:"active_egg,omitempty"`
	TotalHatched         int                         `json:"total_hatched,omitempty"`
	TotalTrades          int                         `json:"total_trades,omitempty"`
	Achievements         map[string]time.Time        `json:"achievements"`
	TotalTurns           int                         `json:"total_turns"`
	TotalTools           int                         `json:"total_tools"`
	TotalSubagentRuns    int                         `json:"total_subagent_runs"`
	MaxParallelSubagents int                         `json:"max_parallel_subagents"`
	TotalApprovals       int                         `json:"total_approvals"`
	TotalRecoveries      int                         `json:"total_recoveries"`
	CLICounts            map[string]int              `json:"cli_counts"`
	StreakDays           int                         `json:"streak_days"`
	LastActiveDate       string                      `json:"last_active_date,omitempty"`
	LastEvolution        *NoticeEvent                `json:"last_evolution,omitempty"`
	LastAchievement      *NoticeEvent                `json:"last_achievement,omitempty"`
	LastHatch            *NoticeEvent                `json:"last_hatch,omitempty"`
	LastTrade            *NoticeEvent                `json:"last_trade,omitempty"`
	AppliedTradeIDs      []string                    `json:"applied_trade_ids,omitempty"`
	UpdatedAt            time.Time                   `json:"updated_at"`
	SessionEdges         map[string]*SessionEdge     `json:"session_edges,omitempty"`
}

const maxAppliedTradeIDs = 256

// HasAppliedTrade reports whether tradeID has already been applied to this profile.
func (p *Profile) HasAppliedTrade(tradeID string) bool {
	if p == nil {
		return false
	}
	id := strings.TrimSpace(tradeID)
	if id == "" {
		return false
	}
	for _, existing := range p.AppliedTradeIDs {
		if existing == id {
			return true
		}
	}
	return false
}

// MarkAppliedTrade atomically records tradeID in AppliedTradeIDs (deduplicated
// and bounded to the most recent 256 trades) so crash-recovery retries never
// double-credit nutrients, XP, or TotalTrades.
func (p *Profile) MarkAppliedTrade(tradeID string) {
	if p == nil {
		return
	}
	id := strings.TrimSpace(tradeID)
	if id == "" || p.HasAppliedTrade(id) {
		return
	}
	p.AppliedTradeIDs = append(p.AppliedTradeIDs, id)
	if len(p.AppliedTradeIDs) > maxAppliedTradeIDs {
		p.AppliedTradeIDs = p.AppliedTradeIDs[len(p.AppliedTradeIDs)-maxAppliedTradeIDs:]
	}
}

// NewProfile initializes a clean Level 1 trainer profile.
func NewProfile() *Profile {
	p := &Profile{
		Version:       ProfileVersion,
		ActiveSpecies: sprite.DefaultThemeName,
		Species:       make(map[string]*SpeciesProgress),
		Achievements:  make(map[string]time.Time),
		CLICounts:     make(map[string]int),
		SessionEdges:  make(map[string]*SessionEdge),
	}
	p.EnsureSpecies(sprite.DefaultThemeName)
	return p
}

// EnsureSpecies returns (or initializes) the SpeciesProgress entry for name.
func (p *Profile) EnsureSpecies(name string) *SpeciesProgress {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		key = sprite.DefaultThemeName
	}
	if p.Species == nil {
		p.Species = make(map[string]*SpeciesProgress)
	}
	if sp, ok := p.Species[key]; ok && sp != nil {
		if sp.Level < 1 {
			sp.Level = 1
		}
		if sp.Stage < 1 {
			sp.Stage = 1
		}
		if len(sp.UnlockedStages) == 0 {
			sp.UnlockedStages = []int{1}
		}
		if _, ok := NormalizePersonality(sp.Personality); !ok {
			sp.Personality = string(DefaultPersonalityForSpecies(key, sp.AdoptedAt))
		}
		return sp
	}
	sp := &SpeciesProgress{
		Species:        key,
		Personality:    string(DefaultPersonalityForSpecies(key, time.Time{})),
		Level:          1,
		XP:             0,
		TotalXP:        0,
		Stage:          1,
		UnlockedStages: []int{1},
	}
	p.Species[key] = sp
	return sp
}

// SetSpeciesPersonality validates and assigns an orthogonal personality trait
// to species (or the active partner when species is empty).
func SetSpeciesPersonality(p *Profile, species, raw string, now time.Time) (*SpeciesProgress, Personality, error) {
	if p == nil {
		return nil, "", fmt.Errorf("profile is nil")
	}
	pers, ok := NormalizePersonality(raw)
	if !ok {
		return nil, "", fmt.Errorf("unknown personality %q (allowed: calm, driven, playful, feisty)", raw)
	}
	slug := strings.ToLower(strings.TrimSpace(species))
	if slug == "" {
		slug = p.ActiveSpecies
	}
	sp := p.EnsureSpecies(slug)
	sp.Personality = string(pers)
	if !now.IsZero() {
		p.UpdatedAt = now.UTC()
	} else {
		p.UpdatedAt = time.Now().UTC()
	}
	return sp, pers, nil
}

// OwnedSpeciesCount returns how many distinct species the user has adopted,
// hatched, or actively trained.
func (p *Profile) OwnedSpeciesCount() int {
	if p == nil {
		return 0
	}
	count := 0
	for _, sp := range p.Species {
		if sp == nil {
			continue
		}
		if sp.TotalXP > 0 || !sp.AdoptedAt.IsZero() || sp.HatchedFrom != "" || sp.TradeCount > 0 || !sp.TradedAt.IsZero() || sp.Species == p.ActiveSpecies {
			count++
		}
	}
	return count
}

// HighestStageAcrossSpecies returns the highest evolution stage achieved on any species.
func (p *Profile) HighestStageAcrossSpecies() int {
	best := 1
	for _, sp := range p.Species {
		if sp == nil {
			continue
		}
		if sp.Stage > best {
			best = sp.Stage
		}
		for _, s := range sp.UnlockedStages {
			if s > best {
				best = s
			}
		}
	}
	return best
}

// RecordOutcome summarizes XP, level-ups, evolutions, and achievements granted by an event.
type RecordOutcome struct {
	XPGained        int
	LeveledUp       bool
	Evolved         bool
	NewLevel        int
	NewStage        int
	NewAchievements []AchievementDef
	TurnCompleted   bool
	ProfileChanged  bool
}

// RecordEvent updates p using state-edge & cooldown-gated rules from a live CLI event.
// High-frequency heartbeats (such as agy's 300ms title refreshes) do not farm XP.
func RecordEvent(p *Profile, ev adapter.Event, theme *sprite.Theme, now time.Time) RecordOutcome {
	var out RecordOutcome
	if p == nil {
		return out
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if p.Achievements == nil {
		p.Achievements = make(map[string]time.Time)
	}
	if p.CLICounts == nil {
		p.CLICounts = make(map[string]int)
	}
	if p.SessionEdges == nil {
		p.SessionEdges = make(map[string]*SessionEdge)
	}

	speciesName := p.ActiveSpecies
	if strings.TrimSpace(speciesName) == "" {
		speciesName = sprite.DefaultThemeName
		p.ActiveSpecies = speciesName
	}
	if theme != nil && theme.Name != "" {
		speciesName = theme.Name
		p.ActiveSpecies = speciesName
	}
	sp := p.EnsureSpecies(speciesName)

	// 1. Daily check-in & streak tracking (once per local date on any active event).
	earnedXP := 0
	var nutDelta Nutrients
	eggHeatDelta := 0
	isActiveState := func(s sprite.BuddyState) bool {
		return s == sprite.StateWorking || s == sprite.StateThinking || s == sprite.StateSubagentsRunning
	}

	if ev.State != sprite.StateIdle && ev.State != sprite.StateSleeping {
		today := now.Local().Format("2006-01-02")
		if p.LastActiveDate != today {
			if p.LastActiveDate != "" {
				yesterday := now.Local().AddDate(0, 0, -1).Format("2006-01-02")
				if p.LastActiveDate == yesterday {
					p.StreakDays++
				} else {
					p.StreakDays = 1
				}
			} else {
				p.StreakDays = 1
			}
			p.LastActiveDate = today
			earnedXP += XPDailyCheckIn
			eggHeatDelta += 12
			out.ProfileChanged = true
		}
		if sp.LastActiveDate != today {
			sp.LastActiveDate = today
			sp.ActiveDays++
			if sp.AdoptedAt.IsZero() {
				sp.AdoptedAt = now.UTC()
			}
			out.ProfileChanged = true
		}
	}

	// 2. Per-session edge detection.
	edgeKey := adapter.SessionFileKey(ev)
	if edgeKey == "" {
		edgeKey = string(ev.Source)
	}
	if edgeKey == "" {
		edgeKey = "default"
	}
	edge, existed := p.SessionEdges[edgeKey]
	if !existed || edge == nil {
		edge = &SessionEdge{LastState: sprite.StateIdle}
		p.SessionEdges[edgeKey] = edge
	}

	prevState := edge.LastState
	newState := ev.State

	// Context-window growth feeds Compute nutrient smoothly (capped per step).
	if ev.ContextPct > edge.LastContextPct && ev.ContextPct <= 100 {
		diff := ev.ContextPct - edge.LastContextPct
		if diff >= 2 {
			gain := diff / 2
			if gain > 8 {
				gain = 8
			}
			nutDelta.Compute += gain
			eggHeatDelta += gain
			out.ProfileChanged = true
		}
		edge.LastContextPct = ev.ContextPct
	} else if ev.ContextPct > 0 && ev.ContextPct < edge.LastContextPct {
		// Session compacted or restarted context window.
		edge.LastContextPct = ev.ContextPct
	}

	// Approval bond: responding to waiting_approval -> thinking/working/subagents.
	if prevState == sprite.StateWaitingApproval && isActiveState(newState) {
		p.TotalApprovals++
		earnedXP += XPApprovalBond
		nutDelta.Grit += 6
		eggHeatDelta += 8
		out.ProfileChanged = true
	}

	// Subagent synergy: entering subagents_running with cooldown.
	if newState == sprite.StateSubagentsRunning {
		if ev.SubagentCount > p.MaxParallelSubagents {
			p.MaxParallelSubagents = ev.SubagentCount
			out.ProfileChanged = true
		}
		if prevState != sprite.StateSubagentsRunning && (edge.LastSubagentXPAt.IsZero() || now.Sub(edge.LastSubagentXPAt) >= SubagentXPCooldown) {
			p.TotalSubagentRuns++
			edge.LastSubagentXPAt = now
			earnedXP += XPSubagentSynergy
			mult := ev.SubagentCount
			if mult < 1 {
				mult = 1
			}
			if mult > 4 {
				mult = 4
			}
			nutDelta.Swarm += 6 * mult
			eggHeatDelta += 10
			out.ProfileChanged = true
		}
	}

	// Track active span start and error flag.
	if newState == sprite.StateError {
		edge.HadError = true
	}
	if isActiveState(newState) {
		if edge.ActiveSince.IsZero() || prevState == sprite.StateIdle || prevState == sprite.StateSleeping {
			edge.ActiveSince = now
		}
		if newState == sprite.StateThinking && prevState != sprite.StateThinking {
			nutDelta.Compute += 3
			eggHeatDelta += 3
			out.ProfileChanged = true
		}
		// Count distinct tool executions (ignoring generic "working"/"thinking" labels).
		lbl := strings.ToLower(strings.TrimSpace(ev.Label))
		if lbl != "" && lbl != "working" && lbl != "thinking" && lbl != "approve?" && lbl != "error" {
			if lbl != edge.LastLabel || edge.LastToolAt.IsZero() || now.Sub(edge.LastToolAt) >= 5*time.Second {
				p.TotalTools++
				edge.LastLabel = lbl
				edge.LastToolAt = now
				nutDelta.Craft += 3
				eggHeatDelta += 4
				out.ProfileChanged = true
			}
		}
		// Active coding pulse: capped at once per 60s.
		if !edge.ActiveSince.IsZero() && now.Sub(edge.ActiveSince) >= ActivePulseGap &&
			(edge.LastPulseAt.IsZero() || now.Sub(edge.LastPulseAt) >= ActivePulseGap) {
			edge.LastPulseAt = now
			earnedXP += XPActivePulse
			nutDelta.Compute += 2
			nutDelta.Craft += 2
			eggHeatDelta += 6
			out.ProfileChanged = true
		}
	}

	// Turn completion: active -> idle after at least MinTurnDuration.
	if (newState == sprite.StateIdle || newState == sprite.StateSleeping) && isActiveState(prevState) {
		if !edge.ActiveSince.IsZero() && now.Sub(edge.ActiveSince) >= MinTurnDuration {
			p.TotalTurns++
			out.TurnCompleted = true
			earnedXP += XPTurnComplete
			nutDelta.Compute += 5
			eggHeatDelta += 12
			if ev.Source != "" && ev.Source != adapter.SourceGeneric {
				p.CLICounts[string(ev.Source)]++
			}
			// Late-night (00:00-05:00 local) or polyglot multi-CLI coding feeds Night nutrient.
			localHour := now.Local().Hour()
			if localHour >= 0 && localHour < 5 {
				nutDelta.Night += 8
			}
			activeCLIs := 0
			for k, v := range p.CLICounts {
				if k != "" && k != "generic" && v > 0 {
					activeCLIs++
				}
			}
			if activeCLIs >= 2 {
				nutDelta.Night += 3
			}
			if edge.HadError {
				p.TotalRecoveries++
				earnedXP += XPErrorRecovery
				nutDelta.Grit += 8
				eggHeatDelta += 8
				edge.HadError = false
			}
			out.ProfileChanged = true
		}
		edge.ActiveSince = time.Time{}
		edge.LastLabel = ""
	}

	if nutDelta.Total() > 0 {
		p.Nutrients.Add(nutDelta)
		sp.Nutrients.Add(nutDelta)
		out.ProfileChanged = true
	}
	if p.ActiveEgg != nil {
		if FeedActiveEgg(p, eggHeatDelta, nutDelta, now) {
			out.ProfileChanged = true
		}
	}

	if edge.LastState != newState {
		edge.LastState = newState
		out.ProfileChanged = true
	}
	edge.UpdatedAt = now.UTC()
	pruneSessionEdges(p.SessionEdges, 32)

	// 3. Apply earned XP & check evolution.
	if earnedXP > 0 {
		leveled, evolved := ApplyXP(p, sp, earnedXP, theme, now)
		out.XPGained += earnedXP
		out.LeveledUp = out.LeveledUp || leveled
		out.Evolved = out.Evolved || evolved
		out.ProfileChanged = true
	}

	// 4. Evaluate achievements (may award bonus XP and trigger a follow-up evolution!).
	for _, ach := range AllAchievements() {
		if _, already := p.Achievements[ach.ID]; already {
			continue
		}
		if achievementSatisfied(ach.ID, p, out.TurnCompleted, now) {
			p.Achievements[ach.ID] = now.UTC()
			out.NewAchievements = append(out.NewAchievements, ach)
			p.LastAchievement = &NoticeEvent{
				Kind:     "achievement",
				ID:       ach.ID,
				Title:    ach.Title,
				RewardXP: ach.RewardXP,
				At:       now.UTC(),
			}
			if ach.RewardXP > 0 {
				leveled, evolved := ApplyXP(p, sp, ach.RewardXP, theme, now)
				out.XPGained += ach.RewardXP
				out.LeveledUp = out.LeveledUp || leveled
				out.Evolved = out.Evolved || evolved
			}
			out.ProfileChanged = true
		}
	}

	// Re-check evolution-gated achievements if bonus XP just evolved the creature.
	if out.Evolved {
		for _, ach := range AllAchievements() {
			if ach.ID != "first_evolution" && ach.ID != "apex_form" {
				continue
			}
			if _, already := p.Achievements[ach.ID]; already {
				continue
			}
			if achievementSatisfied(ach.ID, p, out.TurnCompleted, now) {
				p.Achievements[ach.ID] = now.UTC()
				out.NewAchievements = append(out.NewAchievements, ach)
				p.LastAchievement = &NoticeEvent{
					Kind:     "achievement",
					ID:       ach.ID,
					Title:    ach.Title,
					RewardXP: ach.RewardXP,
					At:       now.UTC(),
				}
				if ach.RewardXP > 0 {
					leveled, evolved := ApplyXP(p, sp, ach.RewardXP, theme, now)
					out.XPGained += ach.RewardXP
					out.LeveledUp = out.LeveledUp || leveled
					out.Evolved = out.Evolved || evolved
				}
			}
		}
	}

	out.NewLevel = sp.Level
	out.NewStage = sp.Stage
	if out.ProfileChanged {
		p.UpdatedAt = now.UTC()
	}
	return out
}

// ApplyXP adds delta XP to sp, advancing Level (up to MaxLevel) and checking
// stage evolution against theme (or default Lv.10 / Lv.25 thresholds if theme == nil).
func ApplyXP(p *Profile, sp *SpeciesProgress, delta int, theme *sprite.Theme, now time.Time) (leveledUp bool, evolved bool) {
	if sp == nil || delta <= 0 {
		return false, false
	}
	if sp.Level < 1 {
		sp.Level = 1
	}
	if sp.Stage < 1 {
		sp.Stage = 1
	}
	sp.TotalXP += delta
	sp.XP += delta

	for sp.Level < MaxLevel {
		need := XPForNextLevel(sp.Level)
		if sp.XP < need {
			break
		}
		sp.XP -= need
		sp.Level++
		leveledUp = true
	}
	if sp.Level >= MaxLevel {
		sp.XP = 0
	}

	targetStage := 1
	if theme != nil && len(theme.Evolutions) > 0 {
		for _, ev := range theme.Evolutions {
			minLv := ev.MinLevel
			if minLv < 1 {
				minLv = 1
			}
			if sp.Level < minLv {
				continue
			}
			if ev.MinDays > 0 && sp.ActiveDays < ev.MinDays {
				continue
			}
			if ev.MinNutrient != "" && ev.MinNutrientValue > 0 && sp.Nutrients.Get(ev.MinNutrient) < ev.MinNutrientValue {
				continue
			}
			if ev.Stage > targetStage {
				targetStage = ev.Stage
			}
		}
	} else {
		if sp.Level >= 25 {
			targetStage = 3
		} else if sp.Level >= 10 {
			targetStage = 2
		}
	}

	if targetStage > sp.Stage && !sp.Locked {
		// Never silently auto-evolve behind the scenes: mark evolution ready so the
		// trainer manually confirms and experiences the full evolution ceremony!
		prevPending := sp.PendingEvolutionStage
		if targetStage > sp.PendingEvolutionStage {
			sp.PendingEvolutionStage = targetStage
		}
		if sp.PendingEvolutionStage > prevPending {
			stageName := stageDisplayLabel(theme, sp.PendingEvolutionStage)
			if p != nil {
				p.LastEvolution = &NoticeEvent{
					Kind:      "evolution_ready",
					Species:   sp.Species,
					FromStage: sp.Stage,
					ToStage:   sp.PendingEvolutionStage,
					StageName: stageName,
					Level:     sp.Level,
					At:        now.UTC(),
				}
			}
		}
	} else if sp.Locked {
		sp.PendingEvolutionStage = 0
	}
	return leveledUp, evolved
}

// ComputeEligibleStage evaluates the highest evolution stage sp currently qualifies
// for under theme's level, active-days, and nutrient thresholds.
func ComputeEligibleStage(sp *SpeciesProgress, theme *sprite.Theme) int {
	if sp == nil {
		return 1
	}
	targetStage := 1
	if theme != nil && len(theme.Evolutions) > 0 {
		for _, ev := range theme.Evolutions {
			minLv := ev.MinLevel
			if minLv < 1 {
				minLv = 1
			}
			if sp.Level < minLv {
				continue
			}
			if ev.MinDays > 0 && sp.ActiveDays < ev.MinDays {
				continue
			}
			if ev.MinNutrient != "" && ev.MinNutrientValue > 0 && sp.Nutrients.Get(ev.MinNutrient) < ev.MinNutrientValue {
				continue
			}
			if ev.Stage > targetStage {
				targetStage = ev.Stage
			}
		}
	} else {
		if sp.Level >= 25 {
			targetStage = 3
		} else if sp.Level >= 10 {
			targetStage = 2
		}
	}
	return targetStage
}

// ConfirmEvolution performs a user-confirmed evolution ceremony for species when
// its level/days/nutrient thresholds have been met and form Lock is disabled.
func ConfirmEvolution(p *Profile, species string, theme *sprite.Theme, now time.Time) (fromStage, toStage int, stageName string, err error) {
	if p == nil {
		return 0, 0, "", fmt.Errorf("profile is nil")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	sp := p.EnsureSpecies(species)
	if sp.Locked {
		return sp.Stage, sp.Stage, "", fmt.Errorf("定形锁已开启，无法进化（请先用 hexmoss lock --lock off 解除）/ form Lock is active")
	}
	eligible := ComputeEligibleStage(sp, theme)
	if sp.PendingEvolutionStage > eligible {
		eligible = sp.PendingEvolutionStage
	}
	if eligible <= sp.Stage {
		return sp.Stage, sp.Stage, "", fmt.Errorf("当前尚未达到下一阶段进化条件（Lv.%d，Stage %d）/ not yet eligible to evolve", sp.Level, sp.Stage)
	}

	fromStage = sp.Stage
	toStage = eligible
	for s := fromStage + 1; s <= toStage; s++ {
		sp.unlockStage(s)
	}
	sp.Stage = toStage
	sp.PendingEvolutionStage = 0
	sp.DisplayStageOverride = 0
	sp.EvolvedAt = now.UTC()
	stageName = stageDisplayLabel(theme, toStage)

	p.LastEvolution = &NoticeEvent{
		Kind:      "evolution",
		Species:   sp.Species,
		FromStage: fromStage,
		ToStage:   toStage,
		StageName: stageName,
		Level:     sp.Level,
		At:        now.UTC(),
	}
	if p.Achievements == nil {
		p.Achievements = make(map[string]time.Time)
	}
	for _, ach := range AllAchievements() {
		if ach.ID != "first_evolution" && ach.ID != "apex_form" {
			continue
		}
		if _, already := p.Achievements[ach.ID]; already {
			continue
		}
		if achievementSatisfied(ach.ID, p, false, now) {
			p.Achievements[ach.ID] = now.UTC()
			p.LastAchievement = &NoticeEvent{
				Kind:     "achievement",
				ID:       ach.ID,
				Title:    ach.Title,
				RewardXP: ach.RewardXP,
				At:       now.UTC(),
			}
			if ach.RewardXP > 0 {
				ApplyXP(p, sp, ach.RewardXP, theme, now)
			}
		}
	}
	p.UpdatedAt = now.UTC()
	return fromStage, toStage, stageName, nil
}

// EvaluateTradeAchievements checks and awards trade-related and collection
// achievements (first_trade, chroma_spark, trio_collector) after a signed trade.
func EvaluateTradeAchievements(p *Profile, sp *SpeciesProgress, theme *sprite.Theme, now time.Time) []AchievementDef {
	if p == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if p.Achievements == nil {
		p.Achievements = make(map[string]time.Time)
	}
	var unlocked []AchievementDef
	for _, ach := range AllAchievements() {
		if ach.ID != "first_trade" && ach.ID != "chroma_spark" && ach.ID != "trio_collector" {
			continue
		}
		if _, already := p.Achievements[ach.ID]; already {
			continue
		}
		if achievementSatisfied(ach.ID, p, false, now) {
			p.Achievements[ach.ID] = now.UTC()
			unlocked = append(unlocked, ach)
			p.LastAchievement = &NoticeEvent{
				Kind:     "achievement",
				ID:       ach.ID,
				Title:    ach.Title,
				RewardXP: ach.RewardXP,
				At:       now.UTC(),
			}
			if ach.RewardXP > 0 && sp != nil {
				ApplyXP(p, sp, ach.RewardXP, theme, now)
			}
		}
	}
	return unlocked
}

func stageDisplayLabel(theme *sprite.Theme, stage int) string {
	stageName := fmt.Sprintf("Stage %d", stage)
	if theme != nil {
		if st := theme.StageFor(stage); st != nil {
			if st.Title != "" && st.Name != "" {
				stageName = fmt.Sprintf("%s (%s)", st.Title, st.Name)
			} else if st.Name != "" {
				stageName = st.Name
			}
		}
	}
	return stageName
}

func pruneSessionEdges(edges map[string]*SessionEdge, maxKeep int) {
	if len(edges) <= maxKeep {
		return
	}
	type pair struct {
		key string
		ts  time.Time
	}
	list := make([]pair, 0, len(edges))
	for k, v := range edges {
		var ts time.Time
		if v != nil {
			ts = v.UpdatedAt
		}
		list = append(list, pair{key: k, ts: ts})
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].ts.After(list[j].ts)
	})
	for i := maxKeep; i < len(list); i++ {
		delete(edges, list[i].key)
	}
}

// LoadProfile reads a Profile from path, returning a clean default Profile when
// the file does not exist yet or is malformed.
func LoadProfile(path string) (*Profile, error) {
	if strings.TrimSpace(path) == "" {
		return NewProfile(), nil
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return NewProfile(), nil
		}
		return NewProfile(), err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, MaxProfileBytes+1))
	if err != nil {
		return NewProfile(), err
	}
	if len(data) > MaxProfileBytes {
		return NewProfile(), fmt.Errorf("profile exceeds %d bytes", MaxProfileBytes)
	}
	var p Profile
	if err := json.Unmarshal(data, &p); err != nil {
		return NewProfile(), fmt.Errorf("parse profile: %w", err)
	}
	normalizeLoadedProfile(&p)
	return &p, nil
}

func normalizeLoadedProfile(p *Profile) {
	if p.Version <= 0 {
		p.Version = ProfileVersion
	}
	p.ActiveSpecies = normalizeLegacySpeciesSlug(p.ActiveSpecies)
	if p.ActiveSpecies == "" {
		p.ActiveSpecies = sprite.DefaultThemeName
	}
	if p.Species == nil {
		p.Species = make(map[string]*SpeciesProgress)
	}
	if p.Achievements == nil {
		p.Achievements = make(map[string]time.Time)
	}
	if p.CLICounts == nil {
		p.CLICounts = make(map[string]int)
	}
	if p.SessionEdges == nil {
		p.SessionEdges = make(map[string]*SessionEdge)
	}
	for _, sp := range p.Species {
		if sp == nil || sp.Nickname == "" {
			continue
		}
		if clean, err := ValidateNickname(sp.Nickname); err == nil {
			sp.Nickname = clean
		} else {
			sp.Nickname = ""
		}
	}
	p.EnsureSpecies(p.ActiveSpecies)
}

// SetNickname validates and sets (or clears when empty) a custom nickname for species.
func (p *Profile) SetNickname(species, raw string) (string, error) {
	clean, err := ValidateNickname(raw)
	if err != nil {
		return "", err
	}
	sp := p.EnsureSpecies(species)
	sp.Nickname = clean
	return clean, nil
}

func normalizeLegacySpeciesSlug(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "monster":
		return "astra"
	case "fire":
		return "pyro"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

// MigrateLegacyProfileIfNeeded copies an existing ~/.cache/term-pet/profile.json
// to targetPath once (only when targetPath does not yet exist), mapping legacy
// species slugs ("monster"->"astra", "fire"->"pyro") and "everstone"->"locked".
func MigrateLegacyProfileIfNeeded(targetPath string) (bool, error) {
	if strings.TrimSpace(targetPath) == "" {
		return false, nil
	}
	if _, err := os.Stat(targetPath); err == nil {
		return false, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return false, nil
	}
	legacyPath := filepath.Join(home, ".cache", "term-pet", "profile.json")
	data, err := os.ReadFile(legacyPath)
	if err != nil || len(data) == 0 || len(data) > MaxProfileBytes {
		return false, nil
	}

	var raw struct {
		Profile
		LegacySpecies map[string]struct {
			SpeciesProgress
			Everstone bool `json:"everstone"`
		} `json:"species"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return false, nil
	}
	p := raw.Profile
	p.Species = make(map[string]*SpeciesProgress, len(raw.LegacySpecies))
	for k, v := range raw.LegacySpecies {
		slug := normalizeLegacySpeciesSlug(k)
		sp := v.SpeciesProgress
		sp.Species = slug
		if v.Everstone {
			sp.Locked = true
		}
		p.Species[slug] = &sp
	}
	normalizeLoadedProfile(&p)
	if err := SaveProfileAtomic(targetPath, &p); err != nil {
		return false, err
	}
	return true, nil
}

// SaveProfileAtomic persists p atomically with 0600 permissions so concurrent
// terminal watchers and the macOS overlay never observe partial JSON.
func SaveProfileAtomic(path string, p *Profile) error {
	if strings.TrimSpace(path) == "" || p == nil {
		return fmt.Errorf("invalid profile path or nil profile")
	}
	if p.Version <= 0 {
		p.Version = ProfileVersion
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create profile dir: %w", err)
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal profile: %w", err)
	}
	data = append(data, '\n')
	if len(data) > MaxProfileBytes {
		return fmt.Errorf("profile exceeds %d bytes (%d bytes); refusing to write unreadable profile", MaxProfileBytes, len(data))
	}

	tmp, err := os.CreateTemp(dir, ".profile-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp profile: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }

	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

// AcquireProfileLock acquires a cross-process advisory lockfile adjacent to
// profilePath (.<base>.lock, shared with the macOS app) so concurrent hooks,
// trades, CLI commands, and desktop preferences never clobber newer progress.
func AcquireProfileLock(profilePath string) (func(), error) {
	if strings.TrimSpace(profilePath) == "" {
		return func() {}, fmt.Errorf("profile path is empty")
	}
	dir := filepath.Dir(profilePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return func() {}, fmt.Errorf("create profile dir: %w", err)
	}
	lockPath := filepath.Join(dir, "."+filepath.Base(profilePath)+".lock")
	deadline := time.Now().Add(3 * time.Second)
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "pid=%d ts=%d\n", os.Getpid(), time.Now().Unix())
			_ = f.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !os.IsExist(err) {
			return func() {}, fmt.Errorf("acquire profile lock: %w", err)
		}
		if info, serr := os.Stat(lockPath); serr == nil && time.Since(info.ModTime()) > 30*time.Second {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return func() {}, fmt.Errorf("timed out waiting for profile lock %s", lockPath)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

// UpdateProfileAtomic serializes read-modify-write updates to profilePath across
// processes. If an existing profile file cannot be read or parsed (anything other
// than os.ErrNotExist), UpdateProfileAtomic aborts without overwriting the file.
func UpdateProfileAtomic(profilePath string, mutate func(p *Profile) (changed bool, err error)) (*Profile, error) {
	unlock, err := AcquireProfileLock(profilePath)
	if err != nil {
		return nil, err
	}
	defer unlock()

	prof, err := LoadProfile(profilePath)
	if err != nil {
		return nil, fmt.Errorf("load profile (preserving existing file): %w", err)
	}
	changed, err := mutate(prof)
	if err != nil {
		return nil, err
	}
	if changed {
		if err := SaveProfileAtomic(profilePath, prof); err != nil {
			return nil, err
		}
	}
	return prof, nil
}
