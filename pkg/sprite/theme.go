package sprite

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// DefaultThemeName is the default theme activated when running `/buddy` with no argument.
const DefaultThemeName = "astra"

// BuiltinWidth and BuiltinHeight define the canonical default terminal cell grid
// for built-in themes. Pixel themes at 22x8 terminal cells carry a 22x16 square-pixel
// sprite canvas rendered via TrueColor half-blocks.
const (
	BuiltinWidth  = 22
	BuiltinHeight = 8
)

var themeNameRegex = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// ThemeSource indicates whether a theme is bundled or loaded from a local JSON file.
type ThemeSource string

const (
	SourceBuiltin ThemeSource = "builtin"
	SourceCustom  ThemeSource = "custom"
)

// Frame represents a single animation frame.
//   - In "text" mode: Lines holds fixed-width text rows styled by Color.
//   - In "pixel" mode: Pixels holds a (Width x Height*2) declarative palette-indexed
//     pixel grid; NormalizeTheme pre-compiles Lines (plain) and ANSILines (24-bit half-blocks).
type Frame struct {
	Color     string   `json:"color,omitempty"`
	Lines     []string `json:"lines,omitempty"`
	Pixels    []string `json:"pixels,omitempty"`
	ANSILines []string `json:"-"`
}

// StateAnimation defines the playback rate and frames for a single BuddyState.
type StateAnimation struct {
	FPS    int     `json:"fps"`
	Frames []Frame `json:"frames"`
}

// PackKind distinguishes collectable creature species from mystery egg shells.
const (
	KindSpecies = "species"
	KindEgg     = "egg"
)

// EvolutionStage defines one growth/evolution form of a species (e.g. Stage 1
// starter -> Stage 2 Lv.10 -> Stage 3 Lv.25) in a pure-JSON data-driven pack.
type EvolutionStage struct {
	Stage            int                           `json:"stage"`
	DexNumber        int                           `json:"dexNumber,omitempty"`
	Name             string                        `json:"name"`
	Title            string                        `json:"title,omitempty"`
	MinLevel         int                           `json:"minLevel"`
	MinDays          int                           `json:"minDays,omitempty"`
	MinNutrient      string                        `json:"minNutrient,omitempty"`
	MinNutrientValue int                           `json:"minNutrientValue,omitempty"`
	Locomotion       string                        `json:"locomotion,omitempty"`
	Description      string                        `json:"description,omitempty"`
	Palette          map[string]string             `json:"palette,omitempty"`
	States           map[BuddyState]StateAnimation `json:"states"`
	compiledPalette  map[rune]RGB
}

// CompiledPalette returns a copy of the stage's validated rune -> RGB palette.
func (s *EvolutionStage) CompiledPalette() map[rune]RGB {
	if s == nil || len(s.compiledPalette) == 0 {
		return nil
	}
	cp := make(map[rune]RGB, len(s.compiledPalette))
	for k, v := range s.compiledPalette {
		cp[k] = v
	}
	return cp
}

// LocomotionLabel returns the concise bilingual Chinese/English label for a
// creature's decoupled terminal-terrain locomotion behavior.
func LocomotionLabel(loc string) string {
	switch strings.ToLower(strings.TrimSpace(loc)) {
	case "walker":
		return "陆行 / Walker"
	case "flier":
		return "飞行 / Flier"
	case "swimmer":
		return "游弋 / Swimmer"
	case "phaser":
		return "跃迁 / Phaser"
	case "rooted":
		return "扎根 / Rooted"
	default:
		return "陆行 / Walker"
	}
}

// ElementLabel returns the crisp bilingual Chinese/English display label for
// a species element code (keeping labels short and immediately clear).
func ElementLabel(element string) string {
	switch strings.ToLower(strings.TrimSpace(element)) {
	case "cosmic":
		return "星 / Cosmic"
	case "flame":
		return "火 / Flame"
	case "grass":
		return "草 / Grass"
	case "volt":
		return "电 / Volt"
	case "shadow":
		return "暗 / Shadow"
	case "cyber":
		return "机 / Cyber"
	case "aqua":
		return "水 / Aqua"
	case "light":
		return "光 / Light"
	default:
		if strings.TrimSpace(element) == "" {
			return "自定义 / Custom"
		}
		return element
	}
}

// AtlasEntry summarizes a single Atlas slot defined by a species pack.
type AtlasEntry struct {
	DexNumber   int    `json:"dexNumber"`
	Species     string `json:"species"`
	Stage       int    `json:"stage"`
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Element     string `json:"element,omitempty"`
	Rarity      string `json:"rarity,omitempty"`
	MinLevel    int    `json:"minLevel"`
	Description string `json:"description,omitempty"`
}

