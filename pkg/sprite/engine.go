package sprite

import (
	"fmt"
	"strings"
	"time"
)

// DefaultDemoStateDuration is how long each state plays during `/buddy demo`
// before advancing to the next state (and then the next theme).
const DefaultDemoStateDuration = 2200 * time.Millisecond

// RenderedFrame holds a snapshot of the currently visible animation frame and
// metadata needed by a UI renderer.
type RenderedFrame struct {
	ThemeName      string
	DisplayName    string
	Stage          int
	StageName      string
	RenderMode     string
	ColorScheme    ColorScheme
	State          BuddyState
	EffectiveState BuddyState
	FrameIndex     int
	FrameCount     int
	Width          int
	Height         int
	Color          string
	Lines          []string
	ANSILines      []string
	Pixels         []string
	Palette        map[rune]RGB
	DemoMode       bool
	SubagentCount  int
	ReducedMotion  bool
}

// Engine manages Terminal Buddy's runtime state, frame timing, reduced-motion
// accessibility, and `/buddy demo` carousel playback.
type Engine struct {
	registry      *Registry
	enabled       bool
	activeTheme   string
	stage         int
	state         BuddyState
	subagentCount int
	speed         SpeedMode
	colorScheme   ColorScheme
	frameIdx      int
	frameElapsed  time.Duration

	demoMode          bool
	demoStateDuration time.Duration
	demoStateElapsed  time.Duration
	demoThemeIdx      int
	demoStateIdx      int
	preDemoTheme      string
	preDemoState      BuddyState
}

// NewEngine creates a Terminal Buddy Engine. Terminal Buddy is disabled by
// default (opt-in) with DefaultThemeName pre-selected.
func NewEngine(reg *Registry) *Engine {
	if reg == nil {
		reg = NewRegistry()
	}
	defaultTheme := DefaultThemeName
	if !reg.Has(defaultTheme) {
		names := reg.Names()
		if len(names) > 0 {
			defaultTheme = names[0]
		}
	}
	return &Engine{
		registry:          reg,
		enabled:           false,
		activeTheme:       defaultTheme,
		stage:             1,
		state:             StateIdle,
		speed:             SpeedMedium,
		colorScheme:       ColorSchemeDark,
		demoStateDuration: DefaultDemoStateDuration,
	}
}

// Registry returns the theme registry backing this engine.
func (e *Engine) Registry() *Registry {
	return e.registry
}

// Enabled reports whether Terminal Buddy is currently enabled.
func (e *Engine) Enabled() bool {
	return e.enabled
}

// SetEnabled enables or disables Terminal Buddy. Disabling also exits demo mode.
func (e *Engine) SetEnabled(v bool) {
	if !v && e.demoMode {
		e.SetDemoMode(false)
	}
	e.enabled = v
	if v {
		e.frameElapsed = 0
	}
}

// ColorScheme returns the active terminal background color scheme ("dark" or "light").
func (e *Engine) ColorScheme() ColorScheme {
	if !e.colorScheme.IsValid() {
		return ColorSchemeDark
	}
	return e.colorScheme
}

// SetColorScheme updates the active dark/light terminal adaptation scheme.
func (e *Engine) SetColorScheme(scheme ColorScheme) error {
	if !scheme.IsValid() {
		return fmt.Errorf("invalid color scheme %q", scheme)
	}
	e.colorScheme = scheme
	return nil
}

// Speed returns the active SpeedMode.
func (e *Engine) Speed() SpeedMode {
	return e.speed
}

// SetSpeed updates the animation speed mode (matching agy's runningLightSpeed).
// Setting SpeedOff immediately freezes playback at frame 0.
func (e *Engine) SetSpeed(mode SpeedMode) error {
	if !mode.IsValid() {
		return fmt.Errorf("invalid speed mode %q", mode)
	}
	e.speed = mode
	if mode == SpeedOff {
		e.frameIdx = 0
		e.frameElapsed = 0
	}
	return nil
}

// Stage returns the currently active evolution stage (1-based).
func (e *Engine) Stage() int {
	if e.stage < 1 {
		return 1
	}
	return e.stage
}

// SetStage selects the active evolution stage (1-based) and resets frame timing on change.
func (e *Engine) SetStage(stage int) {
	if stage < 1 {
		stage = 1
	}
	if e.stage != stage {
		e.stage = stage
		e.frameIdx = 0
		e.frameElapsed = 0
	}
}

// State returns the logical BuddyState currently tracked by the engine.
func (e *Engine) State() BuddyState {
	return e.state
}

