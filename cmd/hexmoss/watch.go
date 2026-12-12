package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/1vk3y/hexmoss/pkg/adapter"
	"github.com/1vk3y/hexmoss/pkg/growth"
	"github.com/1vk3y/hexmoss/pkg/sprite"
)

const (
	watchTickInterval = 90 * time.Millisecond
	watchPollInterval = 250 * time.Millisecond
)

type watchTickMsg time.Time
type watchPollMsg struct {
	modTime time.Time
	ev      *adapter.Event
	changed bool
}

type watchModel struct {
	engine    *sprite.Engine
	stateFile string
	idleAfter time.Duration
	minimal   bool

	width  int
	height int

	lastMod   time.Time
	lastEvent *adapter.Event
	manual    bool
	showHelp  bool
	nowFn     func() time.Time
}

func newWatchModel(eng *sprite.Engine, stateFile string, idleAfter time.Duration, minimal bool) watchModel {
	m := watchModel{
		engine:    eng,
		stateFile: stateFile,
		idleAfter: idleAfter,
		minimal:   minimal,
		width:     28,
		height:    14,
		nowFn:     time.Now,
	}
	m.syncStageFromProfile()
	return m
}

func (m *watchModel) syncStageFromProfile() {
	if m.engine == nil || strings.TrimSpace(m.stateFile) == "" {
		return
	}
	profPath := growth.ProfilePathForState(m.stateFile)
	if prof, err := growth.LoadProfile(profPath); err == nil && prof != nil {
		sp := prof.EnsureSpecies(m.engine.ActiveThemeName())
		m.engine.SetStage(sp.EffectiveDisplayStage())
	}
}

func (m watchModel) Init() tea.Cmd {
	return tea.Batch(
		scheduleWatchTick(),
		pollWatchStateCmd(m.stateFile, m.lastMod),
	)
}

func scheduleWatchTick() tea.Cmd {
	return tea.Tick(watchTickInterval, func(t time.Time) tea.Msg {
		return watchTickMsg(t)
	})
}

func pollWatchStateCmd(path string, lastMod time.Time) tea.Cmd {
	return tea.Tick(watchPollInterval, func(time.Time) tea.Msg {
		if strings.TrimSpace(path) == "" {
			return watchPollMsg{}
		}
		info, err := os.Stat(path)
		if err != nil {
			return watchPollMsg{}
		}
		mt := info.ModTime()
		if !lastMod.IsZero() && mt.Equal(lastMod) {
			return watchPollMsg{}
		}
		ev, err := adapter.ReadEvent(path)
		if err != nil {
			return watchPollMsg{modTime: mt}
		}
		return watchPollMsg{modTime: mt, ev: &ev, changed: true}
	})
}

func (m watchModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case watchTickMsg:
		m.engine.Tick(watchTickInterval)
		if !m.engine.DemoMode() && !m.manual && m.lastEvent != nil {
			eff, stale := m.lastEvent.EffectiveState(m.nowFn().UTC(), m.idleAfter)
			if stale && m.engine.State() != eff {
				m.engine.SetState(eff)
			}
		}
		return m, scheduleWatchTick()

	case watchPollMsg:
		if !msg.modTime.IsZero() {
			m.lastMod = msg.modTime
		}
		if msg.changed && msg.ev != nil {
			evCopy := *msg.ev
			m.lastEvent = &evCopy
			m.manual = false
			if !m.engine.DemoMode() {
				eff, _ := evCopy.EffectiveState(m.nowFn().UTC(), m.idleAfter)
				m.applyEventToEngine(evCopy, eff)
				m.syncStageFromProfile()
			}
		}
		return m, pollWatchStateCmd(m.stateFile, m.lastMod)

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "esc", "q":
			return m, tea.Quit
		case "t", "n":
			m.cycleTheme()
		case "c":
			if m.engine.ColorScheme() == sprite.ColorSchemeDark {
				_ = m.engine.SetColorScheme(sprite.ColorSchemeLight)
			} else {
				_ = m.engine.SetColorScheme(sprite.ColorSchemeDark)
			}
		case "d":
			m.engine.ToggleDemoMode()
		case "s":
			m.cycleSpeed()
		case "h", "?":
			m.showHelp = !m.showHelp
		case "1":
			m.setManualState(sprite.StateIdle, 0)
		case "2":
			m.setManualState(sprite.StateWorking, 0)
		case "3":
			m.setManualState(sprite.StateSubagentsRunning, 2)
		case "4":
			m.setManualState(sprite.StateWaitingApproval, 0)
		case "5":
			m.setManualState(sprite.StateError, 0)
		}
	}
	return m, nil
}

func (m *watchModel) applyEventToEngine(ev adapter.Event, effectiveState sprite.BuddyState) {
	if effectiveState == sprite.StateSubagentsRunning {
		count := ev.SubagentCount
		if count <= 0 {
			count = 1
		}
		subs := make([]sprite.SubagentInfo, count)
		for i := 0; i < count; i++ {
			subs[i] = sprite.SubagentInfo{Status: "running"}
		}
		m.engine.ApplySnapshot(sprite.SessionSnapshot{
			AgentState: "working",
			Subagents:  subs,
		})
		return
	}
	if effectiveState == sprite.StateWaitingApproval {
		m.engine.ApplySnapshot(sprite.SessionSnapshot{
			AgentState:              "tool_use",
			ToolConfirmationPending: true,
		})
		return
	}
	m.engine.ApplySnapshot(sprite.SessionSnapshot{
		AgentState: string(effectiveState),
	})
}