// CreatorMeta records permanent attribution, Ed25519 provenance, and model/tool
// lineage stamped by `hexmoss forge` when creating or registering an original species.
type CreatorMeta struct {
	Handle      string `json:"handle,omitempty"`       // e.g. "@1vk3y"
	Tag         string `json:"tag,omitempty"`          // personal badge / short tagline
	PubKeyShort string `json:"pubkey_short,omitempty"` // short hex prefix of Ed25519 public key
	PubKey      string `json:"pubkey,omitempty"`       // base64-encoded Ed25519 public key for verification
	Signature   string `json:"signature,omitempty"`    // base64 Ed25519 signature over genome_hash
	ForgedWith  string `json:"forged_with,omitempty"`  // e.g. "png-import" or "openai/gpt-4o"
	CreatedAt   string `json:"created_at,omitempty"`   // RFC3339 UTC timestamp
}

// ThemeMetadata describes the identity, dimensions, and provenance of a theme.
type ThemeMetadata struct {
	Name        string       `json:"name"`
	LocalAlias  string       `json:"local_alias,omitempty"` // local conflict-disambiguation slug (excluded from signed genome)
	DisplayName string       `json:"displayName"`
	Description string       `json:"description,omitempty"`
	Author      string       `json:"author,omitempty"`
	Kind        string       `json:"kind,omitempty"`    // "species" (default) or "egg"
	Starter     bool         `json:"starter,omitempty"` // data-driven starter roster flag
	DexNumber   int          `json:"dexNumber,omitempty"`
	Element     string       `json:"element,omitempty"`
	Locomotion  string       `json:"locomotion,omitempty"` // M3+: walker | flier | swimmer | phaser | rooted
	Rarity      string       `json:"rarity,omitempty"`
	UnlockRule  string       `json:"unlockRule,omitempty"`
	EggPool     []string     `json:"eggPool,omitempty"`     // candidate species slugs for egg packs
	EggAffinity []string     `json:"eggAffinity,omitempty"` // nutrient/element hints for egg packs
	GenomeHash  string       `json:"genome_hash,omitempty"` // deterministic SHA-256 fingerprint
	Creator     *CreatorMeta `json:"creator,omitempty"`     // permanent Creator Tag attribution
	DLCPack     string       `json:"dlc_pack,omitempty"`    // optional expansion pack ID
	RenderMode  string       `json:"renderMode,omitempty"`
	Width       int          `json:"width"`
	Height      int          `json:"height"`
	Source      ThemeSource  `json:"-"`
	SourcePath  string       `json:"-"`
}

// EffectiveKind returns "egg" for mystery egg packs and "species" otherwise.
func (m ThemeMetadata) EffectiveKind() string {
	if strings.EqualFold(strings.TrimSpace(m.Kind), KindEgg) {
		return KindEgg
	}
	return KindSpecies
}

// IsEgg reports whether this pack represents a mystery egg shell.
func (m ThemeMetadata) IsEgg() bool {
	return m.EffectiveKind() == KindEgg
}

// Theme is a complete Terminal Buddy theme / species pack specification.
type Theme struct {
	ThemeMetadata
	Palette         map[string]string             `json:"palette,omitempty"`
	States          map[BuddyState]StateAnimation `json:"states,omitempty"`
	Evolutions      []EvolutionStage              `json:"evolutions,omitempty"`
	compiledPalette map[rune]RGB
}

// EffectiveSlug returns the local registry slug (honoring LocalAlias when a
// traded custom pack collided with an existing local slug without mutating the
// cryptographically signed Name).
func (t *Theme) EffectiveSlug() string {
	if t == nil {
		return ""
	}
	if alias := strings.ToLower(strings.TrimSpace(t.LocalAlias)); alias != "" && ValidateThemeName(alias) == nil {
		return alias
	}
	return strings.ToLower(strings.TrimSpace(t.Name))
}

// EffectiveRenderMode resolves a theme's render mode ("pixel" when renderMode is
// "pixel" or a palette is present, otherwise "text").
func (t *Theme) EffectiveRenderMode() string {
	if t == nil {
		return RenderModeText
	}
	mode := strings.ToLower(strings.TrimSpace(t.RenderMode))
	if mode != "" {
		return mode
	}
	if len(t.Palette) > 0 {
		return RenderModePixel
	}
	return RenderModeText
}

// IsPixel reports whether t uses TrueColor half-block pixel-art rendering.
func (t *Theme) IsPixel() bool {
	return t.EffectiveRenderMode() == RenderModePixel
}

