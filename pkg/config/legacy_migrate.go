package config

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	maxLegacyMigrateFileBytes = 16 * 1024 * 1024 // 16 MiB per file cap
	maxLegacyMigrateFiles     = 512
	maxLegacyMigrateDepth     = 16
)

// LegacyMigrationReport summarizes a non-destructive copy from legacy Nyxo
// directories (~/.cache/nyxo & ~/.config/nyxo) to Hexmoss directories.
type LegacyMigrationReport struct {
	Copied            []string
	ArchivedTrades    []string
	Skipped           []string
	CopiedForgeConfig bool
}

// MigrateLegacyNyxoDirs safely copies regular files from legacyConfigDir/legacyCacheDir
// into dstConfigDir/dstCacheDir without overwriting any existing Hexmoss file,
// without following symlinks at the root, intermediate directories, or leaf files,
// and without deleting the original Nyxo data.
//
// Legacy Nyxo trade sessions (NXO1/NXA1/NXF1) are isolated into
// `<dstCacheDir>/trades/legacy_nyxo/` so they are preserved for reference
// without polluting active Hexmoss (HMO1/HMA1/HMF1) trade sessions.
func MigrateLegacyNyxoDirs(legacyConfigDir, dstConfigDir, legacyCacheDir, dstCacheDir string) (LegacyMigrationReport, error) {
	var rep LegacyMigrationReport
	remaining := maxLegacyMigrateFiles

	// 1. Config files & subdirectories (config.json, forge.json, creator_ed25519.key, packs/, dlc/)
	if legacyConfigDir != "" && dstConfigDir != "" && filepath.Clean(legacyConfigDir) != filepath.Clean(dstConfigDir) {
		if err := migrateConfigPair(legacyConfigDir, dstConfigDir, &rep, &remaining); err != nil {
			return rep, err
		}
	}

	// 2. Cache files (profile.json, plus legacy trades archived under trades/legacy_nyxo/)
	if legacyCacheDir != "" && dstCacheDir != "" && filepath.Clean(legacyCacheDir) != filepath.Clean(dstCacheDir) {
		if err := migrateCachePair(legacyCacheDir, dstCacheDir, &rep, &remaining); err != nil {
			return rep, err
		}
	}

	return rep, nil
}

func migrateConfigPair(legacyConfigDir, dstConfigDir string, rep *LegacyMigrationReport, remaining *int) error {
	srcRoot, err := openVerifiedSourceRoot(legacyConfigDir)
	if err != nil {
		return err
	}
	if srcRoot == nil {
		// Still validate destination root if it already exists as a symlink so
		// callers immediately discover an unsafe destination boundary.
		return verifyExistingDestNotSymlink(dstConfigDir)
	}
	defer srcRoot.Close()

	dstRoot, err := openOrCreateVerifiedDestRoot(dstConfigDir)
	if err != nil {
		return err
	}
	defer dstRoot.Close()

	for _, name := range []string{"config.json", "forge.json", "creator_ed25519.key"} {
		before := len(rep.Copied)
		if err := copyRegularExclusiveInRoots(srcRoot, dstRoot, name, name, 0600, false, rep, remaining); err != nil {
			return err
		}
		if name == "forge.json" && len(rep.Copied) > before {
			rep.CopiedForgeConfig = true
		}
	}
	for _, sub := range []string{"packs", "dlc"} {
		srcSub, serr := openVerifiedSourceSubRoot(srcRoot, sub, rep)
		if serr != nil {
			return serr
		}
		if srcSub == nil {
			// Still verify that a pre-existing destination subdir is not a symlink!
			if err := verifyExistingChildNotSymlink(dstRoot, sub); err != nil {
				return err
			}
			continue
		}
		err := func() error {
			defer srcSub.Close()
			dstSub, derr := openOrCreateVerifiedDestSubRoot(dstRoot, sub)
			if derr != nil {
				return derr
			}
			defer dstSub.Close()
			return copyTreeInRoots(srcSub, dstSub, 0, false, rep, remaining)
		}()
		if err != nil {
			return err
		}
	}
	return nil
}

