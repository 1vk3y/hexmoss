package sprite

import (
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
)

//go:embed packs/*.json
var embeddedPacksFS embed.FS

// LoadEmbeddedSpeciesPacks loads all bundled declarative JSON species packs
// from pkg/buddy/packs/*.json in deterministic filename order (001-*, 004-*, ...).
// Every pack passes through the exact same sandbox validation as external JSON packs.
func LoadEmbeddedSpeciesPacks() ([]*Theme, error) {
	entries, err := embeddedPacksFS.ReadDir("packs")
	if err != nil {
		return nil, fmt.Errorf("read embedded packs dir: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	themes := make([]*Theme, 0, len(names))
	for _, name := range names {
		full := path.Join("packs", name)
		data, err := embeddedPacksFS.ReadFile(full)
		if err != nil {
			return nil, fmt.Errorf("read embedded pack %s: %w", full, err)
		}
		if len(data) > MaxThemeFileBytes {
			return nil, fmt.Errorf("embedded pack %s exceeds %d bytes", full, MaxThemeFileBytes)
		}
		var raw Theme
		if err := json.Unmarshal(data, &raw); err != nil {
			return nil, fmt.Errorf("parse embedded pack %s: %w", full, err)
		}
		raw.Source = SourceBuiltin
		raw.SourcePath = "embedded:" + full
		norm, err := NormalizeTheme(&raw)
		if err != nil {
			return nil, fmt.Errorf("validate embedded pack %s: %w", full, err)
		}
		themes = append(themes, norm)
	}
	return themes, nil
}
