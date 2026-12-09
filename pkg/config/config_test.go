package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsPartialLoadSetAndAtomicSave(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	// Missing file returns recommended defaults.
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load missing file: %v", err)
	}
	if cfg.Placement != "attached" || !cfg.TerminalOnly || !cfg.OcclusionSync || !cfg.AvoidText || cfg.ClickThrough {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	// Partial JSON must preserve non-zero defaults for omitted boolean keys!
	if err := os.WriteFile(path, []byte(`{"avoid_text": false, "scale": "large"}`), 0600); err != nil {
		t.Fatalf("write partial: %v", err)
	}
	partial, err := Load(path)
	if err != nil {
		t.Fatalf("Load partial: %v", err)
	}
	if partial.AvoidText != false || partial.Scale != "large" || !partial.TerminalOnly || !partial.OcclusionSync {
		t.Fatalf("partial load clobbered defaults: %+v", partial)
	}

	// Flexible Set & hyphenated key normalization.
	if err := partial.Set("click-through", "on"); err != nil {
		t.Fatalf("Set click-through: %v", err)
	}
	if err := partial.Set("placement", "floating"); err != nil {
		t.Fatalf("Set placement: %v", err)
	}
	if err := partial.Set("placement", "bogus"); err == nil {
		t.Fatalf("expected error for invalid placement")
	}
	if err := partial.Set("unknown_key", "1"); err == nil {
		t.Fatalf("expected error for unknown key")
	}

	if err := SaveAtomic(path, partial); err != nil {
		t.Fatalf("SaveAtomic: %v", err)
	}
	reloaded, err := Load(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !reloaded.ClickThrough || reloaded.Placement != "floating" || reloaded.Scale != "large" {
		t.Fatalf("reloaded mismatch: %+v", reloaded)
	}
	if got, err := reloaded.Get("placement"); err != nil || got != "floating" {
		t.Fatalf("Get(placement) = (%q, %v)", got, err)
	}

	// Verify text_interaction <-> avoid_text synchronization.
	if err := reloaded.Set("text_interaction", "dodge"); err != nil || !reloaded.AvoidText || reloaded.TextInteraction != "dodge" {
		t.Fatalf("Set text_interaction=dodge failed: %v %+v", err, reloaded)
	}
	if err := reloaded.Set("text_interaction", "off"); err != nil || reloaded.AvoidText || reloaded.TextInteraction != "off" {
		t.Fatalf("Set text_interaction=off failed: %v %+v", err, reloaded)
	}
	if err := reloaded.Set("avoid_text", "true"); err != nil || !reloaded.AvoidText || reloaded.TextInteraction != "terrain" {
		t.Fatalf("Set avoid_text=true should restore terrain mode: %v %+v", err, reloaded)
	}

	// Verify show_pill_on_hover defaults to false and ignores legacy always_show_pill=true on load.
	if cfg.ShowPillOnHover {
		t.Fatalf("expected show_pill_on_hover default false, got true")
	}
	if err := reloaded.Set("show_pill_on_hover", "true"); err != nil || !reloaded.ShowPillOnHover {
		t.Fatalf("Set show_pill_on_hover=true failed: %v %+v", err, reloaded)
	}
	legacyPath := filepath.Join(dir, "legacy.json")
	if err := os.WriteFile(legacyPath, []byte(`{"always_show_pill": true}`), 0600); err != nil {
		t.Fatalf("write legacy: %v", err)
	}
	legacyCfg, err := Load(legacyPath)
	if err != nil {
		t.Fatalf("Load legacy: %v", err)
	}
	if legacyCfg.ShowPillOnHover {
		t.Fatalf("legacy always_show_pill=true should not force show_pill_on_hover=true")
	}

	// Verify show_nameplate defaults to true and can be toggled off via config.
	if !cfg.ShowNameplate || !legacyCfg.ShowNameplate {
		t.Fatalf("expected show_nameplate default true")
	}
	if err := reloaded.Set("show_nameplate", "false"); err != nil || reloaded.ShowNameplate {
		t.Fatalf("Set show_nameplate=false failed: %v %+v", err, reloaded)
	}
}
