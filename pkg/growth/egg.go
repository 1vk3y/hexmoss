package growth

import (
	"fmt"
	"strings"
	"time"

	"github.com/1vk3y/hexmoss/pkg/sprite"
)

const (
	DefaultEggRequiredMinutes = 120 // 2 real hours minimum companion time
	DefaultEggRequiredHeat    = 100 // real AI coding collaboration heat
	DemoEggRequiredMinutes    = 1   // 1 minute for --fast demo mode
	DemoEggRequiredHeat       = 15
)

// ActiveEgg tracks a mystery egg currently incubating alongside the user's AI CLI.
// Hatching requires BOTH real wall-clock companion time AND real AI coding heat
// so scripts cannot instant-farm hatches and AFK idling alone cannot hatch it either.
type ActiveEgg struct {
	EggID           string    `json:"egg_id"`
	StartedAt       time.Time `json:"started_at"`
	RequiredMinutes int       `json:"required_minutes"`
	RequiredHeat    int       `json:"required_heat"`
	CurrentHeat     int       `json:"current_heat"`
	Nutrients       Nutrients `json:"nutrients"`
	Stage           int       `json:"stage"` // 1: warm, 2: wobbling/cracked, 3: radiant
	ReadyToHatch    bool      `json:"ready_to_hatch"`
}

