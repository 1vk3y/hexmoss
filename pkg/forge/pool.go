package forge

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/1vk3y/hexmoss/pkg/sprite"
)

const PoolIndexVersion = 1

// PoolIndex is the zero-ops static JSON index schema (`pool-index.json`) for
// Community Egg Pools hostable on GitHub Pages, raw Git, or any static bucket.
type PoolIndex struct {
	Version     int         `json:"version"`
	Name        string      `json:"name"`
	Description string      `json:"description,omitempty"`
	UpdatedAt   string      `json:"updated_at"`
	Entries     []PoolEntry `json:"entries"`
}

// PoolEntry describes one community-created species eligible for Mystery Egg hatching.
type PoolEntry struct {
	Name        string              `json:"name"`
	DisplayName string              `json:"display_name"`
	Element     string              `json:"element"`
	Locomotion  string              `json:"locomotion"`
	Weight      int                 `json:"weight"`
	GenomeHash  string              `json:"genome_hash,omitempty"`
	Creator     *sprite.CreatorMeta `json:"creator,omitempty"`
	PackFile    string              `json:"pack_file"` // relative filename or HTTPS URL
	SHA256      string              `json:"sha256"`
}

// SaveThemePack writes a validated species pack JSON atomically to targetPath,
// omitting redundant derived fields (such as compiled text Lines on pixel frames
// and duplicated top-level States when Evolutions are present) to keep 3-stage
// 32x32 packs compact and well below MaxThemeFileBytes.
func SaveThemePack(targetPath string, t *sprite.Theme) error {
	if _, err := sprite.NormalizeTheme(t); err != nil {
		return fmt.Errorf("refusing to save invalid theme pack: %w", err)
	}
	clean := stripDerivedForSave(t)
	data, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return err
	}
	// Fall back to compact JSON for dense multi-stage 32x32 packs so indentation
	// never bloats them past the sandbox byte cap.
	if len(data) > 128*1024 {
		data, err = json.Marshal(clean)
		if err != nil {
			return err
		}
	}
	data = append(data, '\n')
	if len(data) > sprite.MaxThemeFileBytes {
		return fmt.Errorf("serialized pack is %d bytes (exceeds sandbox limit %d)", len(data), sprite.MaxThemeFileBytes)
	}
	dir := filepath.Dir(targetPath)
	baseName := filepath.Base(targetPath)
	if baseName == "" || baseName == "." || baseName == ".." || strings.ContainsAny(baseName, `/\`) {
		return fmt.Errorf("invalid pack target filename: %q", targetPath)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// Fail closed: MUST open dir as *os.Root and acquire kernel flock (.packs.lock)
	// before creating or replacing any target pack file (never bypass lock on EACCES!).
	root, rerr := os.OpenRoot(dir)
	if rerr != nil {
		return fmt.Errorf("open pack directory %s for locking: %w", dir, rerr)
	}
	defer root.Close()
	unlock, lerr := acquirePackUpgradeLock(root)
	if lerr != nil {
		return lerr
	}
	defer unlock()

	var (
		tmp     *os.File
		tmpName string
	)
	var rnd [8]byte
	for attempt := 0; attempt < 16; attempt++ {
		if _, err := rand.Read(rnd[:]); err != nil {
			return err
		}
		cand := ".pack-" + hex.EncodeToString(rnd[:]) + ".tmp"
		tf, terr := root.OpenFile(cand, os.O_RDWR|os.O_CREATE|os.O_EXCL|noFollowFlag, 0644)
		if terr == nil {
			tmp = tf
			tmpName = cand
			break
		}
		if errors.Is(terr, os.ErrExist) {
			continue
		}
		return terr
	}
	if tmp == nil {
		return fmt.Errorf("failed to create temporary pack file in %s", dir)
	}
	cleanup := func() { _ = root.Remove(tmpName) }
	if err := tmp.Chmod(0644); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := root.Rename(tmpName, baseName); err != nil {
		cleanup()
		return err
	}
	return nil
}

func stripDerivedForSave(t *sprite.Theme) *sprite.Theme {
	cp := *t
	stripStates := func(src map[sprite.BuddyState]sprite.StateAnimation) map[sprite.BuddyState]sprite.StateAnimation {
		if len(src) == 0 {
			return nil
		}
		out := make(map[sprite.BuddyState]sprite.StateAnimation, len(src))
		for st, anim := range src {
			frames := make([]sprite.Frame, 0, len(anim.Frames))
			for _, fr := range anim.Frames {
				fcp := fr
				if len(fcp.Pixels) > 0 {
					fcp.Lines = nil
				}
				frames = append(frames, fcp)
			}
			out[st] = sprite.StateAnimation{FPS: anim.FPS, Frames: frames}
		}
		return out
	}
	if len(t.Evolutions) > 0 {
		cp.States = nil
		cp.Evolutions = make([]sprite.EvolutionStage, 0, len(t.Evolutions))
		for _, ev := range t.Evolutions {
			ecp := ev
			ecp.States = stripStates(ev.States)
			cp.Evolutions = append(cp.Evolutions, ecp)
		}
	} else {
		cp.States = stripStates(t.States)
	}
	return &cp
}

// RegisterPackFile validates srcPath through the sandbox and installs it into packsDir.
func RegisterPackFile(srcPath, packsDir string) (*sprite.Theme, string, error) {
	theme, err := sprite.LoadThemeFile(srcPath)
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(packsDir) == "" {
		packsDir = DefaultUserPacksDir()
	}
	dstPath := filepath.Join(packsDir, theme.Name+".json")
	if err := SaveThemePack(dstPath, theme); err != nil {
		return nil, "", err
	}
	return theme, dstPath, nil
}

// BuildPoolIndex scans a directory of validated *.json species packs and builds
// a deterministic pool-index.json ready to publish to a shared Git / static egg pool.
func BuildPoolIndex(dir, poolName, description string) (*PoolIndex, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	idx := &PoolIndex{
		Version:     PoolIndexVersion,
		Name:        poolName,
		Description: description,
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	if idx.Name == "" {
		idx.Name = "hexmoss-community-egg-pool"
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		if strings.EqualFold(e.Name(), "pool-index.json") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)

	for _, name := range names {
		full := filepath.Join(dir, name)
		raw, rerr := os.ReadFile(full)
		if rerr != nil {
			continue
		}
		th, terr := sprite.LoadThemeBytes(raw, full)
		if terr != nil || th.IsEgg() {
			continue
		}
		sum := sha256.Sum256(raw)
		idx.Entries = append(idx.Entries, PoolEntry{
			Name:        th.Name,
			DisplayName: th.DisplayName,
			Element:     th.Element,
			Locomotion:  th.LocomotionForStage(1),
			Weight:      100,
			GenomeHash:  th.GenomeHash,
			Creator:     th.Creator,
			PackFile:    name,
			SHA256:      hex.EncodeToString(sum[:]),
		})
	}
	return idx, nil
}

// SyncPoolSource downloads or copies validated species packs listed in a local
// or HTTPS pool-index.json into packsDir, verifying SHA-256 and sandbox rules.
func SyncPoolSource(source, packsDir string, client *http.Client) (installed []string, warnings []string, err error) {
	if strings.TrimSpace(packsDir) == "" {
		packsDir = DefaultUserPacksDir()
	}
	if client == nil {
		client = &http.Client{
			Timeout:       30 * time.Second,
			CheckRedirect: safePoolCheckRedirect,
		}
	} else if client.CheckRedirect == nil {
		cloned := *client
		cloned.CheckRedirect = safePoolCheckRedirect
		client = &cloned
	}

	rawIdx, isHTTP, baseRef, err := readSourceBytes(source, client, true, "")
	if err != nil {
		return nil, nil, fmt.Errorf("read pool index %q: %w", source, err)
	}
	var idx PoolIndex
	if err := json.Unmarshal(rawIdx, &idx); err != nil {
		return nil, nil, fmt.Errorf("parse pool-index.json: %w", err)
	}

	for _, entry := range idx.Entries {
		if strings.TrimSpace(entry.PackFile) == "" {
			continue
		}
		packRef, rerr := resolvePackRefStrict(baseRef, entry.PackFile, isHTTP)
		if rerr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: rejected pack_file: %v", entry.Name, rerr))
			continue
		}
		rawPack, _, _, perr := readSourceBytes(packRef, client, !isHTTP, baseRef)
		if perr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: fetch failed: %v", entry.Name, perr))
			continue
		}
		if entry.SHA256 != "" {
			sum := sha256.Sum256(rawPack)
			got := hex.EncodeToString(sum[:])
			if !strings.EqualFold(got, entry.SHA256) {
				warnings = append(warnings, fmt.Sprintf("%s: sha256 mismatch (expected %s, got %s)", entry.Name, entry.SHA256, got))
				continue
			}
		}
		th, terr := sprite.LoadThemeBytes(rawPack, packRef)
		if terr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: sandbox rejected: %v", entry.Name, terr))
			continue
		}
		// Never honor a remote pack's self-declared local_alias (receiver-only field).
		th.LocalAlias = ""
		dst := filepath.Join(packsDir, th.Name+".json")
		if serr := SaveThemePack(dst, th); serr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: save failed: %v", entry.Name, serr))
			continue
		}
		installed = append(installed, th.Name)
	}
	return installed, warnings, nil
}

func validateRemotePoolURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("invalid URL %q", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "https" {
		return u, nil
	}
	if scheme == "http" && isLoopbackHost(u.Hostname()) {
		return u, nil
	}
	return nil, fmt.Errorf("remote pool only allows https URLs (rejected %q)", raw)
}

func safePoolCheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return fmt.Errorf("stopped after 3 redirects")
	}
	if _, err := validateRemotePoolURL(req.URL.String()); err != nil {
		return err
	}
	if len(via) > 0 {
		orig := via[0].URL
		if strings.EqualFold(orig.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("refusing https->http redirect")
		}
		if !sameOrigin(orig, req.URL) {
			return fmt.Errorf("refusing cross-origin redirect for remote pool (%s -> %s)", orig.Host, req.URL.Host)
		}
	}
	return nil
}

func readBoundedRegularFile(path string, maxBytes int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("symlinks are not allowed: %s", path)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	finfo, err := f.Stat()
	if err != nil || !finfo.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file: %s", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("file exceeds %d bytes", maxBytes)
	}
	return data, nil
}

func readSourceBytes(ref string, client *http.Client, allowLocal bool, confineDir string) ([]byte, bool, string, error) {
	trimmed := strings.TrimSpace(ref)
	if strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://") {
		u, err := validateRemotePoolURL(trimmed)
		if err != nil {
			return nil, true, "", err
		}
		resp, err := client.Get(u.String())
		if err != nil {
			return nil, true, "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return nil, true, "", fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, sprite.MaxThemeFileBytes+1))
		if err != nil {
			return nil, true, "", err
		}
		if len(data) > sprite.MaxThemeFileBytes {
			return nil, true, "", fmt.Errorf("remote payload exceeds %d bytes", sprite.MaxThemeFileBytes)
		}
		base := u.String()
		if slash := strings.LastIndexByte(base, '/'); slash >= 0 {
			base = base[:slash+1]
		}
		return data, true, base, nil
	}
	if !allowLocal {
		return nil, false, "", fmt.Errorf("remote pool index may not reference local file %q", trimmed)
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "file://") {
		return nil, false, "", fmt.Errorf("file:// URIs are not allowed")
	}
	if confineDir != "" {
		realBase, err := filepath.EvalSymlinks(confineDir)
		if err != nil {
			return nil, false, "", fmt.Errorf("resolve local pool dir: %w", err)
		}
		realTarget, err := filepath.EvalSymlinks(trimmed)
		if err != nil {
			return nil, false, "", fmt.Errorf("resolve local pack file: %w", err)
		}
		if realTarget != realBase && !strings.HasPrefix(realTarget, realBase+string(os.PathSeparator)) {
			return nil, false, "", fmt.Errorf("local pack path escapes pool directory: %q", trimmed)
		}
	}
	data, err := readBoundedRegularFile(trimmed, sprite.MaxThemeFileBytes)
	if err != nil {
		return nil, false, "", err
	}
	dir := filepath.Dir(trimmed)
	if absDir, aerr := filepath.Abs(dir); aerr == nil {
		dir = absDir
	}
	return data, false, dir, nil
}

func resolvePackRefStrict(baseRef, packFile string, isHTTP bool) (string, error) {
	pf := strings.TrimSpace(packFile)
	if pf == "" {
		return "", fmt.Errorf("empty pack_file")
	}
	if isHTTP {
		if filepath.IsAbs(pf) || strings.HasPrefix(strings.ToLower(pf), "file://") || strings.Contains(pf, `\`) {
			return "", fmt.Errorf("remote pool cannot reference local path %q", pf)
		}
		baseURL, err := validateRemotePoolURL(baseRef)
		if err != nil {
			return "", err
		}
		parsed, err := url.Parse(pf)
		if err != nil {
			return "", fmt.Errorf("invalid pack_file URL %q: %w", pf, err)
		}
		resolved := baseURL.ResolveReference(parsed)
		if _, err := validateRemotePoolURL(resolved.String()); err != nil {
			return "", err
		}
		// Keep remote pool entries on the exact same origin as the index (prevents SSRF / credential pivoting).
		if !strings.EqualFold(resolved.Scheme, baseURL.Scheme) || !strings.EqualFold(resolved.Host, baseURL.Host) {
			return "", fmt.Errorf("remote pack_file origin %q must match pool index origin %q", resolved.Host, baseURL.Host)
		}
		return resolved.String(), nil
	}
	// Local index: strictly disallow URLs, absolute paths, and traversal outside baseRef.
	if strings.Contains(pf, "://") || filepath.IsAbs(pf) || strings.Contains(pf, `\`) {
		return "", fmt.Errorf("local pool pack_file must be a relative path inside the pool directory: %q", pf)
	}
	clean := filepath.Clean(pf)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("local pool pack_file escapes pool directory: %q", pf)
	}
	return filepath.Join(baseRef, clean), nil
}
