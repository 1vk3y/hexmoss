package sprite

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	EnvDLCDir            = "HEXMOSS_DLC_DIR"
	DLCManifestFilename  = "dlc-manifest.json"
	MaxDLCManifestBytes  = 64 * 1024
	MaxDLCArchiveBytes   = 16 * 1024 * 1024 // 16 MiB total extracted safety cap
	MaxDLCFilesPerBundle = 128
)

// DefaultDLCDir resolves ~/.config/hexmoss/dlc (respecting HEXMOSS_DLC_DIR and XDG_CONFIG_HOME).
func DefaultDLCDir() string {
	if env := strings.TrimSpace(os.Getenv(EnvDLCDir)); env != "" {
		return env
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "hexmoss", "dlc")
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		return filepath.Join(home, ".config", "hexmoss", "dlc")
	}
	return filepath.Join(os.TempDir(), "hexmoss-dlc")
}

// LoadDLCManifestFile reads and validates a single dlc-manifest.json file,
// rejecting symlinks and non-regular files (e.g. FIFOs/devices) before opening.
func LoadDLCManifestFile(path string) (*DLCManifest, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("stat dlc manifest: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symlinks are not allowed for dlc manifest: %s", path)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("dlc manifest path is a directory")
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("dlc manifest must be a regular file: %s", path)
	}
	if info.Size() > MaxDLCManifestBytes {
		return nil, fmt.Errorf("dlc manifest exceeds %d bytes", MaxDLCManifestBytes)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open dlc manifest: %w", err)
	}
	defer f.Close()

	finfo, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("fstat dlc manifest: %w", err)
	}
	if !finfo.Mode().IsRegular() {
		return nil, fmt.Errorf("dlc manifest must be a regular file: %s", path)
	}

	data, err := io.ReadAll(io.LimitReader(f, MaxDLCManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read dlc manifest: %w", err)
	}
	if len(data) > MaxDLCManifestBytes {
		return nil, fmt.Errorf("dlc manifest exceeds %d bytes", MaxDLCManifestBytes)
	}
	return parseAndValidateDLCManifestBytes(data)
}

func parseAndValidateDLCManifestBytes(data []byte) (*DLCManifest, error) {
	if len(data) > MaxDLCManifestBytes {
		return nil, fmt.Errorf("dlc manifest exceeds %d bytes", MaxDLCManifestBytes)
	}
	var m DLCManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse dlc manifest: %w", err)
	}
	if err := ValidateDLCManifest(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

// LoadDLCDir loads and validates a single unpacked DLC folder containing dlc-manifest.json.
func LoadDLCDir(dir string, enabled bool) (*InstalledDLC, error) {
	manifestPath := filepath.Join(dir, DLCManifestFilename)
	m, err := LoadDLCManifestFile(manifestPath)
	if err != nil {
		return nil, err
	}

	inst := &InstalledDLC{
		Manifest: m,
		Dir:      dir,
		Enabled:  enabled,
	}

	// Collect pack paths from manifest (or auto-discover packs/*.json & eggs/*.json if omitted).
	relFiles := make([]string, 0, len(m.SpeciesFiles)+len(m.EggFiles))
	if len(m.SpeciesFiles) > 0 || len(m.EggFiles) > 0 {
		relFiles = append(relFiles, m.SpeciesFiles...)
		relFiles = append(relFiles, m.EggFiles...)
	} else {
		for _, sub := range []string{"packs", "eggs"} {
			entries, rerr := os.ReadDir(filepath.Join(dir, sub))
			if rerr != nil {
				continue
			}
			for _, e := range entries {
				if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
					relFiles = append(relFiles, filepath.Join(sub, e.Name()))
				}
			}
		}
		sort.Strings(relFiles)
	}

	seen := make(map[string]bool, len(relFiles))
	for _, rel := range relFiles {
		clean := filepath.Clean(strings.TrimSpace(rel))
		if seen[clean] {
			continue
		}
		seen[clean] = true
		full := filepath.Join(dir, clean)
		th, lerr := LoadThemeFile(full)
		if lerr != nil {
			inst.Warnings = append(inst.Warnings, LoadWarning{Path: full, Err: lerr})
			continue
		}
		th.DLCPack = m.ID
		// DLC packs must never declare local_alias to remap another species slug.
		th.LocalAlias = ""
		inst.Themes = append(inst.Themes, th)
		if th.IsEgg() {
			inst.Eggs = append(inst.Eggs, th.Name)
		} else {
			inst.Species = append(inst.Species, th.Name)
		}
	}
	return inst, nil
}

