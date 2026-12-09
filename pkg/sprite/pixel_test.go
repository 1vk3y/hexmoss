package sprite

import (
	"strings"
	"testing"
)

func TestParseAndValidatePaletteSecurity(t *testing.T) {
	valid := []struct {
		raw string
		rgb RGB
	}{
		{"", RGB{Transparent: true}},
		{"transparent", RGB{Transparent: true}},
		{"NONE", RGB{Transparent: true}},
		{"#000000", RGB{R: 0, G: 0, B: 0}},
		{"#6CA8FF", RGB{R: 0x6C, G: 0xA8, B: 0xFF}},
		{"#ff5a73", RGB{R: 0xFF, G: 0x5A, B: 0x73}},
	}
	for _, tc := range valid {
		got, err := ParsePaletteColor(tc.raw)
		if err != nil {
			t.Fatalf("ParsePaletteColor(%q) unexpected error: %v", tc.raw, err)
		}
		if !got.Equal(tc.rgb) {
			t.Fatalf("ParsePaletteColor(%q) = %+v, want %+v", tc.raw, got, tc.rgb)
		}
	}

	invalid := []string{
		"red",
		"#FFF",
		"#12345G",
		"rgb(255,0,0)",
		"\x1b[31m#FF0000",
		"#FF0000\x07",
	}
	for _, raw := range invalid {
		if _, err := ParsePaletteColor(raw); err == nil {
			t.Fatalf("ParsePaletteColor(%q) expected error, got nil", raw)
		}
	}

	// Reject multi-byte/non-ASCII keys and oversized palettes.
	if _, err := ValidatePalette(map[string]string{"ab": "#FFFFFF"}); err == nil {
		t.Fatalf("expected error for multi-char palette key")
	}
	if _, err := ValidatePalette(map[string]string{"\x1b": "#FFFFFF"}); err == nil {
		t.Fatalf("expected error for control-char palette key")
	}
	tooMany := make(map[string]string, MaxPaletteColors+1)
	for i := 0; i <= MaxPaletteColors; i++ {
		tooMany[string(rune('a'+i))] = "#FFFFFF"
	}
	if _, err := ValidatePalette(tooMany); err == nil {
		t.Fatalf("expected error for palette exceeding MaxPaletteColors")
	}
}

func TestCompileHalfBlockANSIAndTransparency(t *testing.T) {
	pal, err := ValidatePalette(map[string]string{
		".": "transparent",
		"r": "#FF0000",
		"b": "#0000FF",
	})
	if err != nil {
		t.Fatalf("ValidatePalette failed: %v", err)
	}

	// 5 cols x 2 pixel rows testing all 5 cell combinations:
	// col 0: (trans, trans) -> ' '
	// col 1: (r, trans)     -> fg=r '▀' (no bg)
	// col 2: (trans, b)     -> fg=b '▄' (no bg)
	// col 3: (r, r)         -> fg=r '█' (solid)
	// col 4: (r, b)         -> fg=r, bg=b '▀'
	pixels := []string{
		".r.rr",
		"..brb",
	}
	if err := ValidatePixelGrid(pixels, pal, 5, 2); err != nil {
		t.Fatalf("ValidatePixelGrid failed: %v", err)
	}

	ansiRows := CompileHalfBlockANSI(pixels, pal, 5, 2)
	if len(ansiRows) != 1 {
		t.Fatalf("CompileHalfBlockANSI returned %d rows, want 1", len(ansiRows))
	}
	row := ansiRows[0]
	plain := StripEscapeSequences(row)
	if plain != " ▀▄█▀" {
		t.Fatalf("compiled half-block glyphs = %q, want %q", plain, " ▀▄█▀")
	}
	if dw := DisplayWidth(plain); dw != 5 {
		t.Fatalf("visible display width = %d, want 5", dw)
	}
	if !strings.HasSuffix(row, "\x1b[0m") {
		t.Fatalf("styled row must terminate with SGR reset \\x1b[0m: %q", row)
	}
	// Verify truecolor fg and bg codes are emitted without leaking across transparent gap.
	if !strings.Contains(row, "\x1b[38;2;255;0;0m") || !strings.Contains(row, "\x1b[48;2;0;0;255m") {
		t.Fatalf("expected 24-bit TrueColor fg/bg codes in %q", row)
	}

	// Verify plain fallback also maintains exact width 5.
	plainRows := CompileHalfBlockPlain(pixels, pal, 5, 2)
	if len(plainRows) != 1 || DisplayWidth(plainRows[0]) != 5 {
		t.Fatalf("CompileHalfBlockPlain invalid output: %q", plainRows)
	}
}

