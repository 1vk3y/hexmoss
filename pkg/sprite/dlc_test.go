package sprite

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSampleDLCDir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "packs"), 0755); err != nil {
		t.Fatalf("mkdir packs: %v", err)
	}

	// Minimal valid 22x16 pixel species pack
	row := strings.Repeat(".", 22)
	bodyRow := "......oooooooooo......"
	grid := make([]string, 16)
	for i := range grid {
		if i >= 4 && i <= 11 {
			grid[i] = bodyRow
		} else {
			grid[i] = row
		}
	}
	pack := map[string]interface{}{
		"name":        "amber_mantis",
		"displayName": "琥珀螳螂 (AmberMantis)",
		"description": "A sleek cyber-amber micro-mantis.",
		"kind":        "species",
		"element":     "grass",
		"locomotion":  "walker",
		"renderMode":  "pixel",
		"width":       22,
		"height":      8,
		"palette": map[string]string{
			".": "transparent",
			"o": "#1A2E24",
		},
		"states": map[string]interface{}{
			"idle": map[string]interface{}{
				"fps": 2,
				"frames": []map[string]interface{}{
					{"color": "accent", "pixels": grid},
					{"color": "accent", "pixels": grid},
					{"color": "accent", "pixels": grid},
				},
			},
		},
	}
	pBytes, _ := json.MarshalIndent(pack, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "packs", "001-amber-mantis.json"), pBytes, 0644); err != nil {
		t.Fatalf("write species pack: %v", err)
	}

	manifest := DLCManifest{
		ID:           "insect_micro",
		Name:         "Cyber Insect Almanac",
		TitleZH:      "赛博微虫志",
		TitleEN:      "Cyber Insect Almanac",
		Version:      "1.0.0",
		Description:  "Original micro-insect companions with metamorphosis ranks.",
		Author:       "nyxo",
		SpeciesFiles: []string{"packs/001-amber-mantis.json"},
		ProgressionTheme: &ProgressionTheme{
			ID:          "metamorphosis",
			DisplayName: "羽化谱系 / Metamorphosis",
			NutrientLabels: map[string]string{
				"compute": "脉动 / Pulse",
				"craft":   "甲壳 / Chitin",
			},
			Tiers: []ProgressionTier{
				{MinLevel: 1, LabelZH: "若虫期", LabelEN: "Nymph"},
				{MinLevel: 10, LabelZH: "蜕壳期", LabelEN: "Molt"},
				{MinLevel: 25, LabelZH: "羽化期", LabelEN: "Imago"},
			},
		},
	}
	mBytes, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, DLCManifestFilename), mBytes, 0644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
}

func TestDLCPackageInstallLoadAndProgressionTheme(t *testing.T) {
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "src-dlc")
	writeSampleDLCDir(t, srcDir)

	zipPath := filepath.Join(tmp, "insect_micro.nyxodlc.zip")
	if m, err := PackageDLCDirToZip(srcDir, zipPath); err != nil || m.ID != "insect_micro" {
		t.Fatalf("PackageDLCDirToZip failed: m=%+v err=%v", m, err)
	}

	dlcRoot := filepath.Join(tmp, "installed-dlc")
	inst, err := InstallDLCBundle(zipPath, dlcRoot)
	if err != nil {
		t.Fatalf("InstallDLCBundle failed: %v", err)
	}
	if inst.Manifest.ID != "insect_micro" || len(inst.Species) != 1 || inst.Species[0] != "amber_mantis" {
		t.Fatalf("unexpected installed DLC: %+v", inst)
	}

	// Register into Registry and verify species + progression theme resolution!
	reg := NewRegistry()
	dlcs, warns := LoadDLCsIntoRegistry(reg, dlcRoot, nil)
	if len(warns) != 0 || len(dlcs) != 1 {
		t.Fatalf("LoadDLCsIntoRegistry: dlcs=%d warns=%v", len(dlcs), warns)
	}
	sp, ok := reg.Get("amber_mantis")
	if !ok || sp.DLCPack != "insect_micro" {
		t.Fatalf("expected amber_mantis tagged with DLCPack=insect_micro, got ok=%v sp=%+v", ok, sp)
	}

	// Progression theme auto-resolves for DLC species, nil for Core Atlas species!
	pt := reg.ResolveProgressionTheme("auto", sp)
	if pt == nil || pt.FormatLevelBadge(12, "zh") != "Lv.12 · 蜕壳期 (Molt)" {
		t.Fatalf("unexpected auto progression badge: %+v", pt)
	}
	if got := pt.NutrientLabel("compute", "算力"); got != "脉动 / Pulse" {
		t.Fatalf("unexpected nutrient label: %q", got)
	}
	astra, _ := reg.Get("astra")
	if ptCore := reg.ResolveProgressionTheme("auto", astra); ptCore != nil {
		t.Fatalf("core species should not inherit DLC progression theme in auto mode, got %+v", ptCore)
	}
	if ptForced := reg.ResolveProgressionTheme("insect_micro", astra); ptForced == nil || ptForced.FormatLevelBadge(25, "en") != "Lv.25 · Imago" {
		t.Fatalf("explicit progression_theme override failed: %+v", ptForced)
	}

	// Disabled DLC must be discoverable yet excluded from active Registry.
	reg2 := NewRegistry()
	dlcs2, _ := LoadDLCsIntoRegistry(reg2, dlcRoot, []string{"insect_micro"})
	if len(dlcs2) != 1 || dlcs2[0].Enabled {
		t.Fatalf("expected disabled DLC entry, got %+v", dlcs2)
	}
	if reg2.Has("amber_mantis") {
		t.Fatalf("disabled DLC species must not register into active Registry")
	}

	if err := RemoveDLC(dlcRoot, "insect_micro"); err != nil {
		t.Fatalf("RemoveDLC failed: %v", err)
	}
	if remaining, _ := DiscoverDLCs(dlcRoot, nil); len(remaining) != 0 {
		t.Fatalf("expected 0 DLCs after remove, got %d", len(remaining))
	}
}