func migrateCachePair(legacyCacheDir, dstCacheDir string, rep *LegacyMigrationReport, remaining *int) error {
	srcRoot, err := openVerifiedSourceRoot(legacyCacheDir)
	if err != nil {
		return err
	}
	if srcRoot == nil {
		return verifyExistingDestNotSymlink(dstCacheDir)
	}
	defer srcRoot.Close()

	dstRoot, err := openOrCreateVerifiedDestRoot(dstCacheDir)
	if err != nil {
		return err
	}
	defer dstRoot.Close()

	if err := copyRegularExclusiveInRoots(srcRoot, dstRoot, "profile.json", "profile.json", 0600, false, rep, remaining); err != nil {
		return err
	}

	// Isolate legacy Nyxo trade sessions under trades/legacy_nyxo/ so old NXO1/NXA1/NXF1
	// sessions are never exported or resumed as active Hexmoss trades.
	srcTrades, serr := openVerifiedSourceSubRoot(srcRoot, "trades", rep)
	if serr != nil {
		return serr
	}
	if srcTrades == nil {
		return verifyExistingChildNotSymlink(dstRoot, "trades")
	}
	defer srcTrades.Close()

	dstTrades, derr := openOrCreateVerifiedDestSubRoot(dstRoot, "trades")
	if derr != nil {
		return derr
	}
	defer dstTrades.Close()

	dstArchive, aerr := openOrCreateVerifiedDestSubRoot(dstTrades, "legacy_nyxo")
	if aerr != nil {
		return aerr
	}
	defer dstArchive.Close()

	return copyTreeInRoots(srcTrades, dstArchive, 0, true, rep, remaining)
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

func verifyExistingDestNotSymlink(dir string) error {
	root, err := OpenVerifiedDirFromRoot(dir, false)
	if err != nil {
		return err
	}
	if root != nil {
		_ = root.Close()
	}
	return nil
}

func verifyExistingChildNotSymlink(parent *os.Root, name string) error {
	linfo, err := parent.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat destination subdir %s/%s: %w", parent.Name(), name, err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("symlinks are forbidden as destination subdirectory: %s", filepath.Join(parent.Name(), name))
	}
	if !linfo.IsDir() {
		return fmt.Errorf("destination subdirectory path is not a directory: %s", filepath.Join(parent.Name(), name))
	}
	return nil
}

// expandOSSystemRootAlias translates ONLY standard macOS root-level OS aliases
// (/tmp -> private/tmp, /var -> private/var, /etc -> private/etc) when verified
// via Lstat + Readlink, so walking every ancestor component from `/` rejects all
// user-controlled symlinked ancestors while still allowing paths under /tmp or /var.
func expandOSSystemRootAlias(comps []string) []string {
	if len(comps) == 0 {
		return comps
	}
	first := comps[0]
	if first != "tmp" && first != "var" && first != "etc" {
		return comps
	}
	topPath := string(os.PathSeparator) + first
	info, err := os.Lstat(topPath)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return comps
	}
	target, rerr := os.Readlink(topPath)
	if rerr != nil {
		return comps
	}
	if filepath.Clean(target) == filepath.Join("private", first) {
		out := make([]string, 0, len(comps)+1)
		out = append(out, "private", first)
		out = append(out, comps[1:]...)
		return out
	}
	return comps
}

