package sprite

import (
	"path/filepath"
	"testing"
)

func TestAllBuiltinThemesStrictGridAndStates(t *testing.T) {
	expectedNames := []string{
		"astra", "pyro", "sylva", "lotus",
		"wisp", "bonsai", "arcglow", "bitcrab", "tideray", "luxprism", "glowcap",
		"egg_ember", "egg_pulse", "egg_shadow",
	}
	themes := BuiltinThemes()

	if len(themes) != len(expectedNames) {
		t.Fatalf("BuiltinThemes() returned %d themes, want %d", len(themes), len(expectedNames))
	}

	byName := make(map[string]*Theme, len(themes))
	for i, theme := range themes {
		if theme.Name != expectedNames[i] {
			t.Errorf("builtin theme[%d].Name = %q, want %q", i, theme.Name, expectedNames[i])
		}
		byName[theme.Name] = theme
	}

	allStates := AllStates()

	for _, name := range expectedNames {
		theme, ok := byName[name]
		if !ok {
			t.Fatalf("missing built-in theme %q", name)
		}
		t.Run(name, func(t *testing.T) {
			if err := ValidateTheme(theme); err != nil {
				t.Fatalf("ValidateTheme(%q) failed: %v", name, err)
			}
			norm, err := NormalizeTheme(theme)
			if err != nil {
				t.Fatalf("NormalizeTheme(%q) failed: %v", name, err)
			}
			if !theme.IsPixel() {
				t.Fatalf("built-in theme %q must use pixel renderMode, got %q", name, theme.EffectiveRenderMode())
			}
			if theme.Width < 1 || theme.Width > MaxBoxWidth || theme.Height < 1 || theme.Height > MaxBoxHeight {
				t.Fatalf("pixel theme %q dimensions = %dx%d out of bounds [1..%d]x[1..%d]",
					name, theme.Width, theme.Height, MaxBoxWidth, MaxBoxHeight)
			}
			if theme.Source != SourceBuiltin {
				t.Fatalf("theme %q source = %q, want %q", name, theme.Source, SourceBuiltin)
			}
			if theme.DisplayName == "" || theme.Description == "" {
				t.Fatalf("theme %q missing displayName or description", name)
			}

			for _, state := range allStates {
				anim, exists := norm.States[state]
				if !exists {
					t.Fatalf("theme %q missing state %q", name, state)
				}
				if len(anim.Frames) < 3 {
					t.Fatalf("theme %q state %q has %d frames, want >= 3 for lively multi-frame animation",
						name, state, len(anim.Frames))
				}
				if anim.FPS < MinFPS || anim.FPS > MaxFPS {
					t.Fatalf("theme %q state %q fps %d out of [%d, %d]",
						name, state, anim.FPS, MinFPS, MaxFPS)
				}

				for fi, frame := range anim.Frames {
					if !IsAllowedColor(frame.Color) {
						t.Fatalf("theme %q state %q frame %d color %q not allowed",
							name, state, fi, frame.Color)
					}
					if len(frame.Lines) != norm.Height {
						t.Fatalf("theme %q state %q frame %d has %d lines, want %d",
							name, state, fi, len(frame.Lines), norm.Height)
					}
					for li, line := range frame.Lines {
						if err := ValidateRawLine(line); err != nil {
							t.Fatalf("theme %q state %q frame %d line %d raw validation failed: %v",
								name, state, fi, li, err)
						}
						if dw := DisplayWidth(line); dw != norm.Width {
							t.Fatalf("theme %q state %q frame %d line %d DisplayWidth = %d, want %d: %q",
								name, state, fi, li, dw, norm.Width, line)
						}
					}
					if norm.IsPixel() {
						if len(frame.Pixels) != norm.Height*2 {
							t.Fatalf("pixel theme %q state %q frame %d has %d pixel rows, want %d",
								name, state, fi, len(frame.Pixels), norm.Height*2)
						}
						if len(frame.ANSILines) != norm.Height {
							t.Fatalf("pixel theme %q state %q frame %d has %d ANSI lines, want %d",
								name, state, fi, len(frame.ANSILines), norm.Height)
						}
						for li, al := range frame.ANSILines {
							vis := StripEscapeSequences(al)
							if dw := DisplayWidth(vis); dw != norm.Width {
								t.Fatalf("pixel theme %q state %q frame %d ANSI line %d visible width = %d, want %d",
									name, state, fi, li, dw, norm.Width)
							}
						}
					}
				}
			}
		})
	}
}

func TestExampleMugJSONLoadsCleanly(t *testing.T) {
	path := filepath.Join("..", "..", "examples", "packs", "mug.json")
	theme, err := LoadThemeFile(path)
	if err != nil {
		t.Fatalf("LoadThemeFile(%s) failed: %v", path, err)
	}
	if theme.Name != "mug" || theme.DisplayName != "Steaming Mug" {
		t.Fatalf("unexpected mug metadata: %+v", theme.Metadata())
	}
	if !theme.IsPixel() || theme.Width != 16 || theme.Height != 7 {
		t.Fatalf("unexpected mug metadata/dimensions: mode=%s %dx%d", theme.EffectiveRenderMode(), theme.Width, theme.Height)
	}
}