// TimeProgress returns elapsed real minutes and 0..100 percent toward RequiredMinutes.
func (e *ActiveEgg) TimeProgress(now time.Time) (elapsedMin float64, pct int) {
	if e == nil {
		return 0, 0
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	req := e.RequiredMinutes
	if req <= 0 {
		req = DefaultEggRequiredMinutes
	}
	elapsed := now.Sub(e.StartedAt).Minutes()
	if elapsed < 0 {
		elapsed = 0
	}
	pct = int((elapsed * 100.0) / float64(req))
	if pct > 100 {
		pct = 100
	}
	return elapsed, pct
}

// HeatProgress returns 0..100 percent toward RequiredHeat.
func (e *ActiveEgg) HeatProgress() int {
	if e == nil {
		return 0
	}
	req := e.RequiredHeat
	if req <= 0 {
		req = DefaultEggRequiredHeat
	}
	pct := (e.CurrentHeat * 100) / req
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// OverallProgress returns the combined incubation progress (0..100), capped at 99%
// until BOTH time and AI heat meet 100%.
func (e *ActiveEgg) OverallProgress(now time.Time) int {
	if e == nil {
		return 0
	}
	_, tPct := e.TimeProgress(now)
	hPct := e.HeatProgress()
	if tPct >= 100 && hPct >= 100 {
		return 100
	}
	avg := (tPct + hPct) / 2
	if avg >= 100 {
		return 99
	}
	return avg
}

// SyncEggProgress refreshes Stage (1..3) and ReadyToHatch based on now and CurrentHeat.
// Returns true if Stage or ReadyToHatch changed.
func SyncEggProgress(e *ActiveEgg, now time.Time) bool {
	if e == nil {
		return false
	}
	_, tPct := e.TimeProgress(now)
	hPct := e.HeatProgress()
	ready := tPct >= 100 && hPct >= 100

	overall := e.OverallProgress(now)
	nextStage := 1
	switch {
	case ready || overall >= 85:
		nextStage = 3
	case overall >= 40:
		nextStage = 2
	default:
		nextStage = 1
	}

	changed := (e.Stage != nextStage) || (e.ReadyToHatch != ready)
	e.Stage = nextStage
	e.ReadyToHatch = ready
	return changed
}

// AdoptEgg starts incubating one of the candidate Mystery Egg packs (egg_pulse,
// egg_ember, egg_shadow) inside p.
func AdoptEgg(p *Profile, eggTheme *sprite.Theme, fastDemo bool, now time.Time) (*ActiveEgg, error) {
	if p == nil {
		return nil, fmt.Errorf("profile is nil")
	}
	if eggTheme == nil || !eggTheme.IsEgg() {
		return nil, fmt.Errorf("invalid mystery egg pack")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	reqMin := DefaultEggRequiredMinutes
	reqHeat := DefaultEggRequiredHeat
	if fastDemo {
		reqMin = DemoEggRequiredMinutes
		reqHeat = DemoEggRequiredHeat
	}
	egg := &ActiveEgg{
		EggID:           eggTheme.Name,
		StartedAt:       now.UTC(),
		RequiredMinutes: reqMin,
		RequiredHeat:    reqHeat,
		CurrentHeat:     0,
		Stage:           1,
		ReadyToHatch:    false,
	}
	p.ActiveEgg = egg
	p.Onboarded = true
	p.UpdatedAt = now.UTC()
	return egg, nil
}

// FeedActiveEgg adds AI collaboration heat and nutrients to p.ActiveEgg.
func FeedActiveEgg(p *Profile, heatDelta int, nutDelta Nutrients, now time.Time) bool {
	if p == nil || p.ActiveEgg == nil {
		return false
	}
	changed := false
	if heatDelta > 0 {
		p.ActiveEgg.CurrentHeat += heatDelta
		changed = true
	}
	if nutDelta.Total() > 0 {
		p.ActiveEgg.Nutrients.Add(nutDelta)
		changed = true
	}
	if SyncEggProgress(p.ActiveEgg, now) {
		changed = true
	}
	return changed
}

// HatchActiveEgg resolves and hatches p.ActiveEgg once both time and heat thresholds
// are met, choosing a creature influenced by the egg's pool + accumulated nutrients.
func HatchActiveEgg(p *Profile, reg *sprite.Registry, now time.Time) (*sprite.Theme, *SpeciesProgress, error) {
	if p == nil || p.ActiveEgg == nil {
		return nil, nil, fmt.Errorf("no mystery egg is currently incubating")
	}
	if reg == nil {
		reg = sprite.NewRegistry()
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}

	egg := p.ActiveEgg
	SyncEggProgress(egg, now)
	if !egg.ReadyToHatch {
		elapsed, tPct := egg.TimeProgress(now)
		hPct := egg.HeatProgress()
		return nil, nil, fmt.Errorf(
			"egg not ready yet: time %.0f/%d min (%d%%), heat %d/%d (%d%%)",
			elapsed, egg.RequiredMinutes, tPct, egg.CurrentHeat, egg.RequiredHeat, hPct,
		)
	}

	eggTheme, _ := reg.Get(egg.EggID)
	chosen := resolveEggOutcome(p, egg, eggTheme, reg)
	if chosen == nil {
		return nil, nil, fmt.Errorf("no hatchable species available in registry")
	}

	sp := p.EnsureSpecies(chosen.Name)
	if sp.AdoptedAt.IsZero() {
		sp.AdoptedAt = now.UTC()
	}
	if sp.HatchedFrom == "" {
		sp.HatchedFrom = egg.EggID
	}
	sp.Personality = string(ResolveHatchPersonality(egg.Nutrients, egg.EggID, egg.StartedAt, egg.CurrentHeat))
	if chosen.Creator != nil {
		if sp.CreatorHandle == "" {
			sp.CreatorHandle = chosen.Creator.Handle
		}
		if sp.CreatorTag == "" {
			sp.CreatorTag = chosen.Creator.Tag
		}
	}
	if chosen.GenomeHash != "" && sp.GenomeHash == "" {
		sp.GenomeHash = chosen.GenomeHash
	}
	// Transfer incubation nutrients as birth nourishment!
	sp.Nutrients.Add(egg.Nutrients)
	p.ActiveSpecies = chosen.Name
	p.ActiveEgg = nil
	p.TotalHatched++
	p.Onboarded = true

	stageLabel := chosen.DisplayName
	if st := chosen.StageFor(sp.EffectiveDisplayStage()); st != nil {
		if st.Title != "" && st.Name != "" {
			stageLabel = fmt.Sprintf("%s (%s)", st.Title, st.Name)
		} else if st.Name != "" {
			stageLabel = st.Name
		}
	}
	p.LastHatch = &NoticeEvent{
		Kind:      "hatch",
		Species:   chosen.Name,
		ToStage:   sp.Stage,
		StageName: stageLabel,
		Level:     sp.Level,
		ID:        egg.EggID,
		At:        now.UTC(),
	}

	// Grant hatch achievements immediately if newly satisfied.
	for _, ach := range AllAchievements() {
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
				ApplyXP(p, sp, ach.RewardXP, chosen, now)
			}
		}
	}

	p.UpdatedAt = now.UTC()
	return chosen, sp, nil
}

// resolveEggOutcome selects a species from eggTheme.EggPool (falling back to all
// registered species) weighted by dominant incubation nutrient & discovery bonus
// so hatching feels responsive to how the user coded during incubation.
func resolveEggOutcome(p *Profile, egg *ActiveEgg, eggTheme *sprite.Theme, reg *sprite.Registry) *sprite.Theme {
	var pool []*sprite.Theme
	seen := make(map[string]bool)
	if eggTheme != nil {
		for _, slug := range eggTheme.EggPool {
			if th, ok := reg.Get(slug); ok && !th.IsEgg() && !seen[th.Name] {
				pool = append(pool, th)
				seen[th.Name] = true
			}
		}
	}
	// Include locally registered community/forged species packs in the hatch pool
	// so Mystery Eggs can discover original creator-tagged creatures!
	for _, th := range reg.ListSpecies() {
		if th.Source == sprite.SourceCustom && !th.IsEgg() && !seen[th.Name] {
			pool = append(pool, th)
			seen[th.Name] = true
		}
	}
	if len(pool) == 0 {
		pool = reg.ListSpecies()
	}
	if len(pool) == 0 {
		return nil
	}

	domNutrient, _ := egg.Nutrients.Dominant()
	preferredElement := elementForNutrient(domNutrient, egg.EggID)

	bestScore := -1
	var best *sprite.Theme
	for idx, candidate := range pool {
		score := 0
		// 1. Egg's primary pool order gives base flavor weight.
		if idx == 0 {
			score += 30
		} else if idx == 1 {
			score += 15
		}
		// 2. Dominant nutrient during incubation strongly steers element!
		if strings.EqualFold(candidate.Element, preferredElement) {
			score += 45
		}
		// 3. Discovery bonus: favor species the user hasn't leveled/adopted yet!
		if sp, exists := p.Species[candidate.Name]; !exists || (sp.TotalXP == 0 && sp.AdoptedAt.IsZero()) {
			score += 35
		}
		// 4. Deterministic subtle tie-breaker from incubation heat & start timestamp.
		score += int((egg.StartedAt.Unix() + int64(egg.CurrentHeat) + int64(idx)*7) % 11)
		if score > bestScore {
			bestScore = score
			best = candidate
		}
	}
	return best
}

func elementForNutrient(nutrient, eggID string) string {
	switch strings.ToLower(strings.TrimSpace(nutrient)) {
	case "compute", "swarm":
		return "cosmic"
	case "craft", "grit":
		return "flame"
	case "night":
		return "grass"
	default:
		switch eggID {
		case "egg_ember":
			return "flame"
		case "egg_shadow":
			return "grass"
		default:
			return "cosmic"
		}
	}
}
