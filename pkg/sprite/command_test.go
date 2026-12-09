package sprite

import (
	"strings"
	"testing"
)

func TestExecuteBuddyCommandsLifecycle(t *testing.T) {
	eng := NewEngine(NewRegistry())

	// Non-buddy command is ignored.
	if res := ExecuteCommand(eng, "/help"); res.Handled {
		t.Fatalf("non-buddy command should not be handled")
	}

	// Default is disabled.
	if eng.Enabled() {
		t.Fatalf("engine must start disabled by default")
	}

	// `/buddy` enables with default theme "astra".
	res := ExecuteCommand(eng, "/buddy")
	if !res.Handled || res.Action != ActionEnable || !eng.Enabled() {
		t.Fatalf("unexpected /buddy result: %+v, enabled=%v", res, eng.Enabled())
	}
	if eng.ActiveThemeName() != DefaultThemeName {
		t.Fatalf("ActiveThemeName = %q, want %q", eng.ActiveThemeName(), DefaultThemeName)
	}

	// `/buddy pyro` switches theme.
	res = ExecuteCommand(eng, "/buddy pyro")
	if res.Action != ActionSwitch || eng.ActiveThemeName() != "pyro" || !eng.Enabled() {
		t.Fatalf("unexpected /buddy pyro result: %+v, theme=%q", res, eng.ActiveThemeName())
	}

	// `/buddy off` disables while remembering last theme.
	res = ExecuteCommand(eng, "/buddy off")
	if res.Action != ActionDisable || eng.Enabled() {
		t.Fatalf("unexpected /buddy off result: %+v, enabled=%v", res, eng.Enabled())
	}

	// `/buddy` re-enables with remembered theme "pyro".
	res = ExecuteCommand(eng, "/buddy")
	if res.Action != ActionEnable || !eng.Enabled() || eng.ActiveThemeName() != "pyro" {
		t.Fatalf("expected /buddy to restore fire, got %+v theme=%q", res, eng.ActiveThemeName())
	}

	// `/buddy list` lists built-in themes and marks active theme with '*'.
	res = ExecuteCommand(eng, "/buddy list")
	if res.Action != ActionList {
		t.Fatalf("expected ActionList, got %q", res.Action)
	}
	for _, name := range []string{"astra", "pyro"} {
		if !strings.Contains(res.Message, name) {
			t.Fatalf("/buddy list missing theme %q:\n%s", name, res.Message)
		}
	}
	if !strings.Contains(res.Message, "* pyro") {
		t.Fatalf("/buddy list should mark active theme pyro with '*':\n%s", res.Message)
	}

	// `/buddy demo` toggles carousel on and off.
	res = ExecuteCommand(eng, "/buddy demo")
	if res.Action != ActionDemoStart || !eng.DemoMode() || !eng.Enabled() {
		t.Fatalf("expected demo start, got %+v", res)
	}
	res = ExecuteCommand(eng, "/buddy demo")
	if res.Action != ActionDemoStop || eng.DemoMode() {
		t.Fatalf("expected demo stop, got %+v", res)
	}
	if eng.ActiveThemeName() != "pyro" {
		t.Fatalf("stopping demo should restore prior theme fire, got %q", eng.ActiveThemeName())
	}
}