// CompiledPalette returns a copy of the validated rune -> RGB color map for pixel themes.
func (t *Theme) CompiledPalette() map[rune]RGB {
	if t == nil || len(t.compiledPalette) == 0 {
		return nil
	}
	cp := make(map[rune]RGB, len(t.compiledPalette))
	for k, v := range t.compiledPalette {
		cp[k] = v
	}
	return cp
}

// Metadata returns a copy of the theme's metadata.
func (t *Theme) Metadata() ThemeMetadata {
	if t == nil {
		return ThemeMetadata{}
	}
	return t.ThemeMetadata
}

// ResolveAnimation returns the StateAnimation to play for the requested state,
// falling back gracefully if a custom theme only defines a subset of states:
//   - subagents_running -> working -> idle
//   - working -> idle
//   - waiting_approval -> idle
//   - error -> idle
func (t *Theme) ResolveAnimation(state BuddyState) (StateAnimation, BuddyState) {
	if t == nil || len(t.States) == 0 {
		return StateAnimation{}, StateIdle
	}
	if anim, ok := t.States[state]; ok && len(anim.Frames) > 0 {
		return anim, state
	}
	if state == StateSubagentsRunning || state == StateThinking {
		if anim, ok := t.States[StateWorking]; ok && len(anim.Frames) > 0 {
			return anim, StateWorking
		}
	}
	if anim, ok := t.States[StateIdle]; ok && len(anim.Frames) > 0 {
		return anim, StateIdle
	}
	// Defensive fallback if an unvalidated theme somehow lacked idle.
	for _, s := range AllStates() {
		if anim, ok := t.States[s]; ok && len(anim.Frames) > 0 {
			return anim, s
		}
	}
	return StateAnimation{}, StateIdle
}

// StageCount returns how many evolution stages this species defines (at least 1).
func (t *Theme) StageCount() int {
	if t == nil || len(t.Evolutions) == 0 {
		return 1
	}
	return len(t.Evolutions)
}

// StageFor returns the EvolutionStage matching stageNum (or the highest stage <= stageNum).
// Returns nil for single-stage themes without explicit Evolutions.
func (t *Theme) StageFor(stageNum int) *EvolutionStage {
	if t == nil || len(t.Evolutions) == 0 {
		return nil
	}
	if stageNum <= 0 {
		stageNum = 1
	}
	var best *EvolutionStage
	for i := range t.Evolutions {
		st := &t.Evolutions[i]
		if st.Stage == stageNum {
			return st
		}
		if st.Stage <= stageNum && (best == nil || st.Stage > best.Stage) {
			best = st
		}
	}
	if best != nil {
		return best
	}
	return &t.Evolutions[0]
}

// StageForLevel returns the highest evolution stage number unlocked at level.
func (t *Theme) StageForLevel(level int) int {
	if t == nil || len(t.Evolutions) == 0 {
		return 1
	}
	if level < 1 {
		level = 1
	}
	stage := 1
	for _, ev := range t.Evolutions {
		minLv := ev.MinLevel
		if minLv < 1 {
			minLv = 1
		}
		if level >= minLv && ev.Stage > stage {
			stage = ev.Stage
		}
	}
	return stage
}

// LocomotionForStage returns the effective locomotion archetype for stageNum,
// honoring per-stage overrides before falling back to the species default.
func (t *Theme) LocomotionForStage(stageNum int) string {
	if t == nil {
		return "walker"
	}
	if st := t.StageFor(stageNum); st != nil && strings.TrimSpace(st.Locomotion) != "" {
		return strings.ToLower(strings.TrimSpace(st.Locomotion))
	}
	if strings.TrimSpace(t.Locomotion) != "" {
		return strings.ToLower(strings.TrimSpace(t.Locomotion))
	}
	return "walker"
}

// ResolveAnimationForStage resolves the animation, effective BuddyState, and
// compiled pixel palette for the requested evolution stage and state.
func (t *Theme) ResolveAnimationForStage(stageNum int, state BuddyState) (StateAnimation, BuddyState, map[rune]RGB) {
	if t == nil {
		return StateAnimation{}, StateIdle, nil
	}
	st := t.StageFor(stageNum)
	if st == nil || len(st.States) == 0 {
		anim, eff := t.ResolveAnimation(state)
		return anim, eff, t.CompiledPalette()
	}
	pal := st.CompiledPalette()
	if len(pal) == 0 {
		pal = t.CompiledPalette()
	}
	if anim, ok := st.States[state]; ok && len(anim.Frames) > 0 {
		return anim, state, pal
	}
	if state == StateSubagentsRunning || state == StateThinking {
		if anim, ok := st.States[StateWorking]; ok && len(anim.Frames) > 0 {
			return anim, StateWorking, pal
		}
	}
	if anim, ok := st.States[StateIdle]; ok && len(anim.Frames) > 0 {
		return anim, StateIdle, pal
	}
	anim, eff := t.ResolveAnimation(state)
	return anim, eff, pal
}