func (m *watchModel) setManualState(st sprite.BuddyState, subagents int) {
	if m.engine.DemoMode() {
		m.engine.SetDemoMode(false)
	}
	m.manual = true
	m.applyEventToEngine(adapter.Event{State: st, SubagentCount: subagents}, st)
}

func (m *watchModel) cycleTheme() {
	names := m.engine.Registry().Names()
	if len(names) <= 1 {
		return
	}
	cur := m.engine.ActiveThemeName()
	for i, n := range names {
		if n == cur {
			_, _ = m.engine.SelectTheme(names[(i+1)%len(names)])
			m.syncStageFromProfile()
			return
		}
	}
	_, _ = m.engine.SelectTheme(names[0])
	m.syncStageFromProfile()
}

func (m *watchModel) cycleSpeed() {
	order := []sprite.SpeedMode{sprite.SpeedFast, sprite.SpeedMedium, sprite.SpeedSlow, sprite.SpeedOff}
	cur := m.engine.Speed()
	for i, s := range order {
		if s == cur {
			_ = m.engine.SetSpeed(order[(i+1)%len(order)])
			return
		}
	}
	_ = m.engine.SetSpeed(sprite.SpeedMedium)
}

func (m watchModel) View() string {
	w := m.width
	h := m.height
	if w < 1 {
		w = 28
	}
	if h < 1 {
		h = 12
	}

	frame := m.engine.CurrentFrame()
	useANSI := os.Getenv("NO_COLOR") == ""

	needW := frame.Width
	needH := frame.Height + 2
	if w < needW || h < needH {
		caption := sprite.FloatingCaptionText(frame)
		line := centerPlain(caption, w)
		return verticalCenter([]string{line}, h)
	}

	dockLines := sprite.RenderFloatingDock(frame, useANSI)
	dockVisW := frame.Width + sprite.FloatingMarginExtraWidth
	if w < dockVisW {
		trimmed := make([]string, len(dockLines))
		for i, dl := range dockLines {
			if len(dl) >= 2 && dl[0] == ' ' && dl[len(dl)-1] == ' ' {
				trimmed[i] = dl[1 : len(dl)-1]
			} else {
				trimmed[i] = dl
			}
		}
		dockLines = trimmed
		dockVisW = frame.Width
	}

	leftPad := (w - dockVisW) / 2
	if leftPad < 0 {
		leftPad = 0
	}
	padStr := strings.Repeat(" ", leftPad)

	content := make([]string, 0, len(dockLines)+3)
	for _, dl := range dockLines {
		content = append(content, padStr+dl)
	}

	if !m.minimal {
		sub := m.subLabel(frame)
		if sub != "" && h >= len(content)+1 {
			content = append(content, centerDim(sub, w, useANSI, frame.ColorScheme))
		}
	}

	if m.showHelp && h >= len(content)+2 {
		content = append(content, "")
		content = append(content, centerDim("t:species c:bg d:demo 1-5 q", w, useANSI, frame.ColorScheme))
	}

	return verticalCenter(content, h)
}

func (m watchModel) subLabel(frame sprite.RenderedFrame) string {
	if frame.DemoMode {
		return "demo carousel"
	}
	if m.manual {
		return frame.ThemeName + " · preview"
	}
	if m.lastEvent == nil {
		return frame.ThemeName + " · ready"
	}
	_, stale := m.lastEvent.EffectiveState(m.nowFn().UTC(), m.idleAfter)
	src := string(m.lastEvent.Source)
	if src == "" {
		src = frame.ThemeName
	}
	if !stale && m.lastEvent.Label != "" && frame.State != sprite.StateIdle {
		return fmt.Sprintf("%s · %s", src, m.lastEvent.Label)
	}
	return src
}

func centerPlain(s string, width int) string {
	clean := sprite.TruncateToWidth(sprite.SanitizeLine(s), width)
	dw := sprite.DisplayWidth(clean)
	pad := (width - dw) / 2
	if pad < 0 {
		pad = 0
	}
	return strings.Repeat(" ", pad) + clean
}

func centerDim(s string, width int, useANSI bool, scheme sprite.ColorScheme) string {
	clean := sprite.TruncateToWidth(sprite.SanitizeLine(s), width)
	dw := sprite.DisplayWidth(clean)
	pad := (width - dw) / 2
	if pad < 0 {
		pad = 0
	}
	if !useANSI {
		return strings.Repeat(" ", pad) + clean
	}
	code := "\x1b[38;2;92;104;128m"
	if scheme == sprite.ColorSchemeLight {
		code = "\x1b[38;2;120;132;152m"
	}
	return strings.Repeat(" ", pad) + code + clean + "\x1b[0m"
}

func verticalCenter(lines []string, height int) string {
	if len(lines) >= height {
		return strings.Join(lines[:height], "\n")
	}
	topPad := (height - len(lines)) / 2
	out := make([]string, 0, height)
	for i := 0; i < topPad; i++ {
		out = append(out, "")
	}
	out = append(out, lines...)
	for len(out) < height {
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}
