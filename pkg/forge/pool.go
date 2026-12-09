package forge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/1vk3y/nyxo/pkg/sprite"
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
	if err := os.MkdirAll(filepath.Dir(targetPath), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(targetPath), ".pack-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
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
	if err := os.Rename(tmpName, targetPath); err != nil {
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
		idx.Name = "nyxo-community-egg-pool"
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
		client = &http.Client{Timeout: 30 * time.Second}
	}

	rawIdx, isHTTP, baseRef, err := readSourceBytes(source, client)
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
		packRef := resolvePackRef(baseRef, entry.PackFile, isHTTP)
		rawPack, _, _, perr := readSourceBytes(packRef, client)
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
		dst := filepath.Join(packsDir, th.Name+".json")
		if serr := SaveThemePack(dst, th); serr != nil {
			warnings = append(warnings, fmt.Sprintf("%s: save failed: %v", entry.Name, serr))
			continue
		}
		installed = append(installed, th.Name)
	}
	return installed, warnings, nil
}

func readSourceBytes(ref string, client *http.Client) ([]byte, bool, string, error) {
	trimmed := strings.TrimSpace(ref)
	if strings.HasPrefix(trimmed, "https://") || strings.HasPrefix(trimmed, "http://") {
		resp, err := client.Get(trimmed)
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
		base := trimmed
		if slash := strings.LastIndexByte(base, '/'); slash >= 0 {
			base = base[:slash+1]
		}
		return data, true, base, nil
	}
	data, err := os.ReadFile(trimmed)
	if err != nil {
		return nil, false, "", err
	}
	return data, false, filepath.Dir(trimmed), nil
}

func resolvePackRef(baseRef, packFile string, isHTTP bool) string {
	if strings.HasPrefix(packFile, "https://") || strings.HasPrefix(packFile, "http://") || filepath.IsAbs(packFile) {
		return packFile
	}
	if isHTTP {
		return baseRef + strings.TrimPrefix(packFile, "/")
	}
	return filepath.Join(baseRef, filepath.Base(packFile))
}