// AtlasEntries returns the ordered list of Atlas entries for this species.
func (t *Theme) AtlasEntries() []AtlasEntry {
	if t == nil {
		return nil
	}
	if len(t.Evolutions) == 0 {
		return []AtlasEntry{
			{
				DexNumber:   t.DexNumber,
				Species:     t.Name,
				Stage:       1,
				Name:        t.DisplayName,
				Element:     t.Element,
				Rarity:      t.Rarity,
				MinLevel:    1,
				Description: t.Description,
			},
		}
	}
	out := make([]AtlasEntry, 0, len(t.Evolutions))
	for i, ev := range t.Evolutions {
		dex := ev.DexNumber
		if dex == 0 && t.DexNumber > 0 {
			dex = t.DexNumber + i
		}
		minLv := ev.MinLevel
		if minLv < 1 {
			minLv = 1
		}
		desc := ev.Description
		if desc == "" {
			desc = t.Description
		}
		out = append(out, AtlasEntry{
			DexNumber:   dex,
			Species:     t.Name,
			Stage:       ev.Stage,
			Name:        ev.Name,
			Title:       ev.Title,
			Element:     t.Element,
			Rarity:      t.Rarity,
			MinLevel:    minLv,
			Description: desc,
		})
	}
	return out
}

// ValidateThemeName verifies that name matches ^[a-z0-9][a-z0-9_-]{0,31}$.
func ValidateThemeName(name string) error {
	if !themeNameRegex.MatchString(name) {
		return fmt.Errorf("invalid theme name %q: must match ^[a-z0-9][a-z0-9_-]{0,31}$", name)
	}
	return nil
}

// DefaultFPSForState returns a sensible default FPS when a custom theme omits fps.
func DefaultFPSForState(state BuddyState) int {
	switch state {
	case StateIdle, StateSleeping:
		return 2
	case StateThinking:
		return 3
	case StateSubagentsRunning:
		return 6
	case StateWaitingApproval, StateError, StateHatching:
		return 4
	default:
		return 4
	}
}