func TestEmbeddedSpeciesPacksEvolutionsAndAtlas(t *testing.T) {
	reg := NewRegistry()
	allStates := append(AllStates(), StateThinking, StateSleeping)

	starters := reg.Starters()
	if len(starters) != 3 {
		t.Fatalf("Starters() = %d, want 3", len(starters))
	}
	eggs := reg.Eggs()
	if len(eggs) != 3 {
		t.Fatalf("Eggs() = %d, want 3", len(eggs))
	}

	var totalDex int
	for _, th := range starters {
		name := th.Name
		if th.StageCount() != 3 {
			t.Fatalf("species %q StageCount = %d, want 3", name, th.StageCount())
		}
		if got := th.StageForLevel(1); got != 1 {
			t.Fatalf("%s Lv.1 stage = %d, want 1", name, got)
		}
		if got := th.StageForLevel(10); got != 2 {
			t.Fatalf("%s Lv.10 stage = %d, want 2", name, got)
		}
		if got := th.StageForLevel(25); got != 3 {
			t.Fatalf("%s Lv.25 stage = %d, want 3", name, got)
		}

		entries := th.AtlasEntries()
		if len(entries) != 3 {
			t.Fatalf("%s AtlasEntries = %d, want 3", name, len(entries))
		}
		totalDex += len(entries)

		eng := NewEngine(reg)
		eng.SetEnabled(true)
		if _, err := eng.SelectTheme(name); err != nil {
			t.Fatalf("SelectTheme(%q): %v", name, err)
		}
		for stage := 1; stage <= 3; stage++ {
			eng.SetStage(stage)
			for _, st := range allStates {
				eng.SetState(st)
				for _, scheme := range []ColorScheme{ColorSchemeDark, ColorSchemeLight} {
					_ = eng.SetColorScheme(scheme)
					rf := eng.CurrentFrame()
					if rf.Stage != stage || rf.StageName == "" {
						t.Fatalf("%s stage %d state %s bad stage metadata: %+v", name, stage, st, rf)
					}
					if len(rf.Pixels) != th.Height*2 || len(rf.ANSILines) != th.Height {
						t.Fatalf("%s stage %d state %s bad frame dims: pixels=%d ansi=%d (want %d/%d)", name, stage, st, len(rf.Pixels), len(rf.ANSILines), th.Height*2, th.Height)
					}
				}
			}
		}
	}
	if totalDex != 9 {
		t.Fatalf("total starter Atlas entries = %d, want 9", totalDex)
	}

	lotus, ok := reg.Get("lotus")
	if !ok {
		t.Fatalf("expected standalone aquatic species lotus (#010) in registry")
	}
	if lotus.Starter || lotus.DexNumber != 10 || lotus.LocomotionForStage(1) != "swimmer" || lotus.StageCount() != 1 {
		t.Fatalf("unexpected lotus metadata: starter=%v dex=%d loco=%s stages=%d",
			lotus.Starter, lotus.DexNumber, lotus.LocomotionForStage(1), lotus.StageCount())
	}
	if got := len(lotus.AtlasEntries()); got != 1 {
		t.Fatalf("lotus AtlasEntries = %d, want 1", got)
	}

	// Verify full Core Atlas coverage: all 11 species (#001..#025), all 5 habitats, all 8 elements!
	species := reg.ListSpecies()
	if len(species) != 11 {
		t.Fatalf("ListSpecies() = %d, want 11 core species", len(species))
	}
	seenDex := make(map[int]string)
	seenElements := make(map[string]bool)
	seenHabitats := make(map[string]bool)
	for _, sp := range species {
		seenElements[sp.Element] = true
		for _, entry := range sp.AtlasEntries() {
			if prev, dup := seenDex[entry.DexNumber]; dup {
				t.Fatalf("duplicate DexNumber #%03d between %q and %q", entry.DexNumber, prev, sp.Name)
			}
			seenDex[entry.DexNumber] = sp.Name
			seenHabitats[sp.LocomotionForStage(entry.Stage)] = true
		}
	}
	if len(seenDex) != 25 {
		t.Fatalf("total Core Atlas Dex entries = %d, want 25 (#001..#025)", len(seenDex))
	}
	for dex := 1; dex <= 25; dex++ {
		if _, ok := seenDex[dex]; !ok {
			t.Fatalf("missing DexNumber #%03d in Core Atlas", dex)
		}
	}
	for _, wantElem := range []string{"cosmic", "flame", "grass", "volt", "shadow", "cyber", "aqua", "light"} {
		if !seenElements[wantElem] {
			t.Fatalf("Core Atlas missing element %q", wantElem)
		}
	}
	for _, wantLoc := range []string{"walker", "flier", "swimmer", "phaser", "rooted"} {
		if !seenHabitats[wantLoc] {
			t.Fatalf("Core Atlas missing locomotion habitat %q", wantLoc)
		}
	}
}
