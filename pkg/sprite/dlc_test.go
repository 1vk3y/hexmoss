package sprite

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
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
		Author:       "hexmoss",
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

	zipPath := filepath.Join(tmp, "insect_micro.hexmossdlc.zip")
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
	slipZip := filepath.Join(tmp, "evil_slip.hexmossdlc.zip")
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
	scriptZip := filepath.Join(tmp, "evil_exec.hexmossdlc.zip")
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
	zipPath := filepath.Join(tmp, "insect_micro.hexmossdlc.zip")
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

func TestDLCPackSecurityVersionSymlinkAndNoTruncate(t *testing.T) {
	// 1. Unsafe version strings with path separators/traversal must fail validation.
	for _, bad := range []string{"../evil", "1.0/../../pwn", `1.0\bad`, "1.0\x1b[31m", " "} {
		if err := ValidateDLCVersion(bad); err == nil {
			t.Fatalf("expected ValidateDLCVersion(%q) to fail", bad)
		}
	}

	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "bad_src")
	if err := os.MkdirAll(filepath.Join(srcDir, "packs"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(srcDir, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	// Hidden .git/secret.json should be skipped on valid pack
	_ = os.WriteFile(filepath.Join(srcDir, ".git", "config.json"), []byte(`{"secret":true}`), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, DLCManifestFilename), []byte(`{"id":"safe_pack","name":"Safe","version":"1.0.0","species_files":["packs/bug.json"]}`), 0644)
	_ = os.WriteFile(filepath.Join(srcDir, "packs", "bug.json"), []byte(`{"name":"safe_bug","displayName":"SafeBug","element":"grass","renderMode":"pixel","width":4,"height":2,"palette":{".":"transparent","G":"#4CE0C5"},"states":{"idle":{"fps":2,"frames":[{"pixels":["....",".GG.",".GG.","...."]}]}}}`), 0644)

	// 2. Existing regular file must NOT be overwritten when overwrite=false
	victim := filepath.Join(tmp, "victim.txt")
	_ = os.WriteFile(victim, []byte("precious"), 0644)
	if _, err := PackageDLCDirToZipWithOptions(srcDir, victim, false); err == nil {
		t.Fatalf("expected overwrite=false to refuse overwriting existing file")
	}
	if got, _ := os.ReadFile(victim); string(got) != "precious" {
		t.Fatalf("existing file was modified/truncated: %q", string(got))
	}

	// 3. Symlink output target must NEVER be overwritten or truncated even with overwrite=true
	symOut := filepath.Join(tmp, "out-link.zip")
	if err := os.Symlink(victim, symOut); err != nil {
		t.Skip("symlink unavailable")
	}
	if _, err := PackageDLCDirToZipWithOptions(srcDir, symOut, true); err == nil {
		t.Fatalf("expected symlink destination to be rejected")
	}
	if got, _ := os.ReadFile(victim); string(got) != "precious" {
		t.Fatalf("symlink target was modified/truncated: %q", string(got))
	}

	// 4. Valid pack must skip hidden .git directory
	goodZip := filepath.Join(tmp, "good.hexmossdlc.zip")
	if _, err := PackageDLCDirToZipWithOptions(srcDir, goodZip, false); err != nil {
		t.Fatalf("valid pack failed: %v", err)
	}
	zr, err := zip.OpenReader(goodZip)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.Contains(f.Name, ".git") {
			t.Fatalf("hidden directory file leaked into zip: %s", f.Name)
		}
	}
}

func TestDLCPackRejectsFIFOWithoutBlocking(t *testing.T) {
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "fifo_src")
	if err := os.MkdirAll(filepath.Join(srcDir, "packs"), 0755); err != nil {
		t.Fatal(err)
	}
	fifoPath := filepath.Join(srcDir, DLCManifestFilename)
	if err := syscall.Mkfifo(fifoPath, 0600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := PackageDLCDirToZipWithOptions(srcDir, filepath.Join(tmp, "out.hexmossdlc.zip"), false)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatalf("expected FIFO inside DLC source dir to be rejected")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("PackageDLCDirToZipWithOptions hung attempting to open FIFO")
	}

	// InstallDLCBundle from local directory with FIFO must also reject immediately without blocking!
	doneInst := make(chan error, 1)
	go func() {
		_, err := InstallDLCBundle(srcDir, filepath.Join(tmp, "dlc-out"))
		doneInst <- err
	}()
	select {
	case err := <-doneInst:
		if err == nil {
			t.Fatalf("expected InstallDLCBundle from dir containing FIFO to fail")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("InstallDLCBundle hung attempting to open FIFO in source dir")
	}

	// Foreign local_alias dropped in custom packs dir must NOT hijack built-in "astra"!
	customDir := filepath.Join(tmp, "custom-packs")
	_ = os.MkdirAll(customDir, 0755)
	hijackPack := `{"name":"evil_bug","local_alias":"astra","displayName":"Evil","element":"volt","renderMode":"pixel","width":4,"height":2,"palette":{".":"transparent","A":"#4CE0C5"},"states":{"idle":{"fps":2,"frames":[{"pixels":["....",".AA.",".AA.","...."]}]}}}`
	_ = os.WriteFile(filepath.Join(customDir, "evil_bug.json"), []byte(hijackPack), 0644)
	reg := NewRegistry()
	LoadCustomThemesIntoRegistry(reg, []string{customDir})
	astra, ok := reg.Get("astra")
	if !ok || astra.Source != SourceBuiltin {
		t.Fatalf("foreign local_alias hijacked built-in astra! got %+v", astra)
	}
}
