package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxLegacyMigrateFileBytes = 16 * 1024 * 1024 // 16 MiB per file cap
	maxLegacyMigrateFiles     = 512
)

// LegacyMigrationReport summarizes a non-destructive copy from legacy Nyxo
// directories (~/.cache/nyxo & ~/.config/nyxo) to Hexmoss directories.
type LegacyMigrationReport struct {
	Copied  []string
	Skipped []string
}

// MigrateLegacyNyxoDirs safely copies regular files from legacyConfigDir/legacyCacheDir
// into dstConfigDir/dstCacheDir without overwriting any existing Hexmoss file,
// without following symlinks, and without deleting the original Nyxo data.
func MigrateLegacyNyxoDirs(legacyConfigDir, dstConfigDir, legacyCacheDir, dstCacheDir string) (LegacyMigrationReport, error) {
	var rep LegacyMigrationReport
	remaining := maxLegacyMigrateFiles

	// 1. Config files & subdirectories (config.json, forge.json, creator_ed25519.key, packs/, dlc/)
	if legacyConfigDir != "" && dstConfigDir != "" && filepath.Clean(legacyConfigDir) != filepath.Clean(dstConfigDir) {
		for _, name := range []string{"config.json", "forge.json", "creator_ed25519.key"} {
			if err := copyRegularExclusive(
				filepath.Join(legacyConfigDir, name),
				filepath.Join(dstConfigDir, name),
				0600, &rep, &remaining,
			); err != nil {
				return rep, err
			}
		}
		for _, sub := range []string{"packs", "dlc"} {
			if err := copyTreeRegularExclusive(
				filepath.Join(legacyConfigDir, sub),
				filepath.Join(dstConfigDir, sub),
				&rep, &remaining,
			); err != nil {
				return rep, err
			}
		}
	}

	// 2. Cache files (profile.json, trades/)
	if legacyCacheDir != "" && dstCacheDir != "" && filepath.Clean(legacyCacheDir) != filepath.Clean(dstCacheDir) {
		if err := copyRegularExclusive(
			filepath.Join(legacyCacheDir, "profile.json"),
			filepath.Join(dstCacheDir, "profile.json"),
			0600, &rep, &remaining,
		); err != nil {
			return rep, err
		}
		if err := copyTreeRegularExclusive(
			filepath.Join(legacyCacheDir, "trades"),
			filepath.Join(dstCacheDir, "trades"),
			&rep, &remaining,
		); err != nil {
			return rep, err
		}
	}

	return rep, nil
}

// DefaultLegacyNyxoDirs returns the standard legacy (~/.config/nyxo, ~/.cache/nyxo)
// and destination (~/.config/hexmoss, ~/.cache/hexmoss) directories, respecting XDG_*.
func DefaultLegacyNyxoDirs() (legacyCfg, dstCfg, legacyCache, dstCache string, err error) {
	home, herr := os.UserHomeDir()
	if herr != nil || strings.TrimSpace(home) == "" {
		return "", "", "", "", fmt.Errorf("resolve home directory: %w", herr)
	}
	cfgRoot := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if cfgRoot == "" {
		cfgRoot = filepath.Join(home, ".config")
	}
	cacheRoot := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME"))
	if cacheRoot == "" {
		cacheRoot = filepath.Join(home, ".cache")
	}
	return filepath.Join(cfgRoot, "nyxo"),
		filepath.Join(cfgRoot, "hexmoss"),
		filepath.Join(cacheRoot, "nyxo"),
		filepath.Join(cacheRoot, "hexmoss"),
		nil
}

func copyTreeRegularExclusive(srcRoot, dstRoot string, rep *LegacyMigrationReport, remaining *int) error {
	info, err := os.Lstat(srcRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil
	}
	entries, err := os.ReadDir(srcRoot)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == "" || strings.HasPrefix(name, ".") {
			continue
		}
		srcPath := filepath.Join(srcRoot, name)
		dstPath := filepath.Join(dstRoot, name)
		einfo, err := os.Lstat(srcPath)
		if err != nil {
			continue
		}
		if einfo.Mode()&os.ModeSymlink != 0 {
			rep.Skipped = append(rep.Skipped, srcPath+" (symlink)")
			continue
		}
		if einfo.IsDir() {
			if err := copyTreeRegularExclusive(srcPath, dstPath, rep, remaining); err != nil {
				return err
			}
			continue
		}
		if !einfo.Mode().IsRegular() {
			rep.Skipped = append(rep.Skipped, srcPath+" (non-regular)")
			continue
		}
		if err := copyRegularExclusive(srcPath, dstPath, 0600, rep, remaining); err != nil {
			return err
		}
	}
	return nil
}

func copyRegularExclusive(srcPath, dstPath string, perm os.FileMode, rep *LegacyMigrationReport, remaining *int) error {
	info, err := os.Lstat(srcPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		rep.Skipped = append(rep.Skipped, srcPath+" (symlink)")
		return nil
	}
	if !info.Mode().IsRegular() {
		rep.Skipped = append(rep.Skipped, srcPath+" (non-regular)")
		return nil
	}
	if info.Size() > maxLegacyMigrateFileBytes {
		rep.Skipped = append(rep.Skipped, srcPath+" (too large)")
		return nil
	}
	if _, err := os.Lstat(dstPath); err == nil {
		rep.Skipped = append(rep.Skipped, dstPath+" (already exists)")
		return nil
	}
	if *remaining <= 0 {
		return fmt.Errorf("legacy migration file limit (%d) exceeded", maxLegacyMigrateFiles)
	}
	*remaining--

	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()
	finfo, err := in.Stat()
	if err != nil || !finfo.Mode().IsRegular() {
		return nil
	}

	dstDir := filepath.Dir(dstPath)
	if err := os.MkdirAll(dstDir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dstDir, ".migrate-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	n, err := io.Copy(tmp, io.LimitReader(in, maxLegacyMigrateFileBytes+1))
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if n > maxLegacyMigrateFileBytes {
		_ = tmp.Close()
		cleanup()
		rep.Skipped = append(rep.Skipped, srcPath+" (too large)")
		return nil
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	// Atomic exclusive commit: never overwrites an existing or concurrently created Hexmoss file.
	if err := os.Link(tmpName, dstPath); err != nil {
		cleanup()
		if errors.Is(err, os.ErrExist) {
			rep.Skipped = append(rep.Skipped, dstPath+" (already exists)")
			return nil
		}
		return err
	}
	_ = os.Remove(tmpName)
	rep.Copied = append(rep.Copied, dstPath)
	return nil
}
