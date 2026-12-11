package sprite

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var safeDLCVersionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,31}$`)

// ValidateDLCVersion ensures a DLC manifest version is safe for display and filenames
// (forbids path separators, traversal sequences, whitespace, and control chars).
func ValidateDLCVersion(raw string) error {
	v := strings.TrimSpace(raw)
	if v == "" {
		return fmt.Errorf("version must not be empty")
	}
	if strings.Contains(v, "..") || !safeDLCVersionRe.MatchString(v) {
		return fmt.Errorf("invalid dlc version %q (allowed: 1-32 chars of A-Z, a-z, 0-9, '.', '_', '-')", raw)
	}
	return nil
}

// DLCManifest defines the forward-compatible schema for pluggable themed
// expansion packs (`dlc-manifest.json`), keeping core global creatures clean
// while allowing expansion packs to supply sandboxed species/egg bundles and
// optional custom progression-tier vocabularies.
type DLCManifest struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	TitleZH          string            `json:"title_zh,omitempty"`
	TitleEN          string            `json:"title_en,omitempty"`
	Version          string            `json:"version"`
	Description      string            `json:"description,omitempty"`
	Author           string            `json:"author,omitempty"`
	License          string            `json:"license,omitempty"`
	SpeciesFiles     []string          `json:"species_files,omitempty"`
	EggFiles         []string          `json:"egg_files,omitempty"`
	ProgressionTheme *ProgressionTheme `json:"progression_theme,omitempty"`
}

// EffectiveTitle returns a crisp bilingual title for display in CLI and macOS menus.
func (m *DLCManifest) EffectiveTitle() string {
	if m == nil {
		return ""
	}
	zh := strings.TrimSpace(m.TitleZH)
	en := strings.TrimSpace(m.TitleEN)
	if zh != "" && en != "" {
		return fmt.Sprintf("%s (%s)", zh, en)
	}
	if zh != "" {
		return zh
	}
	if en != "" {
		return en
	}
	if strings.TrimSpace(m.Name) != "" {
		return strings.TrimSpace(m.Name)
	}
	return strings.TrimSpace(m.ID)
}

// ValidateDLCManifest verifies manifest fields, forbids ANSI/control injection,
// and guarantees every referenced pack path stays strictly inside the DLC folder.
func ValidateDLCManifest(m *DLCManifest) error {
	if m == nil {
		return fmt.Errorf("dlc manifest is nil")
	}
	m.ID = strings.ToLower(strings.TrimSpace(m.ID))
	if err := ValidateThemeName(m.ID); err != nil {
		return fmt.Errorf("invalid dlc id: %w", err)
	}
	if strings.TrimSpace(m.Name) == "" && strings.TrimSpace(m.TitleEN) == "" && strings.TrimSpace(m.TitleZH) == "" {
		return fmt.Errorf("dlc %q must specify name or title", m.ID)
	}
	if err := ValidateDLCVersion(m.Version); err != nil {
		return fmt.Errorf("dlc %q: %w", m.ID, err)
	}
	m.Version = strings.TrimSpace(m.Version)
	for field, val := range map[string]string{
		"name":        m.Name,
		"title_zh":    m.TitleZH,
		"title_en":    m.TitleEN,
		"version":     m.Version,
		"description": m.Description,
		"author":      m.Author,
		"license":     m.License,
	} {
		if val != "" {
			if err := ValidateRawLine(val); err != nil {
				return fmt.Errorf("dlc %q invalid %s: %w", m.ID, field, err)
			}
		}
	}
	checkRel := func(list []string, field string) error {
		for _, p := range list {
			clean := filepath.Clean(strings.TrimSpace(p))
			if clean == "" || clean == "." || filepath.IsAbs(clean) ||
				strings.HasPrefix(clean, "..") || strings.Contains(clean, `\`) {
				return fmt.Errorf("dlc %q unsafe %s path %q", m.ID, field, p)
			}
			if !strings.HasSuffix(strings.ToLower(clean), ".json") {
				return fmt.Errorf("dlc %q %s path %q must be a .json file", m.ID, field, p)
			}
		}
		return nil
	}
	if err := checkRel(m.SpeciesFiles, "species_files"); err != nil {
		return err
	}
	if err := checkRel(m.EggFiles, "egg_files"); err != nil {
		return err
	}
	if pt := m.ProgressionTheme; pt != nil {
		if pt.DisplayName != "" {
			if err := ValidateRawLine(pt.DisplayName); err != nil {
				return fmt.Errorf("dlc %q invalid progression_theme.display_name: %w", m.ID, err)
			}
		}
		for k, v := range pt.NutrientLabels {
			if err := ValidateRawLine(k); err != nil {
				return fmt.Errorf("dlc %q invalid nutrient label key: %w", m.ID, err)
			}
			if err := ValidateRawLine(v); err != nil {
				return fmt.Errorf("dlc %q invalid nutrient label %q: %w", m.ID, k, err)
			}
		}
		for idx, tier := range pt.Tiers {
			if tier.MinLevel < 1 {
				return fmt.Errorf("dlc %q progression tier[%d] min_level must be >= 1", m.ID, idx)
			}
			if tier.LabelZH != "" {
				if err := ValidateRawLine(tier.LabelZH); err != nil {
					return fmt.Errorf("dlc %q progression tier[%d] invalid label_zh: %w", m.ID, idx, err)
				}
			}
			if tier.LabelEN != "" {
				if err := ValidateRawLine(tier.LabelEN); err != nil {
					return fmt.Errorf("dlc %q progression tier[%d] invalid label_en: %w", m.ID, idx, err)
				}
			}
		}
	}
	return nil
}

// ProgressionTheme maps standard numeric levels onto an expansion-specific
// rank/realm progression vocabulary without altering core XP math or saves.
type ProgressionTheme struct {
	ID             string            `json:"id"`
	DisplayName    string            `json:"display_name"`
	NutrientLabels map[string]string `json:"nutrient_labels,omitempty"`
	Tiers          []ProgressionTier `json:"tiers,omitempty"`
}

// ProgressionTier defines a single level-gated rank label inside a ProgressionTheme.
type ProgressionTier struct {
	MinLevel int    `json:"min_level"`
	LabelZH  string `json:"label_zh"`
	LabelEN  string `json:"label_en"`
}

// TierForLevel resolves the highest progression tier satisfied at level.
func (pt *ProgressionTheme) TierForLevel(level int) *ProgressionTier {
	if pt == nil || len(pt.Tiers) == 0 {
		return nil
	}
	var best *ProgressionTier
	for i := range pt.Tiers {
		t := &pt.Tiers[i]
		if level >= t.MinLevel && (best == nil || t.MinLevel >= best.MinLevel) {
			best = t
		}
	}
	return best
}

// FormatLevelBadge returns a concise rank badge such as "Lv.12 · 筑基" or
// "Lv.12 · Foundation", falling back to "Lv.12" when no progression tier matches.
func (pt *ProgressionTheme) FormatLevelBadge(level int, locale string) string {
	base := fmt.Sprintf("Lv.%d", level)
	tier := pt.TierForLevel(level)
	if tier == nil {
		return base
	}
	if strings.EqualFold(strings.TrimSpace(locale), "en") {
		if tier.LabelEN != "" {
			return fmt.Sprintf("%s · %s", base, tier.LabelEN)
		}
		if tier.LabelZH != "" {
			return fmt.Sprintf("%s · %s", base, tier.LabelZH)
		}
		return base
	}
	if tier.LabelZH != "" && tier.LabelEN != "" {
		return fmt.Sprintf("%s · %s (%s)", base, tier.LabelZH, tier.LabelEN)
	}
	if tier.LabelZH != "" {
		return fmt.Sprintf("%s · %s", base, tier.LabelZH)
	}
	if tier.LabelEN != "" {
		return fmt.Sprintf("%s · %s", base, tier.LabelEN)
	}
	return base
}

// NutrientLabel resolves an optional custom display name for a core nutrient
// key (compute | craft | swarm | grit | night), returning fallback if unmapped.
func (pt *ProgressionTheme) NutrientLabel(key, fallback string) string {
	if pt == nil || len(pt.NutrientLabels) == 0 {
		return fallback
	}
	if v, ok := pt.NutrientLabels[strings.ToLower(strings.TrimSpace(key))]; ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

// InstalledDLC summarizes a single discovered expansion pack directory on disk.
type InstalledDLC struct {
	Manifest *DLCManifest  `json:"manifest"`
	Dir      string        `json:"dir"`
	Enabled  bool          `json:"enabled"`
	Species  []string      `json:"species"`
	Eggs     []string      `json:"eggs"`
	Themes   []*Theme      `json:"-"`
	Warnings []LoadWarning `json:"-"`
}