// OpenVerifiedDirFromRoot walks EVERY path component from the filesystem root
// down to dir using kernel-confined *os.Root handles, verifying via Lstat +
// OpenRoot + os.SameFile that NO ancestor or target component is a symlink.
// When createMissing is false and a component does not exist, returns (nil, nil).
func OpenVerifiedDirFromRoot(dir string, createMissing bool) (*os.Root, error) {
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return nil, fmt.Errorf("resolve absolute directory path %s: %w", dir, err)
	}
	vol := filepath.VolumeName(abs)
	rootPath := vol + string(os.PathSeparator)
	rel := strings.TrimPrefix(abs, rootPath)
	var comps []string
	if rel != "" {
		for _, part := range strings.Split(rel, string(os.PathSeparator)) {
			if part == "" || part == "." {
				continue
			}
			comps = append(comps, part)
		}
	}
	if vol == "" {
		comps = expandOSSystemRootAlias(comps)
	}

	cur, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, fmt.Errorf("open filesystem root %s: %w", rootPath, err)
	}

	for _, comp := range comps {
		if err := validateSingleComponent(comp); err != nil {
			_ = cur.Close()
			return nil, err
		}
		linfo, lerr := cur.Lstat(comp)
		if errors.Is(lerr, os.ErrNotExist) {
			if !createMissing {
				_ = cur.Close()
				return nil, nil
			}
			if mkerr := cur.Mkdir(comp, 0700); mkerr != nil && !errors.Is(mkerr, os.ErrExist) {
				_ = cur.Close()
				return nil, fmt.Errorf("create directory %s: %w", filepath.Join(cur.Name(), comp), mkerr)
			}
			linfo, lerr = cur.Lstat(comp)
		}
		if lerr != nil {
			_ = cur.Close()
			return nil, fmt.Errorf("stat path component %s: %w", filepath.Join(cur.Name(), comp), lerr)
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			full := filepath.Join(cur.Name(), comp)
			_ = cur.Close()
			return nil, fmt.Errorf("symlinks are forbidden in directory path: %s", full)
		}
		if !linfo.IsDir() {
			full := filepath.Join(cur.Name(), comp)
			_ = cur.Close()
			return nil, fmt.Errorf("path component is not a directory: %s", full)
		}
		next, oerr := cur.OpenRoot(comp)
		if oerr != nil {
			_ = cur.Close()
			return nil, fmt.Errorf("open directory %s: %w", filepath.Join(cur.Name(), comp), oerr)
		}
		ninfo, serr := next.Stat(".")
		if serr != nil || !ninfo.IsDir() || !os.SameFile(linfo, ninfo) {
			full := filepath.Join(cur.Name(), comp)
			_ = next.Close()
			_ = cur.Close()
			return nil, fmt.Errorf("directory identity changed during open (possible symlink swap rejected): %s", full)
		}
		_ = cur.Close()
		cur = next
	}
	return cur, nil
}

// openVerifiedSourceRoot opens an existing legacy source directory as a
// kernel-confined *os.Root verified from the filesystem root down (rejecting
// symlinks at ANY ancestor or leaf component). Returns (nil, nil) if absent.
func openVerifiedSourceRoot(dir string) (*os.Root, error) {
	return OpenVerifiedDirFromRoot(dir, false)
}

// openOrCreateVerifiedDestRoot creates missing trailing components of dir
// safely from the filesystem root down (rejecting symlinks at ANY ancestor or
// target component) and returns a verified kernel-confined *os.Root.
func openOrCreateVerifiedDestRoot(dir string) (*os.Root, error) {
	return OpenVerifiedDirFromRoot(dir, true)
}

func validateSingleComponent(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid path component %q", name)
	}
	return nil
}

func openVerifiedSourceSubRoot(parent *os.Root, name string, rep *LegacyMigrationReport) (*os.Root, error) {
	if err := validateSingleComponent(name); err != nil {
		return nil, err
	}
	fullPath := filepath.Join(parent.Name(), name)
	linfo, err := parent.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		rep.Skipped = append(rep.Skipped, fullPath+" (symlink)")
		return nil, nil
	}
	if !linfo.IsDir() {
		rep.Skipped = append(rep.Skipped, fullPath+" (non-directory)")
		return nil, nil
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	cinfo, serr := child.Stat(".")
	if serr != nil || !cinfo.IsDir() || !os.SameFile(linfo, cinfo) {
		_ = child.Close()
		return nil, fmt.Errorf("legacy source subdirectory identity changed during open (possible symlink swap rejected): %s", fullPath)
	}
	return child, nil
}