// DiscoverDLCs scans dlcDir for installed expansion folders (`<dlcDir>/<id>/dlc-manifest.json`).
func DiscoverDLCs(dlcDir string, disabledIDs []string) ([]*InstalledDLC, []LoadWarning) {
	if strings.TrimSpace(dlcDir) == "" {
		return nil, nil
	}
	disabled := make(map[string]bool, len(disabledIDs))
	for _, id := range disabledIDs {
		if s := strings.ToLower(strings.TrimSpace(id)); s != "" {
			disabled[s] = true
		}
	}

	entries, err := os.ReadDir(dlcDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []LoadWarning{{Path: dlcDir, Err: fmt.Errorf("read dlc dir: %w", err)}}
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	var installed []*InstalledDLC
	var warnings []LoadWarning
	for _, name := range names {
		subDir := filepath.Join(dlcDir, name)
		manifestPath := filepath.Join(subDir, DLCManifestFilename)
		if _, statErr := os.Stat(manifestPath); errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		// Peek manifest ID to check disabled map reliably even if folder name differs in case.
		m, merr := LoadDLCManifestFile(manifestPath)
		if merr != nil {
			warnings = append(warnings, LoadWarning{Path: manifestPath, Err: merr})
			continue
		}
		isEnabled := !disabled[m.ID]
		inst, lerr := LoadDLCDir(subDir, isEnabled)
		if lerr != nil {
			warnings = append(warnings, LoadWarning{Path: subDir, Err: lerr})
			continue
		}
		warnings = append(warnings, inst.Warnings...)
		installed = append(installed, inst)
	}
	return installed, warnings
}

// LoadDLCsIntoRegistry discovers DLC bundles in dlcDir and registers all enabled
// DLC manifests and sandbox-validated species/egg packs into reg.
func LoadDLCsIntoRegistry(reg *Registry, dlcDir string, disabledIDs []string) ([]*InstalledDLC, []LoadWarning) {
	dlcs, warnings := DiscoverDLCs(dlcDir, disabledIDs)
	if reg == nil {
		return dlcs, warnings
	}
	for _, inst := range dlcs {
		if !inst.Enabled {
			continue
		}
		reg.RegisterDLC(inst.Manifest)
		for _, th := range inst.Themes {
			if err := reg.Register(th); err != nil {
				warnings = append(warnings, LoadWarning{Path: th.SourcePath, Err: err})
			}
		}
	}
	return dlcs, warnings
}

// InstallDLCBundle validates and installs a `.hexmossdlc.zip` archive OR an
// unpacked DLC folder into `<dlcDir>/<manifest.id>/` atomically.
// Strictly blocks Zip Slip, symlinks, executables, and sandbox-invalid packs.
func InstallDLCBundle(sourcePath, dlcDir string) (*InstalledDLC, error) {
	if strings.TrimSpace(sourcePath) == "" {
		return nil, fmt.Errorf("dlc source path is empty")
	}
	if strings.TrimSpace(dlcDir) == "" {
		dlcDir = DefaultDLCDir()
	}
	info, err := os.Stat(sourcePath)
	if err != nil {
		return nil, fmt.Errorf("stat dlc source: %w", err)
	}

	if err := os.MkdirAll(dlcDir, 0700); err != nil {
		return nil, fmt.Errorf("create dlc dir: %w", err)
	}
	stageDir, err := os.MkdirTemp(dlcDir, ".dlc-install-*")
	if err != nil {
		return nil, fmt.Errorf("create dlc staging dir: %w", err)
	}
	defer os.RemoveAll(stageDir)

	if info.IsDir() {
		if err := copyAllowedDLCFiles(sourcePath, stageDir); err != nil {
			return nil, err
		}
	} else {
		if err := extractSafeDLCZip(sourcePath, stageDir); err != nil {
			return nil, err
		}
	}

	// Validate staged manifest AND every single referenced pack BEFORE committing!
	inst, err := LoadDLCDir(stageDir, true)
	if err != nil {
		return nil, fmt.Errorf("validate staged dlc: %w", err)
	}
	if len(inst.Warnings) > 0 {
		return nil, fmt.Errorf("dlc pack sandbox validation failed: %s", inst.Warnings[0].String())
	}
	if len(inst.Themes) == 0 {
		return nil, fmt.Errorf("dlc %q contains no valid species or egg packs", inst.Manifest.ID)
	}

	dstDir := filepath.Join(dlcDir, inst.Manifest.ID)
	backupDir := ""
	if _, statErr := os.Stat(dstDir); statErr == nil {
		backupDir = dstDir + ".bak-tmp"
		_ = os.RemoveAll(backupDir)
		if rerr := os.Rename(dstDir, backupDir); rerr != nil {
			return nil, fmt.Errorf("replace existing dlc %q: %w", inst.Manifest.ID, rerr)
		}
	}
	if err := os.Rename(stageDir, dstDir); err != nil {
		if backupDir != "" {
			_ = os.Rename(backupDir, dstDir)
		}
		return nil, fmt.Errorf("commit dlc %q: %w", inst.Manifest.ID, err)
	}
	if backupDir != "" {
		_ = os.RemoveAll(backupDir)
	}
	return LoadDLCDir(dstDir, true)
}

// PackageDLCDirToZip validates a DLC folder and packages allowed files
// (`dlc-manifest.json`, `.json`, `.sig`, `.md`, `.txt`) into a clean `.hexmossdlc.zip`.
// Existing regular destination files are replaced atomically; symlink targets are rejected.
func PackageDLCDirToZip(srcDir, outZipPath string) (*DLCManifest, error) {
	return PackageDLCDirToZipWithOptions(srcDir, outZipPath, true)
}

// openVerifiedRootDir opens srcDir as a kernel-confined *os.Root and verifies
// via os.SameFile(lstat, fstat) that the opened directory FD matches the
// non-symlink directory inspected by Lstat (closing the Lstat -> OpenRoot swap
// window on concurrently writable parent directories).
func openVerifiedRootDir(srcDir string) (*os.Root, error) {
	linfo, err := os.Lstat(srcDir)
	if err != nil {
		return nil, fmt.Errorf("stat dlc source dir: %w", err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symlinks are forbidden as dlc source directory: %s", srcDir)
	}
	if !linfo.IsDir() {
		return nil, fmt.Errorf("dlc source path is not a directory: %s", srcDir)
	}
	root, err := os.OpenRoot(srcDir)
	if err != nil {
		return nil, fmt.Errorf("open dlc root dir: %w", err)
	}
	rinfo, serr := root.Stat(".")
	if serr != nil || !rinfo.IsDir() || !os.SameFile(linfo, rinfo) {
		_ = root.Close()
		return nil, fmt.Errorf("dlc source directory identity changed during open (possible symlink swap rejected): %s", srcDir)
	}
	return root, nil
}

// PackageDLCDirToZipWithOptions validates a DLC folder and atomically packages
// allowed regular files into outZipPath without ever truncating a target prior
// to full validation, opening non-regular files (such as FIFOs), or writing
// through symlinks. When overwrite is false, the final archive is committed via
// atomic exclusive link so concurrent writers cannot be clobbered.
func PackageDLCDirToZipWithOptions(srcDir, outZipPath string, overwrite bool) (*DLCManifest, error) {
	if strings.TrimSpace(srcDir) == "" {
		return nil, fmt.Errorf("dlc source directory is empty")
	}
	if strings.TrimSpace(outZipPath) == "" {
		return nil, fmt.Errorf("output zip path is empty")
	}

	// Refuse writing through an existing symlink or clobbering an existing file unless overwrite=true.
	if st, lerr := os.Lstat(outZipPath); lerr == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing to write dlc archive through symlink: %s", outZipPath)
		}
		if st.IsDir() {
			return nil, fmt.Errorf("output path is a directory: %s", outZipPath)
		}
		if !overwrite {
			return nil, fmt.Errorf("output archive already exists: %s (pass --force to overwrite)", outZipPath)
		}
	} else if !errors.Is(lerr, os.ErrNotExist) {
		return nil, fmt.Errorf("stat output path: %w", lerr)
	}

	// 1. Open srcDir via kernel-confined os.OpenRoot, verify opened root FD
	//    matches non-symlink Lstat identity via os.SameFile, and walk+read every
	//    allowed file ONCE via non-blocking O_NOFOLLOW open + fstat regular check!
	root, err := openVerifiedRootDir(srcDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	var files []string
	var totalBytes int64
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if rel == "." {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlinks are forbidden inside dlc bundles: %s", rel)
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("non-regular file is forbidden inside dlc bundles: %s", rel)
		}
		if strings.HasPrefix(d.Name(), ".") || !isAllowedDLCFileExt(rel) {
			return nil
		}
		if len(files)+1 > MaxDLCFilesPerBundle {
			return fmt.Errorf("dlc exceeds maximum file count (%d)", MaxDLCFilesPerBundle)
		}
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		totalBytes += info.Size()
		if totalBytes > MaxDLCArchiveBytes {
			return fmt.Errorf("dlc exceeds maximum bundle size (%d bytes)", MaxDLCArchiveBytes)
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)

	fileBytes := make(map[string][]byte, len(files))
	var readBytes int64
	for _, rel := range files {
		remaining := MaxDLCArchiveBytes - readBytes
		data, rerr := readConfinedRegularFile(root, rel, remaining)
		if rerr != nil {
			return nil, rerr
		}
		readBytes += int64(len(data))
		fileBytes[rel] = data
	}

	// 3. Validate manifest & every referenced species/egg pack directly from the exact
	//    bytes read above.
	manifestRaw, ok := fileBytes[DLCManifestFilename]
	if !ok {
		return nil, fmt.Errorf("missing %s in dlc bundle", DLCManifestFilename)
	}
	manifest, err := parseAndValidateDLCManifestBytes(manifestRaw)
	if err != nil {
		return nil, err
	}

	packRels := make([]string, 0, len(manifest.SpeciesFiles)+len(manifest.EggFiles))
	if len(manifest.SpeciesFiles) > 0 || len(manifest.EggFiles) > 0 {
		packRels = append(packRels, manifest.SpeciesFiles...)
		packRels = append(packRels, manifest.EggFiles...)
	} else {
		for _, rel := range files {
			if (strings.HasPrefix(rel, "packs/") || strings.HasPrefix(rel, "eggs/")) &&
				strings.HasSuffix(strings.ToLower(rel), ".json") {
				packRels = append(packRels, rel)
			}
		}
	}
	seenPacks := make(map[string]bool, len(packRels))
	validThemes := 0
	for _, rel := range packRels {
		clean := filepath.ToSlash(filepath.Clean(strings.TrimSpace(rel)))
		if seenPacks[clean] {
			continue
		}
		seenPacks[clean] = true
		rawPack, exists := fileBytes[clean]
		if !exists {
			return nil, fmt.Errorf("dlc validation warning: referenced pack %q not found in bundle", clean)
		}
		if len(rawPack) > MaxThemeFileBytes {
			return nil, fmt.Errorf("dlc validation warning: pack %q exceeds %d bytes", clean, MaxThemeFileBytes)
		}
		th, lerr := LoadThemeBytes(rawPack, clean)
		if lerr != nil {
			return nil, fmt.Errorf("dlc validation warning: %s: %w", clean, lerr)
		}
		if strings.TrimSpace(th.LocalAlias) != "" {
			return nil, fmt.Errorf("dlc validation warning: %s must not declare local_alias", clean)
		}
		validThemes++
	}
	if validThemes == 0 {
		return nil, fmt.Errorf("dlc %q has no valid packs to bundle", manifest.ID)
	}

	// 4. Write validated bytes into a private temp archive in outDir and commit atomically.
	outDir := filepath.Dir(outZipPath)
	if outDir == "" {
		outDir = "."
	}
	if err := os.MkdirAll(outDir, 0755); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(outDir, ".hexmossdlc-pack-*.tmp")
	if err != nil {
		return nil, err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }

	zw := zip.NewWriter(tmp)
	for _, rel := range files {
		w, cerr := zw.Create(rel)
		if cerr != nil {
			_ = zw.Close()
			_ = tmp.Close()
			cleanup()
			return nil, cerr
		}
		if _, werr := w.Write(fileBytes[rel]); werr != nil {
			_ = zw.Close()
			_ = tmp.Close()
			cleanup()
			return nil, werr
		}
	}
	if err := zw.Close(); err != nil {
		_ = tmp.Close()
		cleanup()
		return nil, err
	}
	if err := tmp.Chmod(0644); err != nil {
		_ = tmp.Close()
		cleanup()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return nil, err
	}

	if !overwrite {
		// Atomic exclusive commit: POSIX link(2) fails with EEXIST if any file
		// or symlink appeared at outZipPath concurrently, never clobbering it.
		if err := os.Link(tmpName, outZipPath); err != nil {
			cleanup()
			if errors.Is(err, os.ErrExist) {
				return nil, fmt.Errorf("output archive already exists: %s (pass --force to overwrite)", outZipPath)
			}
			return nil, err
		}
		_ = os.Remove(tmpName)
		return manifest, nil
	}

	// Re-check target symlink right before overwrite commit.
	if st, lerr := os.Lstat(outZipPath); lerr == nil && st.Mode()&os.ModeSymlink != 0 {
		cleanup()
		return nil, fmt.Errorf("refusing to overwrite symlink: %s", outZipPath)
	}
	if err := os.Rename(tmpName, outZipPath); err != nil {
		cleanup()
		return nil, err
	}
	return manifest, nil
}

// RemoveDLC safely removes an installed DLC directory from dlcDir.
func RemoveDLC(dlcDir, id string) error {
	cleanID := strings.ToLower(strings.TrimSpace(id))
	if err := ValidateThemeName(cleanID); err != nil {
		return fmt.Errorf("invalid dlc id %q: %w", id, err)
	}
	if strings.TrimSpace(dlcDir) == "" {
		dlcDir = DefaultDLCDir()
	}
	target := filepath.Join(dlcDir, cleanID)
	if _, err := os.Stat(target); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("dlc %q is not installed", cleanID)
		}
		return err
	}
	return os.RemoveAll(target)
}

