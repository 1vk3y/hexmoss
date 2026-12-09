package sprite

// DLCManifest defines the forward-compatible schema for pluggable themed
// expansion packs (`dlc-manifest.json`), keeping core global creatures clean
// while allowing future packs to supply both species bundles and optional
// custom progression-tier vocabularies.
type DLCManifest struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	TitleZH          string            `json:"title_zh,omitempty"`
	TitleEN          string            `json:"title_en,omitempty"`
	Version          string            `json:"version"`
	Description      string            `json:"description,omitempty"`
	Author           string            `json:"author,omitempty"`
	SpeciesFiles     []string          `json:"species_files,omitempty"`
	EggFiles         []string          `json:"egg_files,omitempty"`
	ProgressionTheme *ProgressionTheme `json:"progression_theme,omitempty"`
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