func TestDLCInstallBlocksZipSlipAndExecutables(t *testing.T) {
	tmp := t.TempDir()
	dlcRoot := filepath.Join(tmp, "dlc")

	// 1. Zip Slip path traversal attempt
	slipZip := filepath.Join(tmp, "evil_slip.nyxodlc.zip")
	f, _ := os.Create(slipZip)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("../escape.json")
	_, _ = w.Write([]byte(`{}`))
	_ = zw.Close()
	_ = f.Close()
	if _, err := InstallDLCBundle(slipZip, dlcRoot); err == nil || !strings.Contains(strings.ToLower(err.Error()), "zip-slip") {
		t.Fatalf("expected zip-slip rejection, got err=%v", err)
	}

	// 2. Disallowed shell script executable inside archive
	scriptZip := filepath.Join(tmp, "evil_exec.nyxodlc.zip")
	f2, _ := os.Create(scriptZip)
	zw2 := zip.NewWriter(f2)
	w2, _ := zw2.Create("install.sh")
	_, _ = w2.Write([]byte("#!/bin/sh\necho pwned\n"))
	_ = zw2.Close()
	_ = f2.Close()
	if _, err := InstallDLCBundle(scriptZip, dlcRoot); err == nil || !strings.Contains(strings.ToLower(err.Error()), "disallowed file type") {
		t.Fatalf("expected executable file rejection, got err=%v", err)
	}
}

func TestShippedInsectMicroSampleDLC(t *testing.T) {
	sampleDir := filepath.Join("..", "..", "examples", "dlc", "insect_micro")
	if _, err := os.Stat(filepath.Join(sampleDir, DLCManifestFilename)); err != nil {
		t.Fatalf("missing shipped sample DLC manifest at %s: %v", sampleDir, err)
	}
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "insect_micro.nyxodlc.zip")
	manifest, err := PackageDLCDirToZip(sampleDir, zipPath)
	if err != nil {
		t.Fatalf("PackageDLCDirToZip(insect_micro) failed: %v", err)
	}
	if manifest.ID != "insect_micro" || manifest.ProgressionTheme == nil {
		t.Fatalf("unexpected sample DLC manifest: %+v", manifest)
	}
	dlcRoot := filepath.Join(tmp, "dlc")
	inst, err := InstallDLCBundle(zipPath, dlcRoot)
	if err != nil {
		t.Fatalf("InstallDLCBundle(insect_micro) failed: %v", err)
	}
	if len(inst.Species) != 2 {
		t.Fatalf("expected 2 species in insect_micro, got %v", inst.Species)
	}
	reg := NewRegistry()
	_, warns := LoadDLCsIntoRegistry(reg, dlcRoot, nil)
	if len(warns) > 0 {
		t.Fatalf("unexpected warnings loading insect_micro: %v", warns)
	}
	mantis, ok := reg.Get("prism_mantis")
	if !ok || mantis.StageCount() != 2 || mantis.DLCPack != "insect_micro" {
		t.Fatalf("unexpected prism_mantis theme: ok=%v theme=%+v", ok, mantis)
	}
	scarab, ok := reg.Get("neon_scarab")
	if !ok || scarab.StageCount() != 2 || scarab.DLCPack != "insect_micro" {
		t.Fatalf("unexpected neon_scarab theme: ok=%v theme=%+v", ok, scarab)
	}
	pt := reg.ResolveProgressionTheme("auto", mantis)
	if got := pt.FormatLevelBadge(12, "zh"); !strings.Contains(got, "蜕壳期") {
		t.Fatalf("FormatLevelBadge(12, zh) = %q, want 蜕壳期", got)
	}
}