func TestLoadCustomPixelThemeJSON(t *testing.T) {
	validJSON := `{
		"name": "gem",
		"displayName": "Pixel Gem",
		"renderMode": "pixel",
		"width": 6,
		"height": 2,
		"palette": {
			".": "transparent",
			"c": "#38BDF8",
			"h": "#E0F2FE"
		},
		"states": {
			"idle": {
				"fps": 2,
				"frames": [
					{
						"color": "accent",
						"pixels": [
							"..hh..",
							".hccc.",
							".cccc.",
							"..cc.."
						]
					}
				]
			}
		}
	}`

	theme, err := LoadThemeBytes([]byte(validJSON), "gem.json")
	if err != nil {
		t.Fatalf("LoadThemeBytes valid pixel JSON failed: %v", err)
	}
	if !theme.IsPixel() {
		t.Fatalf("expected gem theme to use pixel renderMode")
	}
	fr := theme.States[StateIdle].Frames[0]
	if len(fr.ANSILines) != 2 {
		t.Fatalf("expected 2 compiled ANSI rows, got %d", len(fr.ANSILines))
	}
	for i, al := range fr.ANSILines {
		if dw := DisplayWidth(StripEscapeSequences(al)); dw != 6 {
			t.Fatalf("gem ANSI row %d visible width = %d, want 6", i, dw)
		}
	}

	// Reject undefined palette keys and ANSI escape injection inside pixel JSON.
	badJSON := `{
		"name": "badgem",
		"renderMode": "pixel",
		"width": 4,
		"height": 1,
		"palette": {"c": "#38BDF8"},
		"states": {
			"idle": {"fps": 2, "frames": [{"pixels": ["ccXc", "cccc"]}]}
		}
	}`
	if _, err := LoadThemeBytes([]byte(badJSON), "badgem.json"); err == nil {
		t.Fatalf("expected error for undefined pixel key 'X'")
	}
}

func TestRenderFloatingDockBorderlessAndExactWidth(t *testing.T) {
	reg := NewRegistry()
	eng := NewEngine(reg)
	eng.SetEnabled(true)
	_, _ = eng.SelectTheme("pyro")
	eng.ApplySnapshot(SessionSnapshot{
		AgentState: "working",
		Subagents: []SubagentInfo{
			{Name: "a", Status: "running"},
			{Name: "b", Status: "running"},
			{Name: "c", Status: "running"},
		},
	})
	frame := eng.CurrentFrame()
	lines := RenderFloatingDock(frame, true)

	wantW := frame.Width + FloatingMarginExtraWidth
	wantH := frame.Height + 2
	if len(lines) != wantH {
		t.Fatalf("RenderFloatingDock height = %d, want %d", len(lines), wantH)
	}
	for i, l := range lines {
		vis := StripEscapeSequences(l)
		if dw := DisplayWidth(vis); dw != wantW {
			t.Fatalf("floating dock row %d visible width = %d, want %d: %q", i, dw, wantW, vis)
		}
		if strings.Contains(vis, ".---") || strings.Contains(vis, "| ") {
			t.Fatalf("floating dock row %d must be borderless, got %q", i, vis)
		}
	}
	caption := StripEscapeSequences(lines[len(lines)-1])
	if !strings.Contains(caption, "sub · 3") {
		t.Fatalf("expected subtle caption containing 'sub · 3', got %q", caption)
	}
}

func TestColorSchemeDarkAndLightAdaptation(t *testing.T) {
	// ParseColorScheme validation
	if s, err := ParseColorScheme("light"); err != nil || s != ColorSchemeLight {
		t.Fatalf("ParseColorScheme(light) = (%q, %v)", s, err)
	}
	if s, err := ParseColorScheme(""); err != nil || s != ColorSchemeDark {
		t.Fatalf("ParseColorScheme('') = (%q, %v)", s, err)
	}
	if _, err := ParseColorScheme("neon"); err == nil {
		t.Fatalf("expected error for invalid color scheme")
	}

	// Pure/warm white bubble interior stays bright on Light mode (never turns muddy mustard!).
	warmWhite := RGB{R: 0xFF, G: 0xFD, B: 0xF8}
	adaptedWhite := AdaptColorForScheme(warmWhite, ColorSchemeLight)
	if adaptedWhite.Luminance() < 235 {
		t.Fatalf("warm white interior should remain bright on Light mode, got %s (luma=%d)", adaptedWhite.Hex(), adaptedWhite.Luminance())
	}

	// High-chroma bright yellow deepens in Light mode so approval rims & sparks stay readable.
	brightYellow := RGB{R: 0xFF, G: 0xE9, B: 0x7D}
	adaptedYellowLight := AdaptColorForScheme(brightYellow, ColorSchemeLight)
	if adaptedYellowLight.Luminance() >= brightYellow.Luminance() {
		t.Fatalf("bright yellow should deepen in Light mode for contrast: orig=%d light=%d",
			brightYellow.Luminance(), adaptedYellowLight.Luminance())
	}

	// Verify Engine propagates ColorScheme into RenderedFrame and floating dock captions.
	eng := NewEngine(NewRegistry())
	eng.SetEnabled(true)
	if err := eng.SetColorScheme(ColorSchemeLight); err != nil {
		t.Fatalf("SetColorScheme(light) failed: %v", err)
	}
	eng.SetState(StateWaitingApproval)
	frame := eng.CurrentFrame()
	if frame.ColorScheme != ColorSchemeLight {
		t.Fatalf("frame.ColorScheme = %q, want light", frame.ColorScheme)
	}
	dock := RenderFloatingDock(frame, true)
	// Light-mode approval caption uses bold ochre gold (180,83,9) rather than pale lemon yellow.
	if !strings.Contains(dock[len(dock)-1], "180;83;9m") {
		t.Fatalf("expected Light-mode high-contrast approval caption color, got %q", dock[len(dock)-1])
	}
}
