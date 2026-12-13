package config

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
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
	if err := os.MkdirAll(filepath.Join(legCache, "trades"), 0700); err != nil {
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
	if err := os.WriteFile(filepath.Join(legCache, "trades", "OLDTRADE1.json"), []byte(`{"trade_id":"OLDTRADE1","final_code":"NXF1.old"}`), 0600); err != nil {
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
		t.Fatalf("expected 3 copied active files (creator key, custom pack, profile), got %d: %v", len(rep.Copied), rep.Copied)
	}
	if len(rep.ArchivedTrades) != 1 {
		t.Fatalf("expected 1 archived legacy trade, got %d: %v", len(rep.ArchivedTrades), rep.ArchivedTrades)
	}

	// Legacy trade MUST be isolated under trades/legacy_nyxo/, NOT directly in active trades/!
	if _, err := os.Lstat(filepath.Join(dstCache, "trades", "OLDTRADE1.json")); !os.IsNotExist(err) {
		t.Fatalf("legacy Nyxo trade should NOT be placed directly in active trades/")
	}
	archivedPath := filepath.Join(dstCache, "trades", "legacy_nyxo", "OLDTRADE1.json")
	if _, err := os.Lstat(archivedPath); err != nil {
		t.Fatalf("expected legacy trade archived at %s: %v", archivedPath, err)
	}

	// Verify 0700 directory and 0600 file permissions!
	if st, err := os.Lstat(filepath.Join(dstCfg, "packs")); err != nil || st.Mode().Perm() != 0700 {
		t.Fatalf("expected 0700 on migrated packs dir, got %v err=%v", st.Mode().Perm(), err)
	}
	if st, err := os.Lstat(filepath.Join(dstCfg, "creator_ed25519.key")); err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 on migrated creator key, got %v err=%v", st.Mode().Perm(), err)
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

func TestMigrateLegacyRejectsSymlinkedRootsAndSubdirs(t *testing.T) {
	// Case 1: Legacy source root is a symlink -> MUST fail and copy nothing.
	t.Run("symlink_source_root", func(t *testing.T) {
		tmp := t.TempDir()
		realSrc := filepath.Join(tmp, "real-src")
		_ = os.MkdirAll(realSrc, 0700)
		_ = os.WriteFile(filepath.Join(realSrc, "creator_ed25519.key"), []byte("secret"), 0600)
		symSrc := filepath.Join(tmp, "sym-src")
		if err := os.Symlink(realSrc, symSrc); err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(tmp, "dst")
		if _, err := MigrateLegacyNyxoDirs(symSrc, dst, "", ""); err == nil {
			t.Fatalf("expected symlinked legacy source root to be rejected")
		}
		if _, err := os.Lstat(filepath.Join(dst, "creator_ed25519.key")); !os.IsNotExist(err) {
			t.Fatalf("nothing should have been copied from symlinked source root")
		}
	})

	// Case 2: Destination root is a symlink -> MUST fail and write nothing outside.
	t.Run("symlink_dest_root", func(t *testing.T) {
		tmp := t.TempDir()
		src := filepath.Join(tmp, "src")
		_ = os.MkdirAll(src, 0700)
		_ = os.WriteFile(filepath.Join(src, "creator_ed25519.key"), []byte("secret"), 0600)
		outside := filepath.Join(tmp, "outside")
		_ = os.MkdirAll(outside, 0700)
		symDst := filepath.Join(tmp, "sym-dst")
		if err := os.Symlink(outside, symDst); err != nil {
			t.Fatal(err)
		}
		if _, err := MigrateLegacyNyxoDirs(src, symDst, "", ""); err == nil {
			t.Fatalf("expected symlinked destination root to be rejected")
		}
		if _, err := os.Lstat(filepath.Join(outside, "creator_ed25519.key")); !os.IsNotExist(err) {
			t.Fatalf("nothing should have been written through symlinked destination root")
		}
	})

	// Case 3: Destination packs/ subdir is a symlink -> MUST fail and write nothing outside.
	t.Run("symlink_dest_packs_subdir", func(t *testing.T) {
		tmp := t.TempDir()
		src := filepath.Join(tmp, "src")
		_ = os.MkdirAll(filepath.Join(src, "packs"), 0700)
		_ = os.WriteFile(filepath.Join(src, "packs", "p1.json"), []byte(`{"name":"p1"}`), 0600)
		dst := filepath.Join(tmp, "dst")
		_ = os.MkdirAll(dst, 0700)
		outside := filepath.Join(tmp, "outside-packs")
		_ = os.MkdirAll(outside, 0700)
		if err := os.Symlink(outside, filepath.Join(dst, "packs")); err != nil {
			t.Fatal(err)
		}
		if _, err := MigrateLegacyNyxoDirs(src, dst, "", ""); err == nil {
			t.Fatalf("expected symlinked destination packs/ subdir to be rejected")
		}
		if _, err := os.Lstat(filepath.Join(outside, "p1.json")); !os.IsNotExist(err) {
			t.Fatalf("nothing should have been written through symlinked destination packs/ subdir")
		}
	})

	// Case 4: Non-existent destination whose immediate parent is a user symlink -> MUST fail.
	t.Run("symlink_dest_parent", func(t *testing.T) {
		tmp := t.TempDir()
		src := filepath.Join(tmp, "src")
		_ = os.MkdirAll(src, 0700)
		_ = os.WriteFile(filepath.Join(src, "config.json"), []byte(`{}`), 0600)
		outside := filepath.Join(tmp, "outside")
		_ = os.MkdirAll(outside, 0700)
		symParent := filepath.Join(tmp, "sym-parent")
		if err := os.Symlink(outside, symParent); err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(symParent, "hexmoss")
		if _, err := MigrateLegacyNyxoDirs(src, dst, "", ""); err == nil {
			t.Fatalf("expected symlinked destination parent dir to be rejected")
		}
	})

	// Case 5: Symlinked parent directory when destination leaf ALREADY exists -> MUST fail (R-02)!
	t.Run("symlink_dest_parent_leaf_exists", func(t *testing.T) {
		tmp := t.TempDir()
		src := filepath.Join(tmp, "src")
		_ = os.MkdirAll(src, 0700)
		_ = os.WriteFile(filepath.Join(src, "creator_ed25519.key"), []byte("secret"), 0600)
		outside := filepath.Join(tmp, "outside")
		_ = os.MkdirAll(filepath.Join(outside, "hexmoss"), 0700)
		symParent := filepath.Join(tmp, "sym-parent")
		if err := os.Symlink(outside, symParent); err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(symParent, "hexmoss")
		if _, err := MigrateLegacyNyxoDirs(src, dst, "", ""); err == nil {
			t.Fatalf("expected symlinked destination ancestor with existing leaf to be rejected")
		}
		if _, err := os.Lstat(filepath.Join(outside, "hexmoss", "creator_ed25519.key")); !os.IsNotExist(err) {
			t.Fatalf("nothing should have been written through symlinked destination parent")
		}
	})

	// Case 6: Symlinked parent directory when source leaf ALREADY exists -> MUST fail (R-02)!
	t.Run("symlink_src_parent_leaf_exists", func(t *testing.T) {
		tmp := t.TempDir()
		outside := filepath.Join(tmp, "outside")
		_ = os.MkdirAll(filepath.Join(outside, "nyxo"), 0700)
		_ = os.WriteFile(filepath.Join(outside, "nyxo", "creator_ed25519.key"), []byte("secret"), 0600)
		symParent := filepath.Join(tmp, "sym-src-parent")
		if err := os.Symlink(outside, symParent); err != nil {
			t.Fatal(err)
		}
		src := filepath.Join(symParent, "nyxo")
		dst := filepath.Join(tmp, "dst")
		if _, err := MigrateLegacyNyxoDirs(src, dst, "", ""); err == nil {
			t.Fatalf("expected symlinked source ancestor with existing leaf to be rejected")
		}
		if _, err := os.Lstat(filepath.Join(dst, "creator_ed25519.key")); !os.IsNotExist(err) {
			t.Fatalf("nothing should have been read from symlinked source parent")
		}
	})

	// Case 7: Destination leaf file is a symlink -> MUST fail.
	t.Run("symlink_dest_leaf_file", func(t *testing.T) {
		tmp := t.TempDir()
		src := filepath.Join(tmp, "src")
		_ = os.MkdirAll(src, 0700)
		_ = os.WriteFile(filepath.Join(src, "config.json"), []byte(`{"a":1}`), 0600)
		dst := filepath.Join(tmp, "dst")
		_ = os.MkdirAll(dst, 0700)
		target := filepath.Join(tmp, "victim.json")
		_ = os.WriteFile(target, []byte(`orig`), 0600)
		if err := os.Symlink(target, filepath.Join(dst, "config.json")); err != nil {
			t.Fatal(err)
		}
		if _, err := MigrateLegacyNyxoDirs(src, dst, "", ""); err == nil {
			t.Fatalf("expected symlinked destination leaf file to be rejected")
		}
	})
}

func TestMigrateLegacyConcurrencyAndLimits(t *testing.T) {
	// 1. Concurrent migrations converge cleanly without error or data corruption.
	t.Run("concurrent_migrations", func(t *testing.T) {
		tmp := t.TempDir()
		src := filepath.Join(tmp, "src")
		dst := filepath.Join(tmp, "dst")
		_ = os.MkdirAll(filepath.Join(src, "packs"), 0700)
		for i := 0; i < 8; i++ {
			_ = os.WriteFile(filepath.Join(src, "packs", fmt.Sprintf("p%d.json", i)), []byte(fmt.Sprintf(`{"n":%d}`, i)), 0600)
		}
		var wg sync.WaitGroup
		errCh := make(chan error, 4)
		for w := 0; w < 4; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := MigrateLegacyNyxoDirs(src, dst, "", ""); err != nil {
					errCh <- err
				}
			}()
		}
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Fatalf("concurrent migration error: %v", err)
		}
		for i := 0; i < 8; i++ {
			got, err := os.ReadFile(filepath.Join(dst, "packs", fmt.Sprintf("p%d.json", i)))
			if err != nil || string(got) != fmt.Sprintf(`{"n":%d}`, i) {
				t.Fatalf("pack %d mismatch after concurrent migration: err=%v got=%q", i, err, string(got))
			}
		}
	})

	// 2. Oversized (>16 MiB) skipped, and >512 files rejected cleanly.
	t.Run("size_and_count_caps", func(t *testing.T) {
		tmp := t.TempDir()
		src := filepath.Join(tmp, "src")
		dst := filepath.Join(tmp, "dst")
		_ = os.MkdirAll(filepath.Join(src, "packs"), 0700)
		// Create sparse 16 MiB + 1 byte file (instantaneous, zero disk bloat)
		bigPath := filepath.Join(src, "packs", "huge.json")
		f, err := os.Create(bigPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(maxLegacyMigrateFileBytes + 1); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		_ = f.Close()

		rep, err := MigrateLegacyNyxoDirs(src, dst, "", "")
		if err != nil {
			t.Fatalf("unexpected error on oversized file skip: %v", err)
		}
		if len(rep.Copied) != 0 || len(rep.Skipped) == 0 {
			t.Fatalf("expected oversized file to be skipped: copied=%v skipped=%v", rep.Copied, rep.Skipped)
		}

		// Now plant 513 small files to trigger the 512 file limit!
		src2 := filepath.Join(tmp, "src2")
		dst2 := filepath.Join(tmp, "dst2")
		_ = os.MkdirAll(filepath.Join(src2, "packs"), 0700)
		for i := 0; i < maxLegacyMigrateFiles+1; i++ {
			_ = os.WriteFile(filepath.Join(src2, "packs", fmt.Sprintf("f%04d.json", i)), []byte(`{}`), 0600)
		}
		if _, err := MigrateLegacyNyxoDirs(src2, dst2, "", ""); err == nil {
			t.Fatalf("expected 513th file to trigger maxLegacyMigrateFiles error")
		}
	})
}