// SetState transitions the engine to a specific BuddyState.
func (e *Engine) SetState(state BuddyState) {
	if !state.IsValid() {
		state = StateIdle
	}
	if e.state != state {
		e.state = state
		e.frameIdx = 0
		e.frameElapsed = 0
	}
}

// SubagentCount returns the latest count of running subagents from ApplySnapshot.
func (e *Engine) SubagentCount() int {
	return e.subagentCount
}

// ApplySnapshot updates the engine's BuddyState and running subagent count from
// an agy SessionSnapshot. During demo mode, snapshots still update the saved
// pre-demo state so exiting demo mode reflects the live session immediately.
func (e *Engine) ApplySnapshot(snap SessionSnapshot) BuddyState {
	resolved := ResolveState(snap)
	e.subagentCount = RunningSubagentCount(snap)
	if e.demoMode {
		e.preDemoState = resolved
		return resolved
	}
	e.SetState(resolved)
	return resolved
}

// ActiveThemeName returns the currently selected theme's canonical name.
func (e *Engine) ActiveThemeName() string {
	return e.activeTheme
}

// ActiveTheme returns the currently active *Theme, falling back to the first
// available registered theme if needed.
func (e *Engine) ActiveTheme() *Theme {
	if t, ok := e.registry.Get(e.activeTheme); ok {
		return t
	}
	list := e.registry.List()
	if len(list) == 0 {
		return nil
	}
	return list[0]
}

// SelectTheme switches the active theme by name and resets frame timing.
func (e *Engine) SelectTheme(name string) (*Theme, error) {
	key := strings.ToLower(strings.TrimSpace(name))
	t, ok := e.registry.Get(key)
	if !ok {
		return nil, fmt.Errorf("unknown theme %q", name)
	}
	if e.demoMode {
		e.demoMode = false
		e.demoStateElapsed = 0
	}
	if e.activeTheme != t.Name {
		e.activeTheme = t.Name
		e.frameIdx = 0
		e.frameElapsed = 0
	}
	return t, nil
}

// DemoMode reports whether the `/buddy demo` carousel is currently active.
func (e *Engine) DemoMode() bool {
	return e.demoMode
}

// SetDemoStateDuration customizes how long each state plays in demo carousel mode.
func (e *Engine) SetDemoStateDuration(d time.Duration) {
	if d > 0 {
		e.demoStateDuration = d
	}
}

// SetDemoMode enters or exits `/buddy demo` carousel mode.
// Entering demo mode enables Terminal Buddy and begins cycling through all
// states and registered themes. Exiting restores the previous theme and state.
func (e *Engine) SetDemoMode(on bool) {
	if on == e.demoMode {
		if on {
			e.enabled = true
		}
		return
	}
	if on {
		e.preDemoTheme = e.activeTheme
		e.preDemoState = e.state
		e.demoMode = true
		e.enabled = true
		e.demoStateElapsed = 0
		e.demoStateIdx = 0
		e.demoThemeIdx = 0

		themes := e.registry.List()
		for i, t := range themes {
			if t.Name == e.activeTheme {
				e.demoThemeIdx = i
				break
			}
		}
		states := AllStates()
		e.state = states[0]
		e.frameIdx = 0
		e.frameElapsed = 0
	} else {
		e.demoMode = false
		e.demoStateElapsed = 0
		if e.preDemoTheme != "" && e.registry.Has(e.preDemoTheme) {
			e.activeTheme = e.preDemoTheme
		}
		if e.preDemoState.IsValid() {
			e.state = e.preDemoState
		}
		e.frameIdx = 0
		e.frameElapsed = 0
	}
}

// ToggleDemoMode toggles demo carousel mode and returns the new state.
func (e *Engine) ToggleDemoMode() bool {
	e.SetDemoMode(!e.demoMode)
	return e.demoMode
}

// FrameInterval returns the effective duration between frames for the current
// theme, state, and SpeedMode. Returns 0 when SpeedMode is SpeedOff.
func (e *Engine) FrameInterval() time.Duration {
	if e.speed == SpeedOff {
		return 0
	}
	theme := e.ActiveTheme()
	if theme == nil {
		return 0
	}
	anim, _, _ := theme.ResolveAnimationForStage(e.Stage(), e.state)
	fps := anim.FPS
	if fps <= 0 {
		fps = DefaultFPSForState(e.state)
	}
	effFPS := float64(fps) * e.speed.Multiplier()
	if effFPS < 0.5 {
		effFPS = 0.5
	}
	if effFPS > 24.0 {
		effFPS = 24.0
	}
	return time.Duration(float64(time.Second) / effFPS)
}

