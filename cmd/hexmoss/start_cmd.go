package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/1vk3y/hexmoss/pkg/config"
	"github.com/1vk3y/hexmoss/pkg/growth"
	"github.com/1vk3y/hexmoss/pkg/sprite"
)

type startOption struct {
	theme *sprite.Theme
	isEgg bool
}

type startTUIModel struct {
	options     []startOption
	cursor      int
	fastDemo    bool
	chosen      *startOption
	cancelled   bool
	scheme      sprite.ColorScheme
	useColor    bool
	renderer    *lipgloss.Renderer
	profileFile string
	configFile  string
}

func newStartTUIModel(reg *sprite.Registry, profileFile, configFile string, fastDemo bool, scheme sprite.ColorScheme, w io.Writer) startTUIModel {
	var opts []startOption
	for _, st := range reg.Starters() {
		opts = append(opts, startOption{theme: st, isEgg: false})
	}
	for _, eg := range reg.Eggs() {
		opts = append(opts, startOption{theme: eg, isEgg: true})
	}
	return startTUIModel{
		options:     opts,
		cursor:      0,
		fastDemo:    fastDemo,
		scheme:      scheme,
		useColor:    os.Getenv("NO_COLOR") == "",
		renderer:    newUIRenderer(w),
		profileFile: profileFile,
		configFile:  configFile,
	}
}

func (m startTUIModel) Init() tea.Cmd { return nil }

