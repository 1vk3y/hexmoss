package growth

import (
	"testing"
	"time"
)

func TestPersonalityNormalizationAndMetadata(t *testing.T) {
	cases := map[string]Personality{
		"calm":    PersonalityCalm,
		"安静":      PersonalityCalm,
		"driven":  PersonalityDriven,
		"进取":      PersonalityDriven,
		"playful": PersonalityPlayful,
		"调皮":      PersonalityPlayful,
		"feisty":  PersonalityFeisty,
		"暴躁":      PersonalityFeisty,
	}
	for raw, want := range cases {
		got, ok := NormalizePersonality(raw)
		if !ok || got != want {
			t.Fatalf("NormalizePersonality(%q) = (%q, %v), want (%q, true)", raw, got, ok, want)
		}
	}
	if _, ok := NormalizePersonality("invalid_trait"); ok {
		t.Fatalf("expected invalid personality to be rejected")
	}
	if len(AllPersonalities()) != 4 {
		t.Fatalf("expected 4 personalities, got %d", len(AllPersonalities()))
	}
}

func TestResolveHatchPersonalityByNutrients(t *testing.T) {
	t0 := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)

	if got := ResolveHatchPersonality(Nutrients{Swarm: 30}, "egg_pulse", t0, 50); got != PersonalityDriven {
		t.Fatalf("high swarm nutrient => %q, want driven", got)
	}
	if got := ResolveHatchPersonality(Nutrients{Grit: 25}, "egg_ember", t0, 50); got != PersonalityFeisty {
		t.Fatalf("high grit nutrient => %q, want feisty", got)
	}
	if got := ResolveHatchPersonality(Nutrients{Craft: 40}, "egg_ember", t0, 50); got != PersonalityPlayful {
		t.Fatalf("high craft nutrient => %q, want playful", got)
	}
	if got := ResolveHatchPersonality(Nutrients{Night: 35}, "egg_shadow", t0, 50); got != PersonalityCalm {
		t.Fatalf("high night nutrient => %q, want calm", got)
	}
}

func TestSetSpeciesPersonalityAndEnsureDefault(t *testing.T) {
	p := NewProfile()
	sp := p.EnsureSpecies("astra")
	if sp.EffectivePersonality() == "" {
		t.Fatalf("expected default personality to be initialized")
	}

	now := time.Date(2026, 12, 9, 22, 30, 0, 0, time.UTC)
	updated, pers, err := SetSpeciesPersonality(p, "astra", "feisty", now)
	if err != nil {
		t.Fatalf("SetSpeciesPersonality failed: %v", err)
	}
	if pers != PersonalityFeisty || updated.Personality != "feisty" {
		t.Fatalf("unexpected personality: %q / %q", pers, updated.Personality)
	}
	if _, _, err := SetSpeciesPersonality(p, "astra", "bogus", now); err == nil {
		t.Fatalf("expected error for invalid personality")
	}
}