// ValidateTheme performs strict sandbox validation on t without mutating it.
func ValidateTheme(t *Theme) error {
	if t == nil {
		return fmt.Errorf("theme is nil")
	}
	if err := ValidateThemeName(t.Name); err != nil {
		return err
	}
	if t.DisplayName != "" {
		if err := ValidateRawLine(t.DisplayName); err != nil {
			return fmt.Errorf("invalid displayName: %w", err)
		}
	}
	if t.Description != "" {
		if err := ValidateRawLine(t.Description); err != nil {
			return fmt.Errorf("invalid description: %w", err)
		}
	}
	if t.Creator != nil {
		for field, val := range map[string]string{
			"creator.handle":       t.Creator.Handle,
			"creator.tag":          t.Creator.Tag,
			"creator.pubkey_short": t.Creator.PubKeyShort,
			"creator.forged_with":  t.Creator.ForgedWith,
		} {
			if val != "" {
				if err := ValidateRawLine(val); err != nil {
					return fmt.Errorf("invalid %s: %w", field, err)
				}
			}
		}
	}
	if t.GenomeHash != "" {
		if err := ValidateRawLine(t.GenomeHash); err != nil {
			return fmt.Errorf("invalid genome_hash: %w", err)
		}
	}
	if strings.TrimSpace(t.LocalAlias) != "" {
		if err := ValidateThemeName(strings.ToLower(strings.TrimSpace(t.LocalAlias))); err != nil {
			return fmt.Errorf("invalid local_alias: %w", err)
		}
	}
	if t.Width < 1 || t.Width > MaxBoxWidth {
		return fmt.Errorf("theme %q width %d out of bounds [1, %d]", t.Name, t.Width, MaxBoxWidth)
	}
	if t.Height < 1 || t.Height > MaxBoxHeight {
		return fmt.Errorf("theme %q height %d out of bounds [1, %d]", t.Name, t.Height, MaxBoxHeight)
	}
	if len(t.Evolutions) > MaxEvolutionsPerTheme {
		return fmt.Errorf("theme %q defines %d evolution stages (max %d)", t.Name, len(t.Evolutions), MaxEvolutionsPerTheme)
	}

	baseStates := t.States
	if len(baseStates) == 0 && len(t.Evolutions) > 0 {
		for _, ev := range t.Evolutions {
			if ev.Stage == 1 && len(ev.States) > 0 {
				baseStates = ev.States
				break
			}
		}
		if len(baseStates) == 0 {
			baseStates = t.Evolutions[0].States
		}
	}
	if len(baseStates) == 0 {
		return fmt.Errorf("theme %q defines no states", t.Name)
	}

	mode := t.EffectiveRenderMode()
	if mode != RenderModeText && mode != RenderModePixel {
		return fmt.Errorf("theme %q has unsupported renderMode %q (expected %q or %q)", t.Name, t.RenderMode, RenderModeText, RenderModePixel)
	}

	var basePalette map[rune]RGB
	if mode == RenderModePixel {
		var err error
		basePalette, err = ValidatePalette(t.Palette)
		if err != nil {
			return fmt.Errorf("theme %q: %w", t.Name, err)
		}
	}

	if err := validateStateMap(t.Name, mode, t.Width, t.Height, basePalette, baseStates); err != nil {
		return err
	}

	seenStages := make(map[int]bool, len(t.Evolutions))
	for idx, ev := range t.Evolutions {
		if ev.Stage < 1 || ev.Stage > MaxEvolutionsPerTheme {
			return fmt.Errorf("theme %q evolution[%d] stage %d out of bounds [1, %d]", t.Name, idx, ev.Stage, MaxEvolutionsPerTheme)
		}
		if seenStages[ev.Stage] {
			return fmt.Errorf("theme %q defines duplicate evolution stage %d", t.Name, ev.Stage)
		}
		seenStages[ev.Stage] = true
		if strings.TrimSpace(ev.Name) != "" {
			if err := ValidateRawLine(ev.Name); err != nil {
				return fmt.Errorf("theme %q stage %d invalid name: %w", t.Name, ev.Stage, err)
			}
		}
		if strings.TrimSpace(ev.Title) != "" {
			if err := ValidateRawLine(ev.Title); err != nil {
				return fmt.Errorf("theme %q stage %d invalid title: %w", t.Name, ev.Stage, err)
			}
		}
		if strings.TrimSpace(ev.Description) != "" {
			if err := ValidateRawLine(ev.Description); err != nil {
				return fmt.Errorf("theme %q stage %d invalid description: %w", t.Name, ev.Stage, err)
			}
		}
		stagePal := basePalette
		if mode == RenderModePixel && len(ev.Palette) > 0 {
			merged := mergePaletteMaps(t.Palette, ev.Palette)
			var err error
			stagePal, err = ValidatePalette(merged)
			if err != nil {
				return fmt.Errorf("theme %q stage %d palette: %w", t.Name, ev.Stage, err)
			}
		}
		if err := validateStateMap(fmt.Sprintf("%s#stage%d", t.Name, ev.Stage), mode, t.Width, t.Height, stagePal, ev.States); err != nil {
			return err
		}
	}
	return nil
}

func mergePaletteMaps(base, override map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(override))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range override {
		out[k] = v
	}
	return out
}

func validateStateMap(label, mode string, width, height int, palette map[rune]RGB, states map[BuddyState]StateAnimation) error {
	if len(states) == 0 {
		return fmt.Errorf("theme %q defines no states", label)
	}
	if len(states) > MaxStatesPerTheme {
		return fmt.Errorf("theme %q defines %d states (max %d)", label, len(states), MaxStatesPerTheme)
	}
	idleAnim, hasIdle := states[StateIdle]
	if !hasIdle || len(idleAnim.Frames) == 0 {
		return fmt.Errorf("theme %q must define non-empty %q state", label, StateIdle)
	}

	stateKeys := make([]string, 0, len(states))
	for k := range states {
		stateKeys = append(stateKeys, string(k))
	}
	sort.Strings(stateKeys)

	for _, rawKey := range stateKeys {
		state := BuddyState(rawKey)
		if !state.IsValid() {
			return fmt.Errorf("theme %q contains unsupported state %q", label, rawKey)
		}
		anim := states[state]
		if anim.FPS < 0 || anim.FPS > MaxFPS {
			return fmt.Errorf("theme %q state %q fps %d out of bounds [0, %d]", label, state, anim.FPS, MaxFPS)
		}
		if len(anim.Frames) == 0 {
			return fmt.Errorf("theme %q state %q has no frames", label, state)
		}
		if len(anim.Frames) > MaxFramesPerState {
			return fmt.Errorf("theme %q state %q has %d frames (max %d)", label, state, len(anim.Frames), MaxFramesPerState)
		}
		for fi, frame := range anim.Frames {
			if _, err := NormalizeColor(frame.Color); err != nil {
				return fmt.Errorf("theme %q state %q frame %d: %w", label, state, fi, err)
			}
			if mode == RenderModePixel {
				if err := ValidatePixelGrid(frame.Pixels, palette, width, height*2); err != nil {
					return fmt.Errorf("theme %q state %q frame %d: %w", label, state, fi, err)
				}
				continue
			}
			if len(frame.Lines) == 0 {
				return fmt.Errorf("theme %q state %q frame %d has no lines", label, state, fi)
			}
			if len(frame.Lines) > height {
				return fmt.Errorf("theme %q state %q frame %d has %d lines (max height %d)", label, state, fi, len(frame.Lines), height)
			}
			for li, line := range frame.Lines {
				if err := ValidateFrameLine(line, width); err != nil {
					return fmt.Errorf("theme %q state %q frame %d line %d: %w", label, state, fi, li, err)
				}
			}
		}
	}
	return nil
}