func openOrCreateVerifiedDestSubRoot(parent *os.Root, name string) (*os.Root, error) {
	if err := validateSingleComponent(name); err != nil {
		return nil, err
	}
	fullPath := filepath.Join(parent.Name(), name)
	linfo, err := parent.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		if mkerr := parent.Mkdir(name, 0700); mkerr != nil && !errors.Is(mkerr, os.ErrExist) {
			return nil, fmt.Errorf("create destination subdir %s: %w", fullPath, mkerr)
		}
		linfo, err = parent.Lstat(name)
	}
	if err != nil {
		return nil, fmt.Errorf("stat destination subdir %s: %w", fullPath, err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symlinks are forbidden as destination subdirectory: %s", fullPath)
	}
	if !linfo.IsDir() {
		return nil, fmt.Errorf("destination subdirectory path is not a directory: %s", fullPath)
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, fmt.Errorf("open destination subdir %s: %w", fullPath, err)
	}
	cinfo, serr := child.Stat(".")
	if serr != nil || !cinfo.IsDir() || !os.SameFile(linfo, cinfo) {
		_ = child.Close()
		return nil, fmt.Errorf("destination subdirectory identity changed during open (possible symlink swap rejected): %s", fullPath)
	}
	return child, nil
}

func copyTreeInRoots(srcRoot, dstRoot *os.Root, depth int, isArchiveTrade bool, rep *LegacyMigrationReport, remaining *int) error {
	if depth > maxLegacyMigrateDepth {
		return fmt.Errorf("legacy migration directory depth (%d) exceeded at %s", maxLegacyMigrateDepth, srcRoot.Name())
	}
	dirFile, err := srcRoot.Open(".")
	if err != nil {
		return err
	}
	entries, rerr := dirFile.ReadDir(-1)
	_ = dirFile.Close()
	if rerr != nil {
		return rerr
	}

	for _, entry := range entries {
		name := entry.Name()
		if name == "" || strings.HasPrefix(name, ".") {
			continue
		}
		if err := validateSingleComponent(name); err != nil {
			continue
		}
		srcPath := filepath.Join(srcRoot.Name(), name)
		einfo, err := srcRoot.Lstat(name)
		if err != nil {
			continue
		}
		if einfo.Mode()&os.ModeSymlink != 0 {
			rep.Skipped = append(rep.Skipped, srcPath+" (symlink)")
			continue
		}
		if einfo.IsDir() {
			srcSub, serr := openVerifiedSourceSubRoot(srcRoot, name, rep)
			if serr != nil {
				return serr
			}
			if srcSub == nil {
				continue
			}
			err := func() error {
				defer srcSub.Close()
				dstSub, derr := openOrCreateVerifiedDestSubRoot(dstRoot, name)
				if derr != nil {
					return derr
				}
				defer dstSub.Close()
				return copyTreeInRoots(srcSub, dstSub, depth+1, isArchiveTrade, rep, remaining)
			}()
			if err != nil {
				return err
			}
			continue
		}
		if !einfo.Mode().IsRegular() {
			rep.Skipped = append(rep.Skipped, srcPath+" (non-regular)")
			continue
		}
		if err := copyRegularExclusiveInRoots(srcRoot, dstRoot, name, name, 0600, isArchiveTrade, rep, remaining); err != nil {
			return err
		}
	}
	return nil
}