func (m startTUIModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q", "esc":
			m.cancelled = true
			return m, tea.Quit
		case "left", "h", "up", "k":
			if len(m.options) > 0 {
				m.cursor = (m.cursor - 1 + len(m.options)) % len(m.options)
			}
			return m, nil
		case "right", "l", "down", "j", "tab":
			if len(m.options) > 0 {
				m.cursor = (m.cursor + 1) % len(m.options)
			}
			return m, nil
		case "f":
			m.fastDemo = !m.fastDemo
			return m, nil
		case "enter", " ":
			if m.cursor >= 0 && m.cursor < len(m.options) {
				picked := m.options[m.cursor]
				m.chosen = &picked
			}
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m startTUIModel) View() string {
	r := m.renderer
	var b strings.Builder

	b.WriteString(renderBrandHeader(r, "开局选择 / Choose Starter or Mystery Egg"))
	b.WriteString("\n")
	b.WriteString(r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).
		Render("  选择 1 位御三家伙伴立即同行，或挑选 1 枚神秘蛋用 AI 编码热量与真实时间亲自孵化"))
	b.WriteString("\n\n")

	// Selector strip: Starters + Mystery Eggs
	var starterChips, eggChips []string
	for i, opt := range m.options {
		ev := visualForElement(opt.theme.Element)
		label := opt.theme.DisplayName
		var chip string
		if i == m.cursor {
			chip = r.NewStyle().
				Foreground(lipgloss.Color("#0B101A")).
				Background(ev.FG).
				Bold(true).
				Padding(0, 1).
				Render("▸ " + label)
		} else {
			chip = r.NewStyle().
				Foreground(lipgloss.Color("#9FB4D6")).
				Background(lipgloss.Color("#1A2333")).
				Padding(0, 1).
				Render("  " + label)
		}
		if opt.isEgg {
			eggChips = append(eggChips, chip)
		} else {
			starterChips = append(starterChips, chip)
		}
	}

	secStyle := r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).Bold(true)
	b.WriteString("  " + secStyle.Render("御三家 / Starters ") + "  " + strings.Join(starterChips, "  ") + "\n")
	b.WriteString("  " + secStyle.Render("神秘蛋 / Eggs     ") + "  " + strings.Join(eggChips, "  ") + "\n\n")

	// Detailed spotlight card for highlighted option
	if m.cursor >= 0 && m.cursor < len(m.options) {
		opt := m.options[m.cursor]
		th := opt.theme
		ev := visualForElement(th.Element)

		stagePreview := 1
		sprLines := renderSpriteLines(th, stagePreview, sprite.StateIdle, m.scheme, m.useColor)
		capText := th.DisplayName
		if !opt.isEgg {
			if st1 := th.StageFor(1); st1 != nil {
				capText = strings.TrimSpace(formatDexNum(st1.DexNumber) + " " + st1.Title + " (" + st1.Name + ")")
			}
		}
		leftBox := r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ev.Border).
			Padding(1, 2).
			Render(strings.Join(sprLines, "\n") + "\n\n" +
				r.NewStyle().Foreground(ev.FG).Bold(true).Align(lipgloss.Center).Width(22).Render(capText))

		var info []string
		kindTag := r.NewStyle().Foreground(lipgloss.Color("#0B101A")).Background(ev.FG).Bold(true).Padding(0, 1).Render("御三家 Starter")
		if opt.isEgg {
			kindTag = r.NewStyle().Foreground(lipgloss.Color("#0B101A")).Background(lipgloss.Color("#FFD166")).Bold(true).Padding(0, 1).Render("神秘蛋 Mystery Egg")
		}
		info = append(info, r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true).Render(th.DisplayName)+"  "+renderElementBadge(r, th.Element)+"  "+kindTag)
		info = append(info, r.NewStyle().Foreground(lipgloss.Color("#9FB4D6")).Render(th.Description))
		info = append(info, "")

		if !opt.isEgg {
			info = append(info, r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).Bold(true).Render("进化路线 / Evolution Line:"))
			var stages []string
			for _, entry := range th.AtlasEntries() {
				stages = append(stages, fmt.Sprintf("%s %s (%s) Lv.%d", formatDexNum(entry.DexNumber), entry.Title, entry.Name, entry.MinLevel))
			}
			info = append(info, "  "+r.NewStyle().Foreground(ev.FG).Render(strings.Join(stages, "  ──▶  ")))
			info = append(info, "")
			info = append(info, r.NewStyle().Foreground(lipgloss.Color("#637491")).Render("即刻作为活跃伙伴贴附终端，随 AI 编程轮次与 5 维养分成长进化"))
		} else {
			reqMin := growth.DefaultEggRequiredMinutes
			reqHeat := growth.DefaultEggRequiredHeat
			modeBadge := r.NewStyle().Foreground(lipgloss.Color("#9FB4D6")).Background(lipgloss.Color("#1E283A")).Padding(0, 1).Render("标准温育 (2h + 100 热量)")
			if m.fastDemo {
				reqMin = growth.DemoEggRequiredMinutes
				reqHeat = growth.DemoEggRequiredHeat
				modeBadge = r.NewStyle().Foreground(lipgloss.Color("#0B101A")).Background(lipgloss.Color("#FFD166")).Bold(true).Padding(0, 1).Render("快速体验 (1min + 15 热量)")
			}
			var affLabels []string
			for _, a := range th.EggAffinity {
				affLabels = append(affLabels, growth.NutrientLabel(a))
			}
			info = append(info, r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).Render("双因子孵化机制 / Dual-Factor Incubation:")+"  "+modeBadge)
			info = append(info, fmt.Sprintf("  • 真实陪伴时长 ≥ %d 分钟  +  AI 协作热量 ≥ %d", reqMin, reqHeat))
			if len(affLabels) > 0 {
				info = append(info, "  • 亲和养分 / Affinity: "+r.NewStyle().Foreground(ev.FG).Render(strings.Join(affLabels, " · ")))
			}
			info = append(info, "  • 孵化阶段: 温育 ──▶ 摇晃裂纹 ──▶ 强光破壳 (按孵化期养分倾向决定诞生伙伴)")
			info = append(info, r.NewStyle().Foreground(lipgloss.Color("#637491")).Render("按 [f] 可在标准模式与 1 分钟快速体验模式间切换"))
		}

		rightBox := r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#2E4466")).
			Padding(1, 2).
			Render(strings.Join(info, "\n"))

		b.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, leftBox, "  ", rightBox))
		b.WriteString("\n\n")
	}

	keyChip := r.NewStyle().Foreground(lipgloss.Color("#D9E6FA")).Background(lipgloss.Color("#1E283A")).Padding(0, 1)
	helpStyle := r.NewStyle().Foreground(lipgloss.Color("#7387A8"))
	b.WriteString("  " +
		keyChip.Render("←/→/Tab") + helpStyle.Render(" 浏览御三家与神秘蛋  ") +
		keyChip.Render("Enter") + helpStyle.Render(" 确认领养  ") +
		keyChip.Render("f") + helpStyle.Render(" 切换快速孵蛋  ") +
		keyChip.Render("q") + helpStyle.Render(" 取消") + "\n")

	return b.String()
}

func runStartCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		configFile  string
		customDir   string
		pickFlag    string
		fastDemo    bool
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom JSON species packs")
	fs.StringVar(&pickFlag, "pick", "", "Non-interactive pick: starter slug (astra|pyro|sylva) or egg slug (egg_pulse|egg_ember|egg_shadow)")
	fs.BoolVar(&fastDemo, "fast", false, "Use 1-minute fast demo incubation when picking a mystery egg")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if profileFile == growth.DefaultProfilePath() {
		_, _ = growth.MigrateLegacyProfileIfNeeded(profileFile)
	}
	reg, _ := loadRegistry(customDir)

	if strings.TrimSpace(pickFlag) == "" && fs.NArg() > 0 {
		pickFlag = fs.Arg(0)
	}

	var chosen *sprite.Theme
	if strings.TrimSpace(pickFlag) != "" {
		th, ok := reg.Get(pickFlag)
		if !ok {
			fmt.Fprintf(stderr, "error: unknown starter or egg %q (available starters: %s; eggs: %s)\n",
				pickFlag, strings.Join(themeNames(reg.Starters()), ", "), strings.Join(themeNames(reg.Eggs()), ", "))
			return 1
		}
		chosen = th
	} else if !isWriterTTY(stdout) {
		fmt.Fprintf(stderr, "usage: hexmoss start [--pick astra|pyro|sylva|egg_pulse|egg_ember|egg_shadow] [--fast]\n")
		return 2
	} else {
		m := newStartTUIModel(reg, profileFile, configFile, fastDemo, sprite.ColorSchemeDark, stdout)
		p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithOutput(stdout))
		finalModel, err := p.Run()
		if err != nil {
			fmt.Fprintf(stderr, "start tui error: %v\n", err)
			return 1
		}
		fm := finalModel.(startTUIModel)
		if fm.cancelled || fm.chosen == nil {
			return 0
		}
		chosen = fm.chosen.theme
		fastDemo = fm.fastDemo
	}

	now := time.Now().UTC()
	r := newUIRenderer(stdout)

	if chosen.IsEgg() {
		var egg *growth.ActiveEgg
		_, err := growth.UpdateProfileAtomic(profileFile, func(prof *growth.Profile) (bool, error) {
			e, aerr := growth.AdoptEgg(prof, chosen, fastDemo, now)
			if aerr != nil {
				return false, aerr
			}
			egg = e
			return true, nil
		})
		if err != nil {
			fmt.Fprintf(stderr, "error adopting egg: %v\n", err)
			return 1
		}
		ok := r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).Render("🥚")
		fmt.Fprintf(stdout, "%s 已开始温育 %s！需要真实陪伴 ≥ %d 分钟 且 AI 协作热量 ≥ %d。\n",
			ok, chosen.DisplayName, egg.RequiredMinutes, egg.RequiredHeat)
		fmt.Fprintln(stdout, r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).
			Render("  Hexmoss.app 将实时展示蛋壳温育/裂纹状态；随时运行 `hexmoss hatch` 查看孵化进度或破壳！"))
		return 0
	}

	// Adopting a starter via `hexmoss start` switches ActiveSpecies and marks AdoptedAt + Onboarded.
	_, err := growth.UpdateProfileAtomic(profileFile, func(prof *growth.Profile) (bool, error) {
		sp := prof.EnsureSpecies(chosen.Name)
		if sp.AdoptedAt.IsZero() {
			sp.AdoptedAt = now
		}
		prof.ActiveSpecies = chosen.Name
		prof.ActiveEgg = nil
		prof.Onboarded = true
		prof.UpdatedAt = now
		return true, nil
	})
	if err != nil {
		fmt.Fprintf(stderr, "error saving profile: %v\n", err)
		return 1
	}
	if cfg, err := config.Load(configFile); err == nil {
		cfg.ActiveSpecies = chosen.Name
		_ = config.SaveAtomic(configFile, cfg)
	}

	ok := r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true).Render("✦")
	fmt.Fprintf(stdout, "%s 已选择伙伴：%s [%s]！（已实时同步至 Hexmoss.app）\n",
		ok, chosen.DisplayName, sprite.ElementLabel(chosen.Element))
	return 0
}

func runHatchCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hatch", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		configFile  string
		customDir   string
		adoptFlag   string
		fastDemo    bool
		nowFlag     bool
		cancelFlag  bool
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom JSON packs")
	fs.StringVar(&adoptFlag, "adopt", "", "Adopt a mystery egg immediately: egg_pulse | egg_ember | egg_shadow")
	fs.BoolVar(&fastDemo, "fast", false, "Use 1-minute fast demo incubation when used with --adopt")
	fs.BoolVar(&nowFlag, "now", false, "Hatch the active egg immediately once both time & heat gates are satisfied")
	fs.BoolVar(&cancelFlag, "cancel", false, "Cancel current egg incubation and return to your active partner")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if profileFile == growth.DefaultProfilePath() {
		_, _ = growth.MigrateLegacyProfileIfNeeded(profileFile)
	}
	reg, _ := loadRegistry(customDir)
	now := time.Now().UTC()
	r := newUIRenderer(stdout)

	if strings.TrimSpace(adoptFlag) != "" {
		th, ok := reg.Get(adoptFlag)
		if !ok || !th.IsEgg() {
			fmt.Fprintf(stderr, "error: unknown mystery egg %q (available: %s)\n", adoptFlag, strings.Join(themeNames(reg.Eggs()), ", "))
			return 1
		}
		var egg *growth.ActiveEgg
		_, err := growth.UpdateProfileAtomic(profileFile, func(prof *growth.Profile) (bool, error) {
			e, aerr := growth.AdoptEgg(prof, th, fastDemo, now)
			if aerr != nil {
				return false, aerr
			}
			egg = e
			return true, nil
		})
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "🥚 已领养 %s（需真实陪伴 ≥ %d 分钟 + AI 协作热量 ≥ %d）\n",
			th.DisplayName, egg.RequiredMinutes, egg.RequiredHeat)
		return 0
	}

	if cancelFlag {
		_, err := growth.UpdateProfileAtomic(profileFile, func(prof *growth.Profile) (bool, error) {
			prof.ActiveEgg = nil
			prof.UpdatedAt = now
			return true, nil
		})
		if err != nil {
			fmt.Fprintf(stderr, "error saving profile: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "✓ 已取消当前孵蛋，恢复显示原伙伴。")
		return 0
	}

	var (
		activeEgg *growth.ActiveEgg
		hatched   *sprite.Theme
		hatchedSP *growth.SpeciesProgress
		hatchedID string
	)
	_, err := growth.UpdateProfileAtomic(profileFile, func(prof *growth.Profile) (bool, error) {
		if prof.ActiveEgg == nil {
			return false, nil
		}
		changed := growth.SyncEggProgress(prof.ActiveEgg, now)
		if prof.ActiveEgg.ReadyToHatch {
			eggID := prof.ActiveEgg.EggID
			ch, sp, herr := growth.HatchActiveEgg(prof, reg, now)
			if herr != nil {
				return false, herr
			}
			hatched = ch
			hatchedSP = sp
			hatchedID = eggID
			return true, nil
		}
		cp := *prof.ActiveEgg
		activeEgg = &cp
		return changed, nil
	})
	if err != nil {
		fmt.Fprintf(stderr, "error loading/updating profile: %v\n", err)
		return 1
	}

	if hatched != nil {
		if cfg, err := config.Load(configFile); err == nil {
			cfg.ActiveSpecies = hatched.Name
			_ = config.SaveAtomic(configFile, cfg)
		}
		renderHatchCelebration(stdout, r, hatched, hatchedSP, hatchedID)
		return 0
	}

	if activeEgg == nil {
		fmt.Fprintln(stdout, renderBrandHeader(r, "神秘蛋孵化屋 / Mystery Egg Hatchery"))
		fmt.Fprintln(stdout)
		fmt.Fprintln(stdout, r.NewStyle().Foreground(lipgloss.Color("#9FB4D6")).Render("  当前没有正在孵化的神秘蛋。以下 3 枚候选神秘蛋可供挑选："))
		fmt.Fprintln(stdout)
		for _, eg := range reg.Eggs() {
			ev := visualForElement(eg.Element)
			fmt.Fprintf(stdout, "  🥚 %s  %s  %s\n     %s\n",
				r.NewStyle().Foreground(ev.FG).Bold(true).Render(padRightDisplay(eg.DisplayName, 22)),
				renderElementBadge(r, eg.Element),
				r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).Render("("+eg.Name+")"),
				r.NewStyle().Foreground(lipgloss.Color("#8EA3C4")).Render(eg.Description),
			)
		}
		fmt.Fprintln(stdout, r.NewStyle().Foreground(lipgloss.Color("#637491")).
			Render("\n  Tip: 运行 `hexmoss start` 交互挑选，或 `hexmoss hatch --adopt egg_pulse` 直接开始温育（加 `--fast` 体验 1 分钟速孵）"))
		return 0
	}

	egg := activeEgg

	if nowFlag {
		elapsed, tPct := egg.TimeProgress(now)
		hPct := egg.HeatProgress()
		fmt.Fprintf(stderr, "egg not ready yet: time %.0f/%d min (%d%%), heat %d/%d (%d%%)\n",
			elapsed, egg.RequiredMinutes, tPct, egg.CurrentHeat, egg.RequiredHeat, hPct)
		return 1
	}

	// Render live incubation status card
	eggTheme, _ := reg.Get(egg.EggID)
	ev := visualForElement("cosmic")
	eggTitle := egg.EggID
	if eggTheme != nil {
		ev = visualForElement(eggTheme.Element)
		eggTitle = eggTheme.DisplayName
	}

	useColor := os.Getenv("NO_COLOR") == ""
	sprLines := renderSpriteLines(eggTheme, egg.Stage, sprite.StateHatching, sprite.ColorSchemeDark, useColor)
	stageWord := map[int]string{1: "阶段 1 · 静置温育", 2: "阶段 2 · 摇晃裂纹", 3: "阶段 3 · 破壳在即"}[egg.Stage]

	leftCard := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ev.Border).
		Padding(1, 2).
		Render(strings.Join(sprLines, "\n") + "\n\n" +
			r.NewStyle().Foreground(ev.FG).Bold(true).Align(lipgloss.Center).Width(22).Render(stageWord))

	elapsedMin, tPct := egg.TimeProgress(now)
	hPct := egg.HeatProgress()
	overall := egg.OverallProgress(now)
	timeBar := renderColoredProgressBar(r, tPct, 18, "#64D2FF")
	heatBar := renderColoredProgressBar(r, hPct, 18, "#FFAB5E")
	domKey, domVal := egg.Nutrients.Dominant()

	rightLines := []string{
		r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true).Render("🥚 "+eggTitle) + "  " +
			r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).Render(fmt.Sprintf("%d%%", overall)),
		"",
		fmt.Sprintf("%s  %s  %s",
			r.NewStyle().Foreground(lipgloss.Color("#9FB4D6")).Render("陪伴时长 / Time"),
			timeBar,
			r.NewStyle().Foreground(lipgloss.Color("#E5EDF8")).Render(fmt.Sprintf("%.0f/%d min (%d%%)", elapsedMin, egg.RequiredMinutes, tPct)),
		),
		fmt.Sprintf("%s  %s  %s",
			r.NewStyle().Foreground(lipgloss.Color("#9FB4D6")).Render("协作热量 / Heat"),
			heatBar,
			r.NewStyle().Foreground(lipgloss.Color("#E5EDF8")).Render(fmt.Sprintf("%d/%d (%d%%)", egg.CurrentHeat, egg.RequiredHeat, hPct)),
		),
		"",
		r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).Render(
			fmt.Sprintf("孵化养分倾向: %s (%d)  ·  两项均达 100%% 后运行 `hexmoss hatch` 破壳！", growth.NutrientLabel(domKey), domVal),
		),
	}
	rightCard := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2E4466")).
		Padding(1, 2).
		Render(strings.Join(rightLines, "\n"))

	fmt.Fprintln(stdout, renderBrandHeader(r, "神秘蛋孵化进度 / Egg Incubation"))
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, lipgloss.JoinHorizontal(lipgloss.Top, leftCard, "  ", rightCard))
	return 0
}