// NormalizeTheme validates t and returns a deep-cloned copy with all defaults
// applied and every frame normalized (and pre-compiled to TrueColor half-blocks
// when renderMode == "pixel").
func NormalizeTheme(t *Theme) (*Theme, error) {
	if err := ValidateTheme(t); err != nil {
		return nil, err
	}
	mode := t.EffectiveRenderMode()
	out := &Theme{
		ThemeMetadata: t.ThemeMetadata,
		States:        make(map[BuddyState]StateAnimation),
	}
	if t.Creator != nil {
		cp := *t.Creator
		out.Creator = &cp
	}
	out.LocalAlias = strings.ToLower(strings.TrimSpace(t.LocalAlias))
	out.RenderMode = mode
	if strings.TrimSpace(out.DisplayName) == "" {
		out.DisplayName = out.Name
	}
	if out.Source == "" {
		out.Source = SourceCustom
	}

	var basePalette map[rune]RGB
	if mode == RenderModePixel {
		basePalette, _ = ValidatePalette(t.Palette)
		out.compiledPalette = basePalette
		out.Palette = make(map[string]string, len(t.Palette))
		for k, v := range t.Palette {
			out.Palette[k] = v
		}
	}

	if len(t.Evolutions) > 0 {
		out.Evolutions = make([]EvolutionStage, 0, len(t.Evolutions))
		for _, ev := range t.Evolutions {
			stagePal := basePalette
			var palCopy map[string]string
			if mode == RenderModePixel {
				if len(ev.Palette) > 0 {
					merged := mergePaletteMaps(t.Palette, ev.Palette)
					stagePal, _ = ValidatePalette(merged)
					palCopy = make(map[string]string, len(ev.Palette))
					for k, v := range ev.Palette {
						palCopy[k] = v
					}
				}
			}
			minLv := ev.MinLevel
			if minLv < 1 {
				minLv = 1
			}
			stageName := strings.TrimSpace(ev.Name)
			if stageName == "" {
				stageName = out.DisplayName
			}
			out.Evolutions = append(out.Evolutions, EvolutionStage{
				Stage:            ev.Stage,
				DexNumber:        ev.DexNumber,
				Name:             stageName,
				Title:            strings.TrimSpace(ev.Title),
				MinLevel:         minLv,
				MinDays:          ev.MinDays,
				MinNutrient:      strings.ToLower(strings.TrimSpace(ev.MinNutrient)),
				MinNutrientValue: ev.MinNutrientValue,
				Locomotion:       strings.ToLower(strings.TrimSpace(ev.Locomotion)),
				Description:      ev.Description,
				Palette:          palCopy,
				States:           normalizeStateMap(ev.States, mode, stagePal, out.Width, out.Height),
				compiledPalette:  stagePal,
			})
		}
		sort.Slice(out.Evolutions, func(i, j int) bool {
			return out.Evolutions[i].Stage < out.Evolutions[j].Stage
		})
	}

	srcStates := t.States
	if len(srcStates) == 0 && len(out.Evolutions) > 0 {
		out.States = out.Evolutions[0].States
	} else {
		out.States = normalizeStateMap(srcStates, mode, basePalette, out.Width, out.Height)
	}
	return out, nil
}

func normalizeStateMap(src map[BuddyState]StateAnimation, mode string, palette map[rune]RGB, width, height int) map[BuddyState]StateAnimation {
	out := make(map[BuddyState]StateAnimation, len(src))
	blankRow := strings.Repeat(" ", width)
	for state, anim := range src {
		fps := anim.FPS
		if fps == 0 {
			fps = DefaultFPSForState(state)
		}
		frames := make([]Frame, len(anim.Frames))
		for fi, fr := range anim.Frames {
			color, _ := NormalizeColor(fr.Color)
			if mode == RenderModePixel {
				px := make([]string, len(fr.Pixels))
				copy(px, fr.Pixels)
				frames[fi] = Frame{
					Color:     color,
					Pixels:    px,
					Lines:     CompileHalfBlockPlain(px, palette, width, height*2),
					ANSILines: CompileHalfBlockANSI(px, palette, width, height*2),
				}
				continue
			}
			lines := make([]string, height)
			for li := 0; li < height; li++ {
				if li < len(fr.Lines) {
					lines[li] = ClampAndPadLine(fr.Lines[li], width)
				} else {
					lines[li] = blankRow
				}
			}
			frames[fi] = Frame{
				Color: color,
				Lines: lines,
			}
		}
		out[state] = StateAnimation{
			FPS:    fps,
			Frames: frames,
		}
	}
	return out
}

