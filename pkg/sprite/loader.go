package sprite

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LoadWarning records a non-fatal error encountered while loading a local custom theme.
type LoadWarning struct {
	Path string
	Err  error
}

// String formats a LoadWarning for user-facing diagnostics.
func (w LoadWarning) String() string {
	return fmt.Sprintf("%s: %v", w.Path, w.Err)
}

// LoadResult summarizes custom theme discovery across one or more directories.
type LoadResult struct {
	Loaded   []*Theme
	Warnings []LoadWarning
}

// DefaultCustomDirs returns the default search directories for local custom
// Terminal Buddy JSON themes, ordered from highest to lowest precedence:
//  1. ~/.gemini/antigravity-cli/buddies
//  2. ~/.config/agy/buddies
func DefaultCustomDirs() []string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return nil
	}
	return []string{
		filepath.Join(home, ".gemini", "antigravity-cli", "buddies"),
		filepath.Join(home, ".config", "agy", "buddies"),
	}
}

// DefaultPackDirs returns extra directories for declarative JSON species packs
// (respecting XDG_CONFIG_HOME and XDG_CACHE_HOME so migrated and forged packs
// under custom XDG roots are always discovered consistently).
func DefaultPackDirs() []string {
	home, _ := os.UserHomeDir()
	home = strings.TrimSpace(home)

	cfgRoot := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if cfgRoot == "" && home != "" {
		cfgRoot = filepath.Join(home, ".config")
	}
	cacheRoot := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME"))
	if cacheRoot == "" && home != "" {
		cacheRoot = filepath.Join(home, ".cache")
	}

	var dirs []string
	seen := make(map[string]bool)
	add := func(base string) {
		if base == "" {
			return
		}
		p := filepath.Join(base, "hexmoss", "packs")
		if !seen[p] {
			seen[p] = true
			dirs = append(dirs, p)
		}
	}
	add(cfgRoot)
	add(cacheRoot)
	return dirs
}

// LoadThemeBytes parses, validates, and normalizes a custom theme JSON payload.
func LoadThemeBytes(data []byte, sourcePath string) (*Theme, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("theme file is empty")
	}
	if len(data) > MaxThemeFileBytes {
		return nil, fmt.Errorf("theme file exceeds maximum size of %d bytes (%d bytes)", MaxThemeFileBytes, len(data))
	}

	var raw Theme
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("invalid theme JSON: %w", err)
	}
	raw.Source = SourceCustom
	raw.SourcePath = sourcePath

	norm, err := NormalizeTheme(&raw)
	if err != nil {
		return nil, err
	}
	return norm, nil
}

// LoadThemeFile reads and validates a single custom theme JSON file on disk.
// Rejects symlinks and non-regular files (e.g. FIFOs/devices) before opening.
func LoadThemeFile(path string) (*Theme, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("stat theme file: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symlinks are not allowed for theme file: %s", path)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("path is a directory, not a theme JSON file")
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("theme file must be a regular file (rejected special file: %s)", path)
	}
	if info.Size() > MaxThemeFileBytes {
		return nil, fmt.Errorf("theme file exceeds maximum size of %d bytes (%d bytes)", MaxThemeFileBytes, info.Size())
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open theme file: %w", err)
	}
	defer f.Close()

	finfo, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("fstat theme file: %w", err)
	}
	if !finfo.Mode().IsRegular() {
		return nil, fmt.Errorf("theme file must be a regular file: %s", path)
	}

	// Read at most MaxThemeFileBytes+1 bytes to defend against files growing mid-read.
	data, err := io.ReadAll(io.LimitReader(f, MaxThemeFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read theme file: %w", err)
	}
	if len(data) > MaxThemeFileBytes {
		return nil, fmt.Errorf("theme file exceeds maximum size of %d bytes", MaxThemeFileBytes)
	}

	return LoadThemeBytes(data, path)
}

// LoadCustomThemesFromDirs scans dirs for *.json theme files and validates each
// through the security sandbox. Earlier directories in dirs have higher precedence
// when two files declare the same theme name. Missing directories are skipped.
// Invalid JSON files produce warnings without aborting other valid themes.
func LoadCustomThemesFromDirs(dirs []string) LoadResult {
	var result LoadResult
	byName := make(map[string]*Theme)
	var order []string

	// Process directories in reverse order so higher-precedence (earlier) dirs
	// override lower-precedence (later) dirs cleanly.
	for i := len(dirs) - 1; i >= 0; i-- {
		dir := strings.TrimSpace(dirs[i])
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			result.Warnings = append(result.Warnings, LoadWarning{
				Path: dir,
				Err:  fmt.Errorf("read directory: %w", err),
			})
			continue
		}

		// Sort filenames deterministically.
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			if strings.HasSuffix(strings.ToLower(entry.Name()), ".json") {
				names = append(names, entry.Name())
			}
		}
		sort.Strings(names)

		for _, name := range names {
			fullPath := filepath.Join(dir, name)
			theme, loadErr := LoadThemeFile(fullPath)
			if loadErr != nil {
				result.Warnings = append(result.Warnings, LoadWarning{
					Path: fullPath,
					Err:  loadErr,
				})
				continue
			}
			// Only honor local_alias when the receiver explicitly stored the file
			// under `<local_alias>.json` so a dropped/foreign pack cannot remap an
			// unrelated species slug via an unsigned local_alias field.
			if theme.LocalAlias != "" {
				stem := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
				if stem != theme.LocalAlias {
					theme.LocalAlias = ""
				}
			}
			key := theme.EffectiveSlug()
			if _, exists := byName[key]; !exists {
				order = append(order, key)
			}
			byName[key] = theme
		}
	}

	sort.Strings(order)
	result.Loaded = make([]*Theme, 0, len(order))
	for _, name := range order {
		result.Loaded = append(result.Loaded, byName[name])
	}
	return result
}

// LoadCustomThemesIntoRegistry discovers local custom themes from dirs and
// registers every valid theme into reg.
func LoadCustomThemesIntoRegistry(reg *Registry, dirs []string) LoadResult {
	res := LoadCustomThemesFromDirs(dirs)
	if reg == nil {
		return res
	}
	var registered []*Theme
	for _, t := range res.Loaded {
		if err := reg.Register(t); err != nil {
			res.Warnings = append(res.Warnings, LoadWarning{
				Path: t.SourcePath,
				Err:  err,
			})
			continue
		}
		registered = append(registered, t)
	}
	res.Loaded = registered
	return res
}