func isAllowedDLCFileExt(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".json", ".sig", ".md", ".txt":
		return true
	default:
		return false
	}
}

// readConfinedRegularFile opens rel strictly inside root with O_NONBLOCK and
// os.Root's O_NOFOLLOW confinement, verifies fstat reports a regular file (never
// blocking on a swapped-in FIFO or following a symlink), and reads <= maxBytes.
func readConfinedRegularFile(root *os.Root, rel string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, fmt.Errorf("dlc exceeds maximum bundle size (%d bytes)", MaxDLCArchiveBytes)
	}
	linfo, lerr := root.Lstat(rel)
	if lerr != nil {
		return nil, fmt.Errorf("lstat %s: %w", rel, lerr)
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symlinks are forbidden inside dlc bundles: %s", rel)
	}
	if !linfo.Mode().IsRegular() {
		return nil, fmt.Errorf("non-regular file is forbidden inside dlc bundles: %s", rel)
	}
	sf, oerr := root.OpenFile(rel, os.O_RDONLY|nonBlockOpenFlag, 0)
	if oerr != nil {
		return nil, fmt.Errorf("open %s: %w", rel, oerr)
	}
	defer sf.Close()

	sinfo, serr := sf.Stat()
	if serr != nil || !sinfo.Mode().IsRegular() {
		return nil, fmt.Errorf("non-regular file rejected: %s", rel)
	}
	data, rerr := io.ReadAll(io.LimitReader(sf, maxBytes+1))
	if rerr != nil {
		return nil, fmt.Errorf("read %s: %w", rel, rerr)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("dlc exceeds maximum bundle size (%d bytes)", MaxDLCArchiveBytes)
	}
	return data, nil
}

