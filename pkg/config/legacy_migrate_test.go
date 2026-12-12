package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateLegacyNyxoDirsSafeNonOverwritingAndSymlinkSafe(t *testing.T) {
	tmp := t.TempDir()
	legCfg := filepath.Join(tmp, "legacy-cfg")
	dstCfg := filepath.Join(tmp, "dst-cfg")
	legCache := filepath.Join(tmp, "legacy-cache")
	dstCache := filepath.Join(tmp, "dst-cache")

	if err := os.MkdirAll(filepath.Join(legCfg, "packs"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(legCache, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legCfg, "config.json"), []byte(`{"active_species":"sylva"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legCfg, "creator_ed25519.key"), []byte("seed-data\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legCfg, "packs", "custom.json"), []byte(`{"name":"custom"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legCache, "profile.json"), []byte(`{"active_species":"sylva"}`), 0600); err != nil {
		t.Fatal(err)
	}

	// Plant a symlink inside legacy config that MUST be skipped!
	secretFile := filepath.Join(tmp, "outside.txt")
	_ = os.WriteFile(secretFile, []byte("secret"), 0600)
	_ = os.Symlink(secretFile, filepath.Join(legCfg, "forge.json"))

	// Pre-populate a newer Hexmoss config.json that MUST NOT be overwritten!
	if err := os.MkdirAll(dstCfg, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dstCfg, "config.json"), []byte(`{"active_species":"astra"}`), 0600); err != nil {
		t.Fatal(err)
	}

	rep, err := MigrateLegacyNyxoDirs(legCfg, dstCfg, legCache, dstCache)
	if err != nil {
		t.Fatalf("MigrateLegacyNyxoDirs failed: %v", err)
	}
	if len(rep.Copied) != 3 {
		t.Fatalf("expected 3 copied files (creator key, custom pack, profile), got %d: %v", len(rep.Copied), rep.Copied)
	}

	// Existing Hexmoss config must remain untouched!
	gotCfg, _ := os.ReadFile(filepath.Join(dstCfg, "config.json"))
	if string(gotCfg) != `{"active_species":"astra"}` {
		t.Fatalf("existing destination config was overwritten: %q", string(gotCfg))
	}
	// Symlinked forge.json must NOT be copied!
	if _, err := os.Lstat(filepath.Join(dstCfg, "forge.json")); !os.IsNotExist(err) {
		t.Fatalf("symlink forge.json should have been skipped")
	}
	// Legacy profile must still exist (non-destructive) and destination must match.
	gotProf, err := os.ReadFile(filepath.Join(dstCache, "profile.json"))
	if err != nil || string(gotProf) != `{"active_species":"sylva"}` {
		t.Fatalf("migrated profile mismatch: err=%v data=%q", err, string(gotProf))
	}
	if _, err := os.Stat(filepath.Join(legCache, "profile.json")); err != nil {
		t.Fatalf("legacy source profile should be preserved: %v", err)
	}
}
