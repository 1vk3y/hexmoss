package main

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/1vk3y/hexmoss/pkg/config"
	"github.com/1vk3y/hexmoss/pkg/growth"
)

type configTUIModel struct {
	configPath string
	cfg        config.Config
	specs      []config.KeySpec
	species    []string
	cursor     int
	statusMsg  string
	statusErr  bool
	width      int
	renderer   *lipgloss.Renderer
}

func newConfigTUIModel(configPath string, cfg config.Config, species []string, w io.Writer) configTUIModel {
	if cfg.Version == 0 {
		cfg = config.DefaultConfig()
	}
	if len(species) == 0 {
		species = []string{"astra", "pyro"}
	}
	return configTUIModel{
		configPath: configPath,
		cfg:        cfg,
		specs:      config.AllKeySpecs(),
		species:    species,
		renderer:   newUIRenderer(w),
	}
}

func (m configTUIModel) Init() tea.Cmd {
	return nil
}

func (m configTUIModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q", "esc":
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			} else {
				m.cursor = len(m.specs) - 1
			}
			return m, nil
		case "down", "j":
			if m.cursor < len(m.specs)-1 {
				m.cursor++
			} else {
				m.cursor = 0
			}
			return m, nil
		case "enter", " ", "right", "l":
			m.stepCurrent(1)
			return m, nil
		case "left", "h":
			m.stepCurrent(-1)
			return m, nil
		case "r":
			m.cfg = config.DefaultConfig()
			m.persist("已重置全部配置为默认值 / Reset all settings to defaults", "")
			return m, nil
		}
	}
	return m, nil
}

func (m *configTUIModel) stepCurrent(dir int) {
	if m.cursor < 0 || m.cursor >= len(m.specs) {
		return
	}
	spec := m.specs[m.cursor]
	curVal, _ := m.cfg.Get(spec.Key)
	var nextVal string

	switch spec.Key {
	case "active_species":
		nextVal = cycleList(m.species, curVal, dir)
	case "placement":
		nextVal = cycleList([]string{"attached", "floating"}, curVal, dir)
	case "text_interaction":
		nextVal = cycleList([]string{"terrain", "dodge", "off"}, curVal, dir)
	case "scale":
		nextVal = cycleList([]string{"small", "medium", "large"}, curVal, dir)
	case "speed":
		nextVal = cycleList([]string{"fast", "medium", "slow", "off"}, curVal, dir)
	case "locale":
		nextVal = cycleList([]string{"zh", "en"}, curVal, dir)
	case "terminal_only", "occlusion_sync", "iterm_automation", "avoid_text", "click_through", "pop_out_urgent", "show_pill_on_hover":
		if curVal == "true" {
			nextVal = "false"
		} else {
			nextVal = "true"
		}
	case "anchor_inset_right", "anchor_inset_bottom":
		curN, _ := strconv.Atoi(curVal)
		nextN := curN + dir*4
		if nextN < 0 {
			nextN = 0
		}
		if nextN > 600 {
			nextN = 600
		}
		nextVal = strconv.Itoa(nextN)
	default:
		return
	}

	if err := m.cfg.Set(spec.Key, nextVal); err != nil {
		m.statusMsg = fmt.Sprintf("✕ %v", err)
		m.statusErr = true
		return
	}
	m.persist(fmt.Sprintf("✓ %s = %s  (已实时同步至 Hexmoss.app)", spec.Key, nextVal), spec.Key)
}

func (m *configTUIModel) persist(okMsg string, changedKey string) {
	if err := config.SaveAtomic(m.configPath, m.cfg); err != nil {
		m.statusMsg = fmt.Sprintf("✕ 保存失败: %v", err)
		m.statusErr = true
		return
	}
	if (changedKey == "active_species" || changedKey == "") && m.configPath == config.DefaultConfigPath() {
		profPath := growth.DefaultProfilePath()
		_, _ = growth.MigrateLegacyProfileIfNeeded(profPath)
		_, _ = growth.UpdateProfileAtomic(profPath, func(prof *growth.Profile) (bool, error) {
			prof.ActiveSpecies = m.cfg.ActiveSpecies
			prof.EnsureSpecies(m.cfg.ActiveSpecies)
			return true, nil
		})
	}
	m.statusMsg = okMsg
	m.statusErr = false
}

func cycleList(options []string, current string, dir int) string {
	if len(options) == 0 {
		return current
	}
	idx := 0
	for i, opt := range options {
		if strings.EqualFold(opt, current) {
			idx = i
			break
		}
	}
	next := (idx + dir) % len(options)
	if next < 0 {
		next += len(options)
	}
	return options[next]
}