// Tick advances animation playback and (if active) the demo carousel by dt.
func (e *Engine) Tick(dt time.Duration) {
	if !e.enabled || dt <= 0 {
		return
	}

	if e.demoMode {
		e.advanceDemo(dt)
	}

	if e.speed == SpeedOff {
		e.frameIdx = 0
		e.frameElapsed = 0
		return
	}

	theme := e.ActiveTheme()
	if theme == nil {
		return
	}
	anim, _, _ := theme.ResolveAnimationForStage(e.Stage(), e.state)
	if len(anim.Frames) <= 1 {
		e.frameIdx = 0
		e.frameElapsed = 0
		return
	}

	interval := e.FrameInterval()
	if interval <= 0 {
		return
	}

	e.frameElapsed += dt
	for e.frameElapsed >= interval {
		e.frameElapsed -= interval
		e.frameIdx = (e.frameIdx + 1) % len(anim.Frames)
	}
}

func (e *Engine) advanceDemo(dt time.Duration) {
	themes := e.registry.List()
	states := AllStates()
	if len(themes) == 0 || len(states) == 0 {
		return
	}
	if e.demoStateDuration <= 0 {
		e.demoStateDuration = DefaultDemoStateDuration
	}

	e.demoStateElapsed += dt
	for e.demoStateElapsed >= e.demoStateDuration {
		e.demoStateElapsed -= e.demoStateDuration
		e.demoStateIdx++
		if e.demoStateIdx >= len(states) {
			e.demoStateIdx = 0
			e.demoThemeIdx = (e.demoThemeIdx + 1) % len(themes)
			e.activeTheme = themes[e.demoThemeIdx].Name
		}
		e.state = states[e.demoStateIdx]
		e.frameIdx = 0
		e.frameElapsed = 0
	}
}

// CurrentFrame returns the active RenderedFrame for display.
// When SpeedMode is SpeedOff, frame 0 is always returned for reduced motion.
func (e *Engine) CurrentFrame() RenderedFrame {
	theme := e.ActiveTheme()
	if theme == nil {
		return RenderedFrame{
			State:         e.state,
			ReducedMotion: e.speed == SpeedOff,
		}
	}

	stageNum := e.Stage()
	stageName := theme.DisplayName
	if st := theme.StageFor(stageNum); st != nil {
		stageNum = st.Stage
		if st.Name != "" {
			stageName = st.Name
		}
	}
	anim, effState, pal := theme.ResolveAnimationForStage(stageNum, e.state)
	if len(anim.Frames) == 0 {
		return RenderedFrame{
			ThemeName:      theme.Name,
			DisplayName:    theme.DisplayName,
			Stage:          stageNum,
			StageName:      stageName,
			State:          e.state,
			EffectiveState: effState,
			Width:          theme.Width,
			Height:         theme.Height,
			DemoMode:       e.demoMode,
			SubagentCount:  e.subagentCount,
			ReducedMotion:  e.speed == SpeedOff,
		}
	}

	idx := e.frameIdx % len(anim.Frames)
	if idx < 0 {
		idx = 0
	}
	if e.speed == SpeedOff {
		idx = 0
	}

	frame := anim.Frames[idx]
	lines := make([]string, len(frame.Lines))
	for i, l := range frame.Lines {
		lines[i] = ClampAndPadLine(l, theme.Width)
	}
	scheme := e.ColorScheme()
	var ansiLines []string
	if theme.IsPixel() && len(frame.Pixels) > 0 {
		ansiLines = CompileHalfBlockANSIForScheme(frame.Pixels, pal, theme.Width, theme.Height*2, scheme)
	} else if len(frame.ANSILines) > 0 {
		ansiLines = make([]string, len(frame.ANSILines))
		copy(ansiLines, frame.ANSILines)
	}
	var pixels []string
	if len(frame.Pixels) > 0 {
		pixels = make([]string, len(frame.Pixels))
		copy(pixels, frame.Pixels)
	}

	return RenderedFrame{
		ThemeName:      theme.Name,
		DisplayName:    theme.DisplayName,
		Stage:          stageNum,
		StageName:      stageName,
		RenderMode:     theme.EffectiveRenderMode(),
		ColorScheme:    scheme,
		State:          e.state,
		EffectiveState: effState,
		FrameIndex:     idx,
		FrameCount:     len(anim.Frames),
		Width:          theme.Width,
		Height:         theme.Height,
		Color:          frame.Color,
		Lines:          lines,
		ANSILines:      ansiLines,
		Pixels:         pixels,
		Palette:        pal,
		DemoMode:       e.demoMode,
		SubagentCount:  e.subagentCount,
		ReducedMotion:  e.speed == SpeedOff,
	}
}