func renderHatchCelebration(stdout io.Writer, r *lipgloss.Renderer, chosen *sprite.Theme, sp *growth.SpeciesProgress, eggID string) {
	ev := visualForElement(chosen.Element)
	useColor := os.Getenv("NO_COLOR") == ""
	sprLines := renderSpriteLines(chosen, sp.EffectiveDisplayStage(), sprite.StateWorking, sprite.ColorSchemeDark, useColor)

	leftCard := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#FFD166")).
		Padding(1, 2).
		Render(strings.Join(sprLines, "\n"))

	rightLines := []string{
		r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).Render("✨ 咔嚓！神秘蛋破壳诞生！ / EGG HATCHED!"),
		"",
		r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true).Render(chosen.DisplayName) + "  " + renderElementBadge(r, chosen.Element),
		r.NewStyle().Foreground(lipgloss.Color("#9FB4D6")).Render(chosen.Description),
		"",
		r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Render(fmt.Sprintf("已登记入图鉴并设为当前伙伴（来源：%s · Lv.%d），Hexmoss.app 同步登场！", eggID, sp.Level)),
	}
	rightCard := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ev.Border).
		Padding(1, 2).
		Render(strings.Join(rightLines, "\n"))

	fmt.Fprintln(stdout, renderBrandHeader(r, "破壳诞生 / Hatch Celebration"))
	fmt.Fprintln(stdout)
	fmt.Fprintln(stdout, lipgloss.JoinHorizontal(lipgloss.Top, leftCard, "  ", rightCard))
}

func themeNames(list []*sprite.Theme) []string {
	out := make([]string, len(list))
	for i, th := range list {
		out[i] = th.Name
	}
	return out
}