func createExclusiveTempInRoot(dstRoot *os.Root, perm os.FileMode) (*os.File, string, error) {
	var rnd [8]byte
	for attempt := 0; attempt < 16; attempt++ {
		if _, err := rand.Read(rnd[:]); err != nil {
			return nil, "", err
		}
		tmpName := ".migrate-" + hex.EncodeToString(rnd[:]) + ".tmp"
		f, err := dstRoot.OpenFile(tmpName, os.O_RDWR|os.O_CREATE|os.O_EXCL|noFollowFlag, perm)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return nil, "", err
		}
		if cerr := f.Chmod(perm); cerr != nil {
			_ = f.Close()
			_ = dstRoot.Remove(tmpName)
			return nil, "", cerr
		}
		return f, tmpName, nil
	}
	return nil, "", fmt.Errorf("failed to allocate unique temporary file in %s", dstRoot.Name())
}

func copyRegularExclusiveInRoots(srcRoot, dstRoot *os.Root, srcName, dstName string, perm os.FileMode, isArchiveTrade bool, rep *LegacyMigrationReport, remaining *int) error {
	if err := validateSingleComponent(srcName); err != nil {
		return err
	}
	if err := validateSingleComponent(dstName); err != nil {
		return err
	}
	srcDisplay := filepath.Join(srcRoot.Name(), srcName)
	dstDisplay := filepath.Join(dstRoot.Name(), dstName)

	linfo, err := srcRoot.Lstat(srcName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		rep.Skipped = append(rep.Skipped, srcDisplay+" (symlink)")
		return nil
	}
	if !linfo.Mode().IsRegular() {
		rep.Skipped = append(rep.Skipped, srcDisplay+" (non-regular)")
		return nil
	}
	if linfo.Size() > maxLegacyMigrateFileBytes {
		rep.Skipped = append(rep.Skipped, srcDisplay+" (too large)")
		return nil
	}

	if dinfo, derr := dstRoot.Lstat(dstName); derr == nil {
		if dinfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to write through destination symlink: %s", dstDisplay)
		}
		rep.Skipped = append(rep.Skipped, dstDisplay+" (already exists)")
		return nil
	} else if !errors.Is(derr, os.ErrNotExist) {
		return derr
	}

	if *remaining <= 0 {
		return fmt.Errorf("legacy migration file limit (%d) exceeded", maxLegacyMigrateFiles)
	}
	*remaining--

	in, err := srcRoot.OpenFile(srcName, os.O_RDONLY|noFollowNonBlockFlags, 0)
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			rep.Skipped = append(rep.Skipped, srcDisplay+" (symlink)")
			return nil
		}
		return err
	}
	defer in.Close()

	finfo, err := in.Stat()
	if err != nil {
		return err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return fmt.Errorf("legacy source file identity or type changed during open: %s", srcDisplay)
	}
	if finfo.Size() > maxLegacyMigrateFileBytes {
		rep.Skipped = append(rep.Skipped, srcDisplay+" (too large)")
		return nil
	}

	tmp, tmpName, err := createExclusiveTempInRoot(dstRoot, perm)
	if err != nil {
		return err
	}
	cleanup := func() { _ = dstRoot.Remove(tmpName) }

	n, err := io.Copy(tmp, io.LimitReader(in, maxLegacyMigrateFileBytes+1))
	if err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if n > maxLegacyMigrateFileBytes {
		_ = tmp.Close()
		cleanup()
		rep.Skipped = append(rep.Skipped, srcDisplay+" (too large)")
		return nil
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}

	// Atomic exclusive commit inside kernel-confined dstRoot: never overwrites
	// an existing or concurrently created Hexmoss file and never follows symlinks.
	if err := dstRoot.Link(tmpName, dstName); err != nil {
		cleanup()
		if errors.Is(err, os.ErrExist) {
			if dinfo, lerr := dstRoot.Lstat(dstName); lerr == nil && dinfo.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing to write through destination symlink: %s", dstDisplay)
			}
			rep.Skipped = append(rep.Skipped, dstDisplay+" (already exists)")
			return nil
		}
		return err
	}
	_ = dstRoot.Remove(tmpName)

	if isArchiveTrade {
		rep.ArchivedTrades = append(rep.ArchivedTrades, dstDisplay)
	} else {
		rep.Copied = append(rep.Copied, dstDisplay)
	}
	return nil
}