func copyAllowedDLCFiles(srcDir, dstDir string) error {
	root, err := openVerifiedRootDir(srcDir)
	if err != nil {
		return err
	}
	defer root.Close()

	var totalBytes int64
	var fileCount int
	return fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if rel == "." {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlinks are not allowed in dlc directory: %s", rel)
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("non-regular files are not allowed in dlc directory: %s", rel)
		}
		if strings.HasPrefix(d.Name(), ".") || !isAllowedDLCFileExt(rel) {
			return nil
		}
		fileCount++
		if fileCount > MaxDLCFilesPerBundle {
			return fmt.Errorf("dlc exceeds maximum file count (%d)", MaxDLCFilesPerBundle)
		}
		remaining := MaxDLCArchiveBytes - totalBytes
		data, rerr := readConfinedRegularFile(root, rel, remaining)
		if rerr != nil {
			return rerr
		}
		totalBytes += int64(len(data))
		dst := filepath.Join(dstDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0600)
	})
}

func extractSafeDLCZip(zipPath, dstDir string) error {
	zinfo, err := os.Lstat(zipPath)
	if err != nil {
		return fmt.Errorf("stat dlc archive: %w", err)
	}
	if zinfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to open symlink dlc archive: %s", zipPath)
	}
	if !zinfo.Mode().IsRegular() {
		return fmt.Errorf("dlc archive must be a regular file: %s", zipPath)
	}
	if zinfo.Size() > MaxDLCArchiveBytes {
		return fmt.Errorf("dlc archive file exceeds %d bytes", MaxDLCArchiveBytes)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open dlc archive: %w", err)
	}
	defer zr.Close()

	if len(zr.File) > MaxDLCFilesPerBundle {
		return fmt.Errorf("dlc archive contains %d entries (max %d)", len(zr.File), MaxDLCFilesPerBundle)
	}

	// Support archives that wrap everything in a single top-level folder (e.g. insect_micro/dlc-manifest.json).
	stripPrefix := ""
	hasRootManifest := false
	for _, zf := range zr.File {
		clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(zf.Name)), "./")
		if clean == DLCManifestFilename {
			hasRootManifest = true
			break
		}
	}
	if !hasRootManifest {
		for _, zf := range zr.File {
			clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(zf.Name)), "./")
			parts := strings.Split(clean, "/")
			if len(parts) == 2 && parts[1] == DLCManifestFilename && parts[0] != "" && parts[0] != ".." {
				stripPrefix = parts[0] + "/"
				break
			}
		}
	}

	var totalExtracted int64
	cleanDst := filepath.Clean(dstDir) + string(os.PathSeparator)

	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		if zf.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("forbidden symlink in dlc archive: %s", zf.Name)
		}
		rawName := filepath.ToSlash(zf.Name)
		if strings.Contains(rawName, "\x00") || strings.HasPrefix(rawName, "/") || strings.Contains(rawName, `\`) {
			return fmt.Errorf("unsafe archive entry path %q", zf.Name)
		}
		if stripPrefix != "" {
			if !strings.HasPrefix(rawName, stripPrefix) {
				continue
			}
			rawName = strings.TrimPrefix(rawName, stripPrefix)
		}
		rel := filepath.Clean(filepath.FromSlash(rawName))
		if rel == "." || rel == "" || filepath.IsAbs(rel) || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("zip-slip path blocked in dlc archive: %q", zf.Name)
		}
		if strings.HasPrefix(filepath.Base(rel), ".") || strings.HasPrefix(rawName, "__MACOSX/") {
			continue
		}
		if !isAllowedDLCFileExt(rel) {
			return fmt.Errorf("disallowed file type in dlc archive: %q (only .json/.sig/.md/.txt permitted)", zf.Name)
		}
		targetPath := filepath.Join(dstDir, rel)
		if !strings.HasPrefix(filepath.Clean(targetPath), cleanDst) {
			return fmt.Errorf("zip-slip path blocked: %q", zf.Name)
		}
		if err := os.MkdirAll(filepath.Dir(targetPath), 0700); err != nil {
			return err
		}

		rc, err := zf.Open()
		if err != nil {
			return err
		}
		remaining := MaxDLCArchiveBytes - totalExtracted
		if remaining <= 0 {
			_ = rc.Close()
			return fmt.Errorf("dlc archive exceeds maximum extracted size (%d bytes)", MaxDLCArchiveBytes)
		}
		data, err := io.ReadAll(io.LimitReader(rc, remaining+1))
		_ = rc.Close()
		if err != nil {
			return err
		}
		totalExtracted += int64(len(data))
		if totalExtracted > MaxDLCArchiveBytes {
			return fmt.Errorf("dlc archive exceeds maximum extracted size (%d bytes)", MaxDLCArchiveBytes)
		}
		if err := os.WriteFile(targetPath, data, 0600); err != nil {
			return err
		}
	}
	return nil
}