// Registry manages built-in, DLC, and locally loaded custom Terminal Buddy themes.
type Registry struct {
	themes       map[string]*Theme
	builtinOrder []string
	dlcs         map[string]*DLCManifest
}

// NewEmptyRegistry returns a Registry containing no themes.
func NewEmptyRegistry() *Registry {
	return &Registry{
		themes: make(map[string]*Theme),
		dlcs:   make(map[string]*DLCManifest),
	}
}

// NewRegistry returns a Registry pre-populated with all 7 built-in themes.
func NewRegistry() *Registry {
	r := NewEmptyRegistry()
	for _, t := range BuiltinThemes() {
		if err := r.Register(t); err != nil {
			panic(fmt.Sprintf("invalid built-in theme %q: %v", t.Name, err))
		}
		r.builtinOrder = append(r.builtinOrder, t.Name)
	}
	return r
}

// Register validates, normalizes, and stores a theme in the registry.
// Registering an existing name replaces the previous entry (e.g. local override).
func (r *Registry) Register(t *Theme) error {
	norm, err := NormalizeTheme(t)
	if err != nil {
		return err
	}
	// Never let an unsigned LocalAlias hijack a built-in species slot.
	if norm.LocalAlias != "" {
		for _, b := range r.builtinOrder {
			if b == norm.LocalAlias {
				norm.LocalAlias = ""
				break
			}
		}
	}
	r.themes[norm.EffectiveSlug()] = norm
	return nil
}

// Get returns the theme matching name (case-insensitive, trimmed).
func (r *Registry) Get(name string) (*Theme, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	t, ok := r.themes[key]
	return t, ok
}

// Has reports whether a theme with name is registered.
func (r *Registry) Has(name string) bool {
	_, ok := r.Get(name)
	return ok
}

// List returns all registered themes in deterministic order:
// built-in slots in canonical order first, followed by custom themes sorted by name.
func (r *Registry) List() []*Theme {
	seen := make(map[string]bool, len(r.themes))
	result := make([]*Theme, 0, len(r.themes))

	for _, name := range r.builtinOrder {
		if t, ok := r.themes[name]; ok {
			result = append(result, t)
			seen[name] = true
		}
	}

	customNames := make([]string, 0)
	for name := range r.themes {
		if !seen[name] {
			customNames = append(customNames, name)
		}
	}
	sort.Strings(customNames)
	for _, name := range customNames {
		result = append(result, r.themes[name])
	}
	return result
}

// ListSpecies returns all registered non-egg creature species in deterministic order.
func (r *Registry) ListSpecies() []*Theme {
	all := r.List()
	out := make([]*Theme, 0, len(all))
	for _, t := range all {
		if !t.IsEgg() {
			out = append(out, t)
		}
	}
	return out
}

// RegisterDLC stores an enabled DLC manifest on the registry.
func (r *Registry) RegisterDLC(m *DLCManifest) {
	if r == nil || m == nil || strings.TrimSpace(m.ID) == "" {
		return
	}
	if r.dlcs == nil {
		r.dlcs = make(map[string]*DLCManifest)
	}
	r.dlcs[strings.ToLower(strings.TrimSpace(m.ID))] = m
}

// DLC returns the registered manifest for id, if loaded and enabled.
func (r *Registry) DLC(id string) (*DLCManifest, bool) {
	if r == nil || r.dlcs == nil {
		return nil, false
	}
	m, ok := r.dlcs[strings.ToLower(strings.TrimSpace(id))]
	return m, ok
}

// DLCs returns all registered DLC manifests sorted deterministically by ID.
func (r *Registry) DLCs() []*DLCManifest {
	if r == nil || len(r.dlcs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(r.dlcs))
	for id := range r.dlcs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]*DLCManifest, 0, len(ids))
	for _, id := range ids {
		out = append(out, r.dlcs[id])
	}
	return out
}

// ListSpeciesByDLC returns all species belonging to the given DLC pack ID.
func (r *Registry) ListSpeciesByDLC(dlcID string) []*Theme {
	target := strings.ToLower(strings.TrimSpace(dlcID))
	var out []*Theme
	for _, sp := range r.ListSpecies() {
		if strings.EqualFold(strings.TrimSpace(sp.DLCPack), target) {
			out = append(out, sp)
		}
	}
	return out
}

