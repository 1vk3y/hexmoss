package sprite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempJSON(t *testing.T, dir, filename, content string) string {
	t.Helper()
	p := filepath.Join(dir, filename)
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", p, err)
	}
	return p
}

func TestDefaultCustomDirsOrder(t *testing.T) {
	dirs := DefaultCustomDirs()
	if len(dirs) != 2 {
		t.Fatalf("DefaultCustomDirs() returned %d dirs, want 2: %v", len(dirs), dirs)
	}
	if !strings.HasSuffix(dirs[0], filepath.Join(".gemini", "antigravity-cli", "buddies")) {
		t.Fatalf("dirs[0] = %q, expected ~/.gemini/antigravity-cli/buddies", dirs[0])
	}
	if !strings.HasSuffix(dirs[1], filepath.Join(".config", "agy", "buddies")) {
		t.Fatalf("dirs[1] = %q, expected ~/.config/agy/buddies", dirs[1])
	}
}

func TestLoadThemeBytesValidationRejections(t *testing.T) {
	tests := []struct {
		name string
		json string
	}{
		{
			name: "malformed JSON",
			json: `{"name": "bad",`,
		},
		{
			name: "ANSI CSI injection in line",
			json: `{
				"name": "evil",
				"displayName": "Evil",
				"width": 10,
				"height": 2,
				"states": {
					"idle": {"fps": 2, "frames": [{"color": "muted", "lines": ["\u001b[31mhi\u001b[0m", "ok"]}]}
				}
			}`,
		},
		{
			name: "OSC injection in line",
			json: `{
				"name": "evil_osc",
				"width": 10,
				"height": 1,
				"states": {
					"idle": {"fps": 2, "frames": [{"lines": ["\u001b]0;title\u0007"]}]}
				}
			}`,
		},
		{
			name: "bidi override in line",
			json: `{
				"name": "evil_bidi",
				"width": 10,
				"height": 1,
				"states": {
					"idle": {"fps": 2, "frames": [{"lines": ["abc\u202edef"]}]}
				}
			}`,
		},
		{
			name: "oversized width > MaxBoxWidth",
			json: `{
				"name": "wide",
				"width": 33,
				"height": 2,
				"states": {
					"idle": {"fps": 2, "frames": [{"lines": ["ok"]}]}
				}
			}`,
		},
		{
			name: "oversized height > MaxBoxHeight",
			json: `{
				"name": "tall",
				"width": 10,
				"height": 17,
				"states": {
					"idle": {"fps": 2, "frames": [{"lines": ["ok"]}]}
				}
			}`,
		},
		{
			name: "CJK wide-char line overflow exceeding declared width",
			json: `{
				"name": "cjk_overflow",
				"width": 8,
				"height": 1,
				"states": {
					"idle": {"fps": 2, "frames": [{"lines": ["中文测试超"]}]}
				}
			}`,
		},
		{
			name: "disallowed raw ANSI color token",
			json: `{
				"name": "badcolor",
				"width": 8,
				"height": 1,
				"states": {
					"idle": {"fps": 2, "frames": [{"color": "\u001b[31m", "lines": ["ok"]}]}
				}
			}`,
		},
		{
			name: "missing idle state",
			json: `{
				"name": "noidle",
				"width": 8,
				"height": 1,
				"states": {
					"working": {"fps": 4, "frames": [{"lines": ["ok"]}]}
				}
			}`,
		},
		{
			name: "empty frames slice",
			json: `{
				"name": "emptyframes",
				"width": 8,
				"height": 1,
				"states": {
					"idle": {"fps": 2, "frames": []}
				}
			}`,
		},
		{
			name: "invalid theme name uppercase",
			json: `{
				"name": "BadName!",
				"width": 8,
				"height": 1,
				"states": {
					"idle": {"fps": 2, "frames": [{"lines": ["ok"]}]}
				}
			}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := LoadThemeBytes([]byte(tc.json), "test.json"); err == nil {
				t.Fatalf("LoadThemeBytes unexpectedly accepted %s", tc.name)
			}
		})
	}
}

func TestLoadThemeFileSizeLimit(t *testing.T) {
	dir := t.TempDir()
	oversized := strings.Repeat(" ", MaxThemeFileBytes+10)
	p := writeTempJSON(t, dir, "huge.json", oversized)
	if _, err := LoadThemeFile(p); err == nil {
		t.Fatalf("expected error for file > MaxThemeFileBytes (%d)", MaxThemeFileBytes)
	}
}

func TestLoadCustomThemesFromDirsPrecedenceAndFaultIsolation(t *testing.T) {
	highPrioDir := t.TempDir()
	lowPrioDir := t.TempDir()
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")

	// Low-priority dir has "cat" (v1), "star", and a broken JSON file.
	writeTempJSON(t, lowPrioDir, "cat.json", `{
		"name": "cat",
		"displayName": "Low Priority Cat",
		"width": 10,
		"height": 2,
		"states": {
			"idle": {"fps": 2, "frames": [{"color": "muted", "lines": [" /\\_/\\ ", "( o.o )"]}]}
		}
	}`)
	writeTempJSON(t, lowPrioDir, "star.json", `{
		"name": "star",
		"displayName": "Tiny Star",
		"width": 8,
		"height": 2,
		"states": {
			"idle": {"fps": 2, "frames": [{"color": "accent", "lines": ["  *  ", " *** "]}]}
		}
	}`)
	writeTempJSON(t, lowPrioDir, "broken.json", `{not valid json`)

	// High-priority dir overrides "cat" with v2 and has an ANSI-injected bad theme.
	writeTempJSON(t, highPrioDir, "cat.json", `{
		"name": "cat",
		"displayName": "High Priority Cat",
		"width": 10,
		"height": 2,
		"states": {
			"idle": {"fps": 3, "frames": [{"color": "accent", "lines": [" /\\_/\\ ", "( ^.^ )"]}]}
		}
	}`)
	writeTempJSON(t, highPrioDir, "evil.json", `{
		"name": "evil",
		"width": 10,
		"height": 1,
		"states": {
			"idle": {"fps": 2, "frames": [{"lines": ["\u001b[2Jboom"]}]}
		}
	}`)

	reg := NewRegistry()
	res := LoadCustomThemesIntoRegistry(reg, []string{highPrioDir, lowPrioDir, missingDir})

	if len(res.Loaded) != 2 {
		t.Fatalf("loaded %d custom themes, want 2 (cat, star)", len(res.Loaded))
	}
	if len(res.Warnings) != 2 {
		t.Fatalf("got %d warnings, want 2 (broken.json, evil.json): %+v", len(res.Warnings), res.Warnings)
	}

	cat, ok := reg.Get("cat")
	if !ok {
		t.Fatalf("cat theme not registered")
	}
	if cat.DisplayName != "High Priority Cat" {
		t.Fatalf("cat.DisplayName = %q, want High Priority Cat (higher precedence dir must win)", cat.DisplayName)
	}
	if cat.Source != SourceCustom {
		t.Fatalf("cat.Source = %q, want custom", cat.Source)
	}
	// Verify normalization padded lines to exact declared width 10.
	if gotW := DisplayWidth(cat.States[StateIdle].Frames[0].Lines[0]); gotW != 10 {
		t.Fatalf("normalized line width = %d, want 10", gotW)
	}

	if !reg.Has("star") {
		t.Fatalf("star theme should have loaded despite sibling broken.json")
	}
	for _, w := range res.Warnings {
		if w.String() == "" {
			t.Fatalf("LoadWarning.String() should not be empty")
		}
	}
	if meta := cat.Metadata(); meta.Name != "cat" || meta.Source != SourceCustom {
		t.Fatalf("unexpected cat.Metadata(): %+v", meta)
	}
	// Verify default FPS normalization when custom JSON omits fps (fps == 0).
	noFPS, err := LoadThemeBytes([]byte(`{
		"name": "nofps",
		"width": 6,
		"height": 1,
		"states": {
			"idle": {"frames": [{"lines": ["hi"]}]}
		}
	}`), "nofps.json")
	if err != nil {
		t.Fatalf("expected theme with omitted fps to normalize cleanly: %v", err)
	}
	if noFPS.States[StateIdle].FPS != DefaultFPSForState(StateIdle) {
		t.Fatalf("omitted fps normalized to %d, want %d", noFPS.States[StateIdle].FPS, DefaultFPSForState(StateIdle))
	}
}

func TestDefaultPackDirsRespectsXDGEnv(t *testing.T) {
	tmp := t.TempDir()
	customCfg := filepath.Join(tmp, "xdg-cfg")
	customCache := filepath.Join(tmp, "xdg-cache")
	t.Setenv("XDG_CONFIG_HOME", customCfg)
	t.Setenv("XDG_CACHE_HOME", customCache)

	dirs := DefaultPackDirs()
	wantCfg := filepath.Join(customCfg, "hexmoss", "packs")
	wantCache := filepath.Join(customCache, "hexmoss", "packs")
	if len(dirs) != 2 || dirs[0] != wantCfg || dirs[1] != wantCache {
		t.Fatalf("DefaultPackDirs() = %v, want [%s %s]", dirs, wantCfg, wantCache)
	}
}