func TestFuzzySpellingSuggestionsOnTypos(t *testing.T) {
	reg := NewRegistry()
	// Also register a custom theme to prove suggestions include custom themes.
	err := reg.Register(&Theme{
		ThemeMetadata: ThemeMetadata{
			Name:        "mug",
			DisplayName: "Steaming Mug",
			Width:       10,
			Height:      2,
			Source:      SourceCustom,
		},
		States: map[BuddyState]StateAnimation{
			StateIdle: {FPS: 2, Frames: []Frame{{Lines: []string{"( )", "[_]"}}}},
		},
	})
	if err != nil {
		t.Fatalf("register custom mug: %v", err)
	}
	eng := NewEngine(reg)

	cases := []struct {
		typo string
		want string
	}{
		{"pyor", "pyro"},
		{"astr", "astra"},
		{"asta", "astra"},
		{"pyr", "pyro"},
		{"mugg", "mug"},
	}

	for _, tc := range cases {
		t.Run(tc.typo, func(t *testing.T) {
			res := ExecuteCommand(eng, "/buddy "+tc.typo)
			if res.Action != ActionError || res.Err == nil {
				t.Fatalf("expected error for typo %q, got %+v", tc.typo, res)
			}
			if len(res.Suggestions) == 0 || res.Suggestions[0] != tc.want {
				t.Fatalf("typo %q suggestions = %v, want top suggestion %q", tc.typo, res.Suggestions, tc.want)
			}
			if !strings.Contains(res.Message, `Did you mean "`+tc.want+`"`) {
				t.Fatalf("unexpected message for typo %q: %s", tc.typo, res.Message)
			}
			if !strings.Contains(res.Message, "~/.gemini/antigravity-cli/buddies/") ||
				!strings.Contains(res.Message, "~/.config/agy/buddies/") {
				t.Fatalf("message should hint both custom dirs: %s", res.Message)
			}
		})
	}

	// Totally unrelated input must NOT produce bogus suggestions and must NOT enable Buddy.
	unrelated := ExecuteCommand(eng, "/buddy zzzzzzzzz")
	if unrelated.Action != ActionError || len(unrelated.Suggestions) != 0 {
		t.Fatalf("expected no suggestions for unrelated query, got %+v", unrelated)
	}
	if strings.Contains(unrelated.Message, "Did you mean") {
		t.Fatalf("unrelated query should not contain 'Did you mean': %s", unrelated.Message)
	}
	if eng.Enabled() {
		t.Fatalf("unknown theme must not enable Terminal Buddy")
	}
}

func TestParseBuddyFlag(t *testing.T) {
	theme, ok, rem, err := ParseBuddyFlag([]string{"--model", "gemini", "--buddy", "pyro", "--verbose"})
	if err != nil || !ok || theme != "pyro" {
		t.Fatalf("ParseBuddyFlag split form = (%q, %v, %v, %v)", theme, ok, rem, err)
	}
	if len(rem) != 3 || rem[0] != "--model" || rem[1] != "gemini" || rem[2] != "--verbose" {
		t.Fatalf("unexpected remaining args: %v", rem)
	}

	theme, ok, rem, err = ParseBuddyFlag([]string{"--buddy=astra", "prompt"})
	if err != nil || !ok || theme != "astra" || len(rem) != 1 || rem[0] != "prompt" {
		t.Fatalf("ParseBuddyFlag equals form = (%q, %v, %v, %v)", theme, ok, rem, err)
	}

	if _, _, _, err := ParseBuddyFlag([]string{"--buddy"}); err == nil {
		t.Fatalf("expected error when --buddy has no argument")
	}
	if _, _, _, err := ParseBuddyFlag([]string{"--buddy="}); err == nil {
		t.Fatalf("expected error when --buddy= is empty")
	}

	// Verify IsBuddyCommand, ApplyStartupFlag, and LevenshteinDistance.
	if !IsBuddyCommand("  /buddy pyro ") || IsBuddyCommand("/statusline") || IsBuddyCommand("") {
		t.Fatalf("IsBuddyCommand gave unexpected results")
	}
	eng := NewEngine(NewRegistry())
	if res := ApplyStartupFlag(eng, "pyro"); !res.Handled || !eng.Enabled() || eng.ActiveThemeName() != "pyro" {
		t.Fatalf("ApplyStartupFlag(fire) = %+v, enabled=%v, theme=%q", res, eng.Enabled(), eng.ActiveThemeName())
	}
	if res := ApplyStartupFlag(eng, "off"); res.Action != ActionDisable || eng.Enabled() {
		t.Fatalf("ApplyStartupFlag(off) = %+v, enabled=%v", res, eng.Enabled())
	}
	if d := LevenshteinDistance("kitten", "sitting"); d != 3 {
		t.Fatalf("LevenshteinDistance(kitten, sitting) = %d, want 3", d)
	}
	if d := LevenshteinDistance("pyor", "pyro"); d != 2 {
		t.Fatalf("LevenshteinDistance(frie, fire) = %d, want 2", d)
	}
	if d := DamerauLevenshteinDistance("pyor", "pyro"); d != 1 {
		t.Fatalf("DamerauLevenshteinDistance(frie, fire) = %d, want 1", d)
	}
}