// ResolveProgressionTheme selects the active ProgressionTheme skin without
// altering underlying XP or level math:
//   - "default" | "off" => nil (classic numeric levels & standard nutrients)
//   - "" | "auto"       => activeSpecies' DLC ProgressionTheme (if any)
//   - "<dlc-id>"        => explicit DLC's ProgressionTheme (if loaded)
func (r *Registry) ResolveProgressionTheme(pref string, activeSpecies *Theme) *ProgressionTheme {
	if r == nil {
		return nil
	}
	p := strings.ToLower(strings.TrimSpace(pref))
	if p == "default" || p == "off" || p == "none" {
		return nil
	}
	if p == "" || p == "auto" {
		if activeSpecies == nil || strings.TrimSpace(activeSpecies.DLCPack) == "" {
			return nil
		}
		if m, ok := r.DLC(activeSpecies.DLCPack); ok && m != nil {
			return m.ProgressionTheme
		}
		return nil
	}
	if m, ok := r.DLC(p); ok && m != nil {
		return m.ProgressionTheme
	}
	return nil
}

// Starters returns all species marked with `"starter": true` in their JSON pack.
// Starter roster selection is 100% data-driven with zero hardcoded species IDs.
func (r *Registry) Starters() []*Theme {
	all := r.ListSpecies()
	out := make([]*Theme, 0, 3)
	for _, t := range all {
		if t.Starter {
			out = append(out, t)
		}
	}
	return out
}

// Eggs returns all registered mystery egg shell packs (`"kind": "egg"`).
func (r *Registry) Eggs() []*Theme {
	all := r.List()
	out := make([]*Theme, 0, 3)
	for _, t := range all {
		if t.IsEgg() {
			out = append(out, t)
		}
	}
	return out
}

// Names returns all registered theme names in List() order.
func (r *Registry) Names() []string {
	list := r.List()
	names := make([]string, len(list))
	for i, t := range list {
		names[i] = t.Name
	}
	return names
}

// Suggest returns up to maxSuggestions close theme name matches for an unknown
// query using Damerau-Levenshtein edit distance (so adjacent transpositions like
// "frie" -> "fire" have distance 1). Returns nil if no candidate is close enough.
func (r *Registry) Suggest(query string, maxSuggestions int) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" || maxSuggestions <= 0 {
		return nil
	}

	type scored struct {
		name   string
		dist   int
		prefix bool
	}

	var candidates []scored
	for _, name := range r.Names() {
		dist := DamerauLevenshteinDistance(q, name)
		maxLen := len([]rune(q))
		if nLen := len([]rune(name)); nLen > maxLen {
			maxLen = nLen
		}
		threshold := 2
		if maxLen <= 3 {
			threshold = 1
		} else if maxLen >= 7 {
			threshold = 3
		}
		isPrefix := len(q) >= 2 && strings.HasPrefix(name, q)
		if isPrefix || (dist <= threshold && dist < maxLen) {
			candidates = append(candidates, scored{
				name:   name,
				dist:   dist,
				prefix: isPrefix,
			})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].dist != candidates[j].dist {
			return candidates[i].dist < candidates[j].dist
		}
		if candidates[i].prefix != candidates[j].prefix {
			return candidates[i].prefix
		}
		return candidates[i].name < candidates[j].name
	})

	if len(candidates) > maxSuggestions {
		candidates = candidates[:maxSuggestions]
	}
	out := make([]string, len(candidates))
	for i, c := range candidates {
		out[i] = c.name
	}
	return out
}

// LevenshteinDistance computes the classic rune-level Levenshtein edit distance.
func LevenshteinDistance(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			curr[j] = minInt3(del, ins, sub)
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

// DamerauLevenshteinDistance computes Optimal String Alignment distance,
// counting insertions, deletions, substitutions, and adjacent transpositions as 1 edit.
func DamerauLevenshteinDistance(a, b string) int {
	ra := []rune(a)
	rb := []rune(b)
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}

	d := make([][]int, la+1)
	for i := 0; i <= la; i++ {
		d[i] = make([]int, lb+1)
		d[i][0] = i
	}
	for j := 0; j <= lb; j++ {
		d[0][j] = j
	}

	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			val := minInt3(
				d[i-1][j]+1,      // deletion
				d[i][j-1]+1,      // insertion
				d[i-1][j-1]+cost, // substitution
			)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				if trans := d[i-2][j-2] + 1; trans < val {
					val = trans
				}
			}
			d[i][j] = val
		}
	}
	return d[la][lb]
}

func minInt3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}
