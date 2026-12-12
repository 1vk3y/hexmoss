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
	if cfg.Placement != "attached" || !cfg.TerminalOnly || !cfg.OcclusionSync || cfg.ITermAutomation || !cfg.AvoidText || cfg.ClickThrough {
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
	if partial.AvoidText != false || partial.Scale != "large" || !partial.TerminalOnly || !partial.OcclusionSync || partial.ITermAutomation {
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

	// Verify show_pill_on_hover defaults to true (hidden at rest, revealed on hover)
	// and can be toggled off via config.
	if !cfg.ShowPillOnHover {
		t.Fatalf("expected show_pill_on_hover default true, got false")
	}
	if err := reloaded.Set("show_pill_on_hover", "false"); err != nil || reloaded.ShowPillOnHover {
		t.Fatalf("Set show_pill_on_hover=false failed: %v %+v", err, reloaded)
	}
	if err := reloaded.Set("show_pill_on_hover", "true"); err != nil || !reloaded.ShowPillOnHover {
		t.Fatalf("Set show_pill_on_hover=true failed: %v %+v", err, reloaded)
	}

	// Verify iterm_automation defaults to false (zero AppleScript prompts out of the box)
	// and supports opt-in toggling + atomic persistence.
	if err := reloaded.Set("iterm_automation", "true"); err != nil || !reloaded.ITermAutomation {
		t.Fatalf("Set iterm_automation=true failed: %v %+v", err, reloaded)
	}
	if err := SaveAtomic(path, reloaded); err != nil {
		t.Fatalf("SaveAtomic iterm_automation: %v", err)
	}
	reloaded2, err := Load(path)
	if err != nil || !reloaded2.ITermAutomation {
		t.Fatalf("reloaded iterm_automation mismatch: err=%v cfg=%+v", err, reloaded2)
	}
	if got, err := reloaded2.Get("iterm_automation"); err != nil || got != "true" {
		t.Fatalf("Get(iterm_automation) = (%q, %v)", got, err)
	}
	if err := reloaded2.Set("iterm-automation", "off"); err != nil || reloaded2.ITermAutomation {
		t.Fatalf("Set iterm-automation=off failed: %v %+v", err, reloaded2)
	}
}