func (m configTUIModel) View() string {
	r := m.renderer
	var b strings.Builder

	b.WriteString(renderBrandHeader(r, "配置中心 / Interactive Settings"))
	b.WriteString("\n")
	b.WriteString(r.NewStyle().Foreground(lipgloss.Color("#6E82A6")).Render("  " + m.configPath + "  ·  与 Hexmoss.app 双向实时热同步"))
	b.WriteString("\n\n")

	rowActive := r.NewStyle().Background(lipgloss.Color("#17253A")).Foreground(lipgloss.Color("#F0F6FF")).Bold(true)
	keyDim := r.NewStyle().Foreground(lipgloss.Color("#B8C7E0"))
	onBadge := r.NewStyle().Foreground(lipgloss.Color("#0B1410")).Background(lipgloss.Color("#4CE0C5")).Bold(true).Padding(0, 1)
	offBadge := r.NewStyle().Foreground(lipgloss.Color("#9AA9C2")).Background(lipgloss.Color("#232B3A")).Padding(0, 1)
	enumBadge := r.NewStyle().Foreground(lipgloss.Color("#FFE066")).Background(lipgloss.Color("#282518")).Bold(true).Padding(0, 1)
	modMark := r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true)
	defHint := r.NewStyle().Foreground(lipgloss.Color("#637491"))

	var rows []string
	for i, spec := range m.specs {
		val, _ := m.cfg.Get(spec.Key)
		isSelected := (i == m.cursor)
		pointer := "  "
		if isSelected {
			pointer = r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true).Render("▸ ")
		}

		mark := " "
		if val != spec.Default {
			mark = modMark.Render("*")
		}

		var valWidget string
		switch spec.Key {
		case "terminal_only", "occlusion_sync", "iterm_automation", "avoid_text", "click_through", "pop_out_urgent", "show_pill_on_hover":
			if val == "true" {
				valWidget = onBadge.Render("● ON ")
			} else {
				valWidget = offBadge.Render("○ OFF")
			}
		case "anchor_inset_right", "anchor_inset_bottom":
			valWidget = enumBadge.Render(fmt.Sprintf("◀ %3s pt ▶", val))
		default:
			valWidget = enumBadge.Render(fmt.Sprintf("◀ %-9s ▶", val))
		}

		keyText := padRightDisplay(spec.Key, 20)
		labelShort := shortConfigLabel(spec.Key)
		labelText := padRightDisplay(labelShort, 26)

		var line string
		if isSelected {
			line = pointer + mark + " " + rowActive.Render(keyText) + " " + valWidget + "  " + rowActive.Render(labelText)
		} else {
			line = pointer + mark + " " + keyDim.Render(keyText) + " " + valWidget + "  " + defHint.Render(labelText)
		}
		rows = append(rows, line)
	}

	panelBox := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2E4466")).
		Padding(0, 1).
		Render(strings.Join(rows, "\n"))
	b.WriteString(panelBox)
	b.WriteString("\n")

	// Highlighted key detail + live save status
	if m.cursor >= 0 && m.cursor < len(m.specs) {
		cur := m.specs[m.cursor]
		detail := r.NewStyle().Foreground(lipgloss.Color("#D5E2F5")).Render("  " + cur.Description)
		defStr := defHint.Render("  (默认: " + cur.Default + ")")
		b.WriteString(detail + defStr + "\n")
	}

	if m.statusMsg != "" {
		stStyle := r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true)
		if m.statusErr {
			stStyle = r.NewStyle().Foreground(lipgloss.Color("#FF5A73")).Bold(true)
		}
		b.WriteString("  " + stStyle.Render(m.statusMsg) + "\n")
	} else {
		b.WriteString("\n")
	}

	helpStyle := r.NewStyle().Foreground(lipgloss.Color("#7387A8"))
	keyChip := r.NewStyle().Foreground(lipgloss.Color("#D9E6FA")).Background(lipgloss.Color("#1E283A")).Padding(0, 1)
	b.WriteString("  " +
		keyChip.Render("↑/↓") + helpStyle.Render(" 移动  ") +
		keyChip.Render("Space/Enter/←/→") + helpStyle.Render(" 修改并实时同步  ") +
		keyChip.Render("r") + helpStyle.Render(" 重置默认  ") +
		keyChip.Render("q") + helpStyle.Render(" 退出") + "\n")

	return b.String()
}

func shortConfigLabel(key string) string {
	switch key {
	case "active_species":
		return "活跃伙伴物种"
	case "placement":
		return "贴附窗口 / 全局悬浮"
	case "terminal_only":
		return "仅在 Agent 终端显示"
	case "occlusion_sync":
		return "同层级自然遮挡"
	case "iterm_automation":
		return "iTerm2 增强联动(需自动化权限)"
	case "avoid_text":
		return "文字避让与互动总开关"
	case "text_interaction":
		return "文字生态互动模式"
	case "click_through":
		return "常驻点击穿透"
	case "pop_out_urgent":
		return "审批/报错突破遮挡"
	case "show_pill_on_hover":
		return "悬停显示底部胶囊(#编号/状态)"
	case "scale":
		return "像素尺寸大小"
	case "speed":
		return "动画播放速度"
	case "locale":
		return "语言对照模式"
	case "anchor_inset_right":
		return "窗口右侧边距"
	case "anchor_inset_bottom":
		return "窗口底部边距"
	default:
		return key
	}
}
