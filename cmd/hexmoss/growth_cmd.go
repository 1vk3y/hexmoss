package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/1vk3y/hexmoss/pkg/config"
	"github.com/1vk3y/hexmoss/pkg/growth"
	"github.com/1vk3y/hexmoss/pkg/sprite"
)

func runStatsCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		configFile  string
		customDir   string
		schemeFlag  string
		asJSON      bool
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom JSON species packs")
	fs.StringVar(&schemeFlag, "color-scheme", "dark", "Color scheme for portrait: auto, dark, or light")
	fs.BoolVar(&asJSON, "json", false, "Output raw growth profile JSON")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if profileFile == growth.DefaultProfilePath() {
		_, _ = growth.MigrateLegacyProfileIfNeeded(profileFile)
	}
	prof, _ := growth.LoadProfile(profileFile)
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(prof); err != nil {
			fmt.Fprintf(stderr, "error encoding profile: %v\n", err)
			return 1
		}
		return 0
	}

	scheme, err := resolveColorSchemeFlag(schemeFlag)
	if err != nil {
		scheme = sprite.ColorSchemeDark
	}
	useColor := os.Getenv("NO_COLOR") == ""
	r := newUIRenderer(stdout)

	reg, _ := loadRegistry(customDir)
	appCfg, _ := config.Load(configFile)
	sp := prof.EnsureSpecies(prof.ActiveSpecies)
	th, _ := reg.Get(sp.Species)
	progTheme := reg.ResolveProgressionTheme(appCfg.ProgressionTheme, th)

	stageTitle := sp.Species
	dexTag := ""
	elemKey := "cosmic"
	if th != nil {
		elemKey = th.Element
		if st := th.StageFor(sp.EffectiveDisplayStage()); st != nil {
			if st.Title != "" && st.Name != "" {
				stageTitle = fmt.Sprintf("%s (%s)", st.Title, st.Name)
			} else if st.Name != "" {
				stageTitle = st.Name
			}
			dexTag = formatDexNum(st.DexNumber)
		}
	}
	ev := visualForElement(elemKey)

	needXP := growth.XPForNextLevel(sp.Level)
	pct := 100
	if sp.Level < growth.MaxLevel && needXP > 0 {
		pct = (sp.XP * 100) / needXP
	}
	bar := renderColoredProgressBar(r, pct, 20, ev.FG)

	unlockedAtlas, totalAtlas := countAtlasProgress(reg, prof)
	allAch := growth.AllAchievements()

	fmt.Fprintln(stdout, renderBrandHeader(r, "成长档案 / Growth Profile"))
	fmt.Fprintln(stdout)

	// Left: TrueColor pixel portrait card
	chromaHue := 0
	if sp.Chroma {
		chromaHue = sp.ChromaHueShift
	}
	portraitLines := renderSpriteLinesChroma(th, sp.EffectiveDisplayStage(), sprite.StateIdle, scheme, useColor, chromaHue)
	displayLabel := stageTitle
	if sp.Nickname != "" {
		displayLabel = sp.Nickname
	}
	if sp.Chroma {
		displayLabel = "✦ " + displayLabel
	}
	portraitCaption := r.NewStyle().Foreground(ev.FG).Bold(true).Align(lipgloss.Center).Width(24).
		Render(strings.TrimSpace(dexTag + " " + displayLabel))
	portraitBody := strings.Join(portraitLines, "\n") + "\n\n" + portraitCaption
	portraitCard := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ev.Border).
		Padding(1, 2).
		Render(portraitBody)

	// Right: Partner growth & KPI card
	headerName := stageTitle
	if sp.Nickname != "" {
		headerName = fmt.Sprintf("%s · %s", sp.Nickname, stageTitle)
	}
	titleLine := r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true).Render(headerName) +
		"  " + renderElementBadge(r, elemKey) +
		"  " + r.NewStyle().Foreground(lipgloss.Color("#9FB4D6")).Background(lipgloss.Color("#1E283A")).Padding(0, 1).
		Render(fmt.Sprintf("Stage %d", sp.EffectiveDisplayStage()))
	if th != nil {
		titleLine += "  " + r.NewStyle().Foreground(lipgloss.Color("#C29BFF")).Background(lipgloss.Color("#201830")).Padding(0, 1).
			Render(sprite.LocomotionLabel(th.LocomotionForStage(sp.EffectiveDisplayStage())))
	}
	titleLine += "  " + r.NewStyle().Foreground(lipgloss.Color("#FFD599")).Background(lipgloss.Color("#2C2115")).Padding(0, 1).
		Render(growth.PersonalityLabel(string(sp.EffectivePersonality())))
	if sp.Locked {
		titleLine += "  " + r.NewStyle().Foreground(lipgloss.Color("#0B101A")).Background(lipgloss.Color("#FFD166")).Bold(true).Padding(0, 1).
			Render("🔒 定形锁 Lock")
	} else if sp.PendingEvolutionStage > sp.Stage {
		titleLine += "  " + r.NewStyle().Foreground(lipgloss.Color("#0B101A")).Background(lipgloss.Color("#4CE0C5")).Bold(true).Padding(0, 1).
			Render("✨ 可进化! 运行 hexmoss evolve")
	}
	if th != nil && th.Creator != nil && th.Creator.Handle != "" {
		cBadge := "✦ by " + th.Creator.Handle
		if th.Creator.Tag != "" {
			cBadge += " · " + th.Creator.Tag
		}
		titleLine += "  " + r.NewStyle().Foreground(lipgloss.Color("#FFE066")).Background(lipgloss.Color("#282112")).Padding(0, 1).Render(cBadge)
	}
	if sp.Chroma {
		titleLine += "  " + r.NewStyle().Foreground(lipgloss.Color("#0B101A")).Background(lipgloss.Color("#E879F9")).Bold(true).Padding(0, 1).
			Render(fmt.Sprintf("✦ 棱彩 Chroma +%d°", sp.ChromaHueShift))
	}
	if sp.OriginalTrainer != "" {
		titleLine += "  " + r.NewStyle().Foreground(lipgloss.Color("#7BF7DE")).Background(lipgloss.Color("#162A35")).Padding(0, 1).
			Render("⇄ OT: "+sp.OriginalTrainer)
	}
	if th != nil && th.DLCPack != "" {
		dlcTitle := th.DLCPack
		if m, ok := reg.DLC(th.DLCPack); ok && m != nil {
			dlcTitle = m.EffectiveTitle()
		}
		titleLine += "  " + r.NewStyle().Foreground(lipgloss.Color("#C29BFF")).Background(lipgloss.Color("#231938")).Padding(0, 1).
			Render("📦 "+dlcTitle)
	}

	lvBadge := progTheme.FormatLevelBadge(sp.Level, appCfg.Locale)
	var lvLine string
	if sp.Level >= growth.MaxLevel {
		lvLine = r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).Render(lvBadge+" MAX") +
			"  " + bar + "  " + r.NewStyle().Foreground(lipgloss.Color("#9FB4D6")).Render(fmt.Sprintf("Total %d XP", sp.TotalXP))
	} else {
		lvLine = r.NewStyle().Foreground(ev.FG).Bold(true).Render(lvBadge) +
			"  " + bar + "  " + r.NewStyle().Foreground(lipgloss.Color("#D5E2F5")).Render(fmt.Sprintf("%d/%d XP (%d%%)", sp.XP, needXP, pct))
	}

	kpiStyle := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2C3B54")).
		Padding(0, 1)
	kpiLabel := r.NewStyle().Foreground(lipgloss.Color("#7D95BD"))
	kpiVal := r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true)

	kpiRow := lipgloss.JoinHorizontal(lipgloss.Top,
		kpiStyle.Render(kpiLabel.Render("图鉴 Atlas  ")+kpiVal.Render(fmt.Sprintf("%d/%d", unlockedAtlas, totalAtlas))),
		" ",
		kpiStyle.Render(kpiLabel.Render("成就 Ach  ")+kpiVal.Render(fmt.Sprintf("%d/%d", len(prof.Achievements), len(allAch)))),
		" ",
		kpiStyle.Render(kpiLabel.Render("连击 Streak  ")+kpiVal.Render(fmt.Sprintf("%d天", prof.StreakDays))),
	)

	dimLabel := r.NewStyle().Foreground(lipgloss.Color("#7D95BD"))
	numStyle := r.NewStyle().Foreground(lipgloss.Color("#E5EDF8")).Bold(true)
	activityLine := fmt.Sprintf("%s %s   %s %s   %s %s   %s %s   %s %s",
		dimLabel.Render("轮次 Turns"), numStyle.Render(strconv.Itoa(prof.TotalTurns)),
		dimLabel.Render("工具 Tools"), numStyle.Render(strconv.Itoa(prof.TotalTools)),
		dimLabel.Render("协作 Swarm"), numStyle.Render(strconv.Itoa(prof.TotalSubagentRuns)),
		dimLabel.Render("审批 Approvals"), numStyle.Render(strconv.Itoa(prof.TotalApprovals)),
		dimLabel.Render("修复 Recoveries"), numStyle.Render(strconv.Itoa(prof.TotalRecoveries)),
	)

	var cliChips string
	if len(prof.CLICounts) > 0 {
		keys := make([]string, 0, len(prof.CLICounts))
		for k := range prof.CLICounts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		chipStyle := r.NewStyle().Foreground(lipgloss.Color("#7BF7DE")).Background(lipgloss.Color("#162A35")).Padding(0, 1)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, chipStyle.Render(fmt.Sprintf("%s ×%d", k, prof.CLICounts[k])))
		}
		cliChips = dimLabel.Render("AI CLIs   ") + strings.Join(parts, " ")
	} else {
		cliChips = dimLabel.Render("AI CLIs   等待首次会话事件...")
	}

	rightBody := strings.Join([]string{
		titleLine,
		"",
		lvLine,
		"",
		kpiRow,
		"",
		activityLine,
		cliChips,
	}, "\n")
	rightCard := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2E4466")).
		Padding(1, 2).
		Render(rightBody)

	fmt.Fprintln(stdout, lipgloss.JoinHorizontal(lipgloss.Top, portraitCard, "  ", rightCard))

	// Active Egg Banner (if incubating)
	if prof.ActiveEgg != nil {
		now := time.Now().UTC()
		egg := prof.ActiveEgg
		growth.SyncEggProgress(egg, now)
		elapsedMin, tPct := egg.TimeProgress(now)
		hPct := egg.HeatProgress()
		eggName := egg.EggID
		if eth, ok := reg.Get(egg.EggID); ok {
			eggName = eth.DisplayName
		}
		bannerMsg := fmt.Sprintf("🥚 神秘蛋温育中 / Incubating %s  ·  时长 %.0f/%d min (%d%%)  ·  热量 %d/%d (%d%%)",
			eggName, elapsedMin, egg.RequiredMinutes, tPct, egg.CurrentHeat, egg.RequiredHeat, hPct)
		if egg.ReadyToHatch {
			bannerMsg = fmt.Sprintf("✨ %s 已就绪！运行 `hexmoss hatch` 立即破壳诞生！", eggName)
		}
		fmt.Fprintln(stdout)
		fmt.Fprintln(stdout, r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#FFD166")).
			Foreground(lipgloss.Color("#FFE89E")).
			Bold(true).
			Padding(0, 2).
			Render(bannerMsg))
	}

	// 5-Dimensional AI Feeding Nutrients Card
	fmt.Fprintln(stdout)
	domKey, domVal := prof.Nutrients.Dominant()
	maxVal := domVal
	if maxVal < 20 {
		maxVal = 20
	}
	nutColors := map[string]lipgloss.Color{
		"compute": "#64D2FF",
		"craft":   "#FFAB5E",
		"swarm":   "#7BF7DE",
		"grit":    "#FFD166",
		"night":   "#C29BFF",
	}
	var nutRows []string
	nutHeader := r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true).Render("⚡ 5 维 AI 养分 / AI Feeding Nutrients")
	if progTheme != nil && strings.TrimSpace(progTheme.DisplayName) != "" {
		nutHeader += "  " + r.NewStyle().Foreground(lipgloss.Color("#C29BFF")).Background(lipgloss.Color("#231938")).Padding(0, 1).
			Render("✦ "+progTheme.DisplayName)
	}
	if domVal > 0 {
		domLabel := progTheme.NutrientLabel(domKey, growth.NutrientLabel(domKey))
		nutHeader += "   " + r.NewStyle().Foreground(lipgloss.Color("#0B101A")).Background(nutColors[domKey]).Bold(true).Padding(0, 1).
			Render("主导: "+domLabel)
	}
	nutRows = append(nutRows, nutHeader, "")
	nutSpecs := growth.AllNutrientSpecs()
	lblWidth := 16
	resolvedNutLabels := make([]string, len(nutSpecs))
	for i, spec := range nutSpecs {
		lbl := progTheme.NutrientLabel(spec.Key, spec.Label)
		resolvedNutLabels[i] = lbl
		if w := lipgloss.Width(lbl); w > lblWidth {
			lblWidth = w
		}
	}
	for i, spec := range nutSpecs {
		v := prof.Nutrients.Get(spec.Key)
		barPct := (v * 100) / maxVal
		if barPct > 100 {
			barPct = 100
		}
		accent := nutColors[spec.Key]
		lbl := resolvedNutLabels[i]
		row := fmt.Sprintf("  %s  %s  %s  %s",
			r.NewStyle().Foreground(accent).Bold(true).Render(padRightDisplay(lbl, lblWidth)),
			renderColoredProgressBar(r, barPct, 18, accent),
			r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true).Render(padRightDisplay(fmt.Sprintf("%4d", v), 5)),
			r.NewStyle().Foreground(lipgloss.Color("#637491")).Render(spec.Hint),
		)
		nutRows = append(nutRows, row)
	}
	nutCard := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2E4466")).
		Padding(0, 2).
		Render(strings.Join(nutRows, "\n"))
	fmt.Fprintln(stdout, nutCard)

	// Achievements card
	if len(prof.Achievements) > 0 {
		fmt.Fprintln(stdout)
		star := r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).Render("★")
		titleS := r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true)
		enS := r.NewStyle().Foreground(lipgloss.Color("#8FA6CC"))
		xpS := r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true)
		dateS := r.NewStyle().Foreground(lipgloss.Color("#637491"))

		var achRows []string
		achRows = append(achRows, r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).
			Render(fmt.Sprintf("🏆 已解锁成就 / Unlocked Achievements (%d / %d)", len(prof.Achievements), len(allAch))))
		achRows = append(achRows, "")
		for _, a := range allAch {
			if ts, ok := prof.Achievements[a.ID]; ok {
				row := fmt.Sprintf("  %s %s  %s  %s  %s",
					star,
					titleS.Render(padRightDisplay(a.Title, 14)),
					enS.Render(padRightDisplay(a.Name, 18)),
					xpS.Render(padRightDisplay(fmt.Sprintf("+%d XP", a.RewardXP), 8)),
					dateS.Render(ts.Local().Format("2006-01-02")),
				)
				achRows = append(achRows, row)
			}
		}
		achCard := r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#3D3722")).
			Padding(0, 2).
			Render(strings.Join(achRows, "\n"))
		fmt.Fprintln(stdout, achCard)
	}
	return 0
}

func runAtlasCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("atlas", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		configFile  string
		customDir   string
		schemeFlag  string
		dlcFilter   string
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom JSON species packs")
	fs.StringVar(&schemeFlag, "color-scheme", "dark", "Color scheme for sprites: auto, dark, or light")
	fs.StringVar(&dlcFilter, "dlc", "all", "Filter atlas by pack source: all, core, forged, or <dlc-id>")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if profileFile == growth.DefaultProfilePath() {
		_, _ = growth.MigrateLegacyProfileIfNeeded(profileFile)
	}
	prof, _ := growth.LoadProfile(profileFile)
	appCfg, _ := config.Load(configFile)
	reg, _ := loadRegistry(customDir)
	unlockedAtlas, totalAtlas := countAtlasProgress(reg, prof)

	filterKey := strings.ToLower(strings.TrimSpace(dlcFilter))
	if filterKey == "" {
		filterKey = "all"
	}
	var speciesList []*sprite.Theme
	for _, th := range reg.ListSpecies() {
		switch filterKey {
		case "all":
			speciesList = append(speciesList, th)
		case "core", "builtin":
			if th.Source == sprite.SourceBuiltin && th.DLCPack == "" {
				speciesList = append(speciesList, th)
			}
		case "forged", "custom":
			if th.Source == sprite.SourceCustom && th.DLCPack == "" {
				speciesList = append(speciesList, th)
			}
		default:
			if strings.EqualFold(th.DLCPack, filterKey) {
				speciesList = append(speciesList, th)
			}
		}
	}

	scheme, err := resolveColorSchemeFlag(schemeFlag)
	if err != nil {
		scheme = sprite.ColorSchemeDark
	}
	useColor := os.Getenv("NO_COLOR") == ""
	r := newUIRenderer(stdout)

	pct := 0
	if totalAtlas > 0 {
		pct = (unlockedAtlas * 100) / totalAtlas
	}
	headerBar := renderColoredProgressBar(r, pct, 18, "#4CE0C5")
	atlasTitle := "图鉴名录 / Atlas"
	if filterKey != "all" {
		if m, ok := reg.DLC(filterKey); ok && m != nil {
			atlasTitle = fmt.Sprintf("图鉴名录 / Atlas · 📦 %s", m.EffectiveTitle())
		} else {
			atlasTitle = fmt.Sprintf("图鉴名录 / Atlas · [%s]", filterKey)
		}
	}
	fmt.Fprintln(stdout, renderBrandHeader(r, atlasTitle))
	fmt.Fprintf(stdout, "  %s  %s  %s\n\n",
		r.NewStyle().Foreground(lipgloss.Color("#9FB4D6")).Render("收集进度 / Progress"),
		headerBar,
		r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true).Render(fmt.Sprintf("%d / %d (%d%%)", unlockedAtlas, totalAtlas, pct)),
	)

	if len(speciesList) == 0 {
		fmt.Fprintf(stdout, "  未找到匹配 --dlc %q 的物种。运行 `hexmoss dlc list` 查看已安装的资料片。\n\n", filterKey)
	}

	for _, th := range speciesList {
		sp := prof.EnsureSpecies(th.Name)
		ev := visualForElement(th.Element)
		isActive := strings.EqualFold(prof.ActiveSpecies, th.Name)
		cardPT := reg.ResolveProgressionTheme(appCfg.ProgressionTheme, th)

		// Sprite preview of current unlocked stage
		spriteStage := sp.EffectiveDisplayStage()
		spHue := 0
		if sp.Chroma {
			spHue = sp.ChromaHueShift
		}
		sprLines := renderSpriteLinesChroma(th, spriteStage, sprite.StateIdle, scheme, useColor, spHue)
		leftSprite := r.NewStyle().Padding(0, 1).Render(strings.Join(sprLines, "\n"))

		// Header row inside species card
		cardTitle := r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true).Render(th.DisplayName) +
			"  " + renderElementBadge(r, th.Element) +
			"  " + r.NewStyle().Foreground(lipgloss.Color("#FFD599")).Background(lipgloss.Color("#2C2115")).Padding(0, 1).
			Render(growth.PersonalityLabel(string(sp.EffectivePersonality()))) +
			"  " + r.NewStyle().Foreground(ev.FG).Bold(true).Render(cardPT.FormatLevelBadge(sp.Level, appCfg.Locale))
		if th.DLCPack != "" {
			dlcLabel := th.DLCPack
			if m, ok := reg.DLC(th.DLCPack); ok && m != nil {
				dlcLabel = m.EffectiveTitle()
			}
			cardTitle += "  " + r.NewStyle().Foreground(lipgloss.Color("#C29BFF")).Background(lipgloss.Color("#231938")).Padding(0, 1).
				Render("📦 "+dlcLabel)
		}
		if isActive {
			cardTitle += "  " + r.NewStyle().Foreground(lipgloss.Color("#0B101A")).Background(ev.FG).Bold(true).Padding(0, 1).
				Render("● 当前伴侣")
		}
		if sp.Chroma {
			cardTitle += "  " + r.NewStyle().Foreground(lipgloss.Color("#0B101A")).Background(lipgloss.Color("#E879F9")).Bold(true).Padding(0, 1).
				Render("✦ 棱彩")
		}
		if sp.OriginalTrainer != "" {
			cardTitle += "  " + r.NewStyle().Foreground(lipgloss.Color("#7BF7DE")).Background(lipgloss.Color("#162A35")).Padding(0, 1).
				Render("⇄ OT: "+sp.OriginalTrainer)
		}
		if sp.HatchedFrom != "" {
			cardTitle += "  " + r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Background(lipgloss.Color("#2E2710")).Padding(0, 1).
				Render("🥚 孵化诞生")
		}

		// Evolution stages table
		entries := th.AtlasEntries()
		var stageRows []string
		stageRows = append(stageRows, cardTitle)
		stageRows = append(stageRows, r.NewStyle().Foreground(lipgloss.Color("#637491")).Render(th.Description))
		stageRows = append(stageRows, "")

		for idx, entry := range entries {
			unlocked := sp.HasUnlockedStage(entry.Stage)
			var icon, statusBadge string
			var nameStyle lipgloss.Style
			if unlocked {
				icon = r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true).Render("★")
				nameStyle = r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true)
				statusBadge = r.NewStyle().Foreground(lipgloss.Color("#0B1410")).Background(lipgloss.Color("#4CE0C5")).Bold(true).Padding(0, 1).Render("已解锁")
			} else {
				icon = r.NewStyle().Foreground(lipgloss.Color("#5E6F8C")).Render("🔒")
				nameStyle = r.NewStyle().Foreground(lipgloss.Color("#7A8BA8"))
				statusBadge = r.NewStyle().Foreground(lipgloss.Color("#8B9BB5")).Background(lipgloss.Color("#1E2636")).Padding(0, 1).Render(fmt.Sprintf("Lv.%d 解锁", entry.MinLevel))
			}

			label := entry.Name
			if entry.Title != "" {
				label = fmt.Sprintf("%s (%s)", entry.Title, entry.Name)
			}
			dexTag := r.NewStyle().Foreground(ev.FG).Bold(true).Render(padRightDisplay(formatDexNum(entry.DexNumber), 5))
			stageTag := r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).Render(fmt.Sprintf("Stage %d", entry.Stage))
			row := fmt.Sprintf("%s %s %s  %s  %s",
				padRightDisplay(icon, 2),
				dexTag,
				nameStyle.Render(padRightDisplay(label, 18)),
				stageTag,
				statusBadge,
			)
			stageRows = append(stageRows, row)
			if idx < len(entries)-1 {
				stageRows = append(stageRows, r.NewStyle().Foreground(lipgloss.Color("#3B4A63")).Render("  │"))
			}
		}

		rightInfo := r.NewStyle().Padding(0, 1).Render(strings.Join(stageRows, "\n"))
		card := r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ev.Border).
			Padding(1, 1).
			Render(lipgloss.JoinHorizontal(lipgloss.Center, leftSprite, " ", rightInfo))
		fmt.Fprintln(stdout, card)
	}

	fmt.Fprintln(stdout, r.NewStyle().Foreground(lipgloss.Color("#637491")).
		Render("  Tip: `hexmoss preview <species> --stage 1|2|3` 预览任意进化阶段 · `hexmoss config` 交互式切换伙伴与开关"))
	return 0
}

func runLockCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("lock", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		configFile  string
		customDir   string
		speciesFlag string
		lockFlag    string
		stageFlag   string
		selectFlag  bool
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&configFile, "config-file", config.DefaultConfigPath(), "Config JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom JSON species packs")
	fs.StringVar(&speciesFlag, "species", "", "Species slug to configure (defaults to active partner)")
	fs.StringVar(&lockFlag, "lock", "", "Toggle form lock (定形锁, prevent evolution): on or off")
	fs.StringVar(&stageFlag, "stage", "", "Override displayed evolution form: 1, 2, 3, or auto")
	fs.BoolVar(&selectFlag, "select", false, "Set --species as your active partner")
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
	var (
		updatedSP *growth.SpeciesProgress
		isActive  bool
		selected  string
		exitCode  int
	)
	_, err := growth.UpdateProfileAtomic(profileFile, func(prof *growth.Profile) (bool, error) {
		target := strings.ToLower(strings.TrimSpace(speciesFlag))
		if target == "" {
			target = prof.ActiveSpecies
		}
		th, ok := reg.Get(target)
		if !ok {
			fmt.Fprintf(stderr, "error: %s\n", sprite.FormatUnknownThemeMessage(target, reg.Suggest(target, 3)))
			exitCode = 1
			return false, nil
		}

		if selectFlag {
			prof.ActiveSpecies = th.Name
			selected = th.Name
		}
		sp := prof.EnsureSpecies(th.Name)

		if strings.TrimSpace(lockFlag) != "" {
			switch strings.ToLower(strings.TrimSpace(lockFlag)) {
			case "on", "true", "1", "yes":
				sp.Locked = true
			case "off", "false", "0", "no":
				sp.Locked = false
			default:
				fmt.Fprintf(stderr, "error: invalid --lock %q (expected on or off)\n", lockFlag)
				exitCode = 2
				return false, nil
			}
		}

		if strings.TrimSpace(stageFlag) != "" {
			sf := strings.ToLower(strings.TrimSpace(stageFlag))
			if sf == "auto" || sf == "0" {
				sp.DisplayStageOverride = 0
			} else {
				n, err := strconv.Atoi(sf)
				if err != nil || n < 1 || n > th.StageCount() {
					fmt.Fprintf(stderr, "error: invalid --stage %q (expected 1..%d or auto)\n", stageFlag, th.StageCount())
					exitCode = 2
					return false, nil
				}
				if !sp.HasUnlockedStage(n) {
					minLv := 1
					if st := th.StageFor(n); st != nil {
						minLv = st.MinLevel
					}
					fmt.Fprintf(stderr, "error: stage %d for %q is locked (requires Lv.%d; current Lv.%d)\n", n, th.Name, minLv, sp.Level)
					exitCode = 1
					return false, nil
				}
				sp.DisplayStageOverride = n
			}
		}

		cp := *sp
		updatedSP = &cp
		isActive = prof.ActiveSpecies == sp.Species
		return true, nil
	})
	if err != nil {
		fmt.Fprintf(stderr, "error saving profile: %v\n", err)
		return 1
	}
	if exitCode != 0 {
		return exitCode
	}
	if selected != "" {
		if cfg, cerr := config.Load(configFile); cerr == nil {
			cfg.ActiveSpecies = selected
			_ = config.SaveAtomic(configFile, cfg)
		}
	}

	fmt.Fprintf(stdout, "Updated %s: Lv.%d, Stage %d (display=%d, lock=%v, active=%v)\n",
		updatedSP.Species, updatedSP.Level, updatedSP.Stage, updatedSP.EffectiveDisplayStage(), updatedSP.Locked, isActive)
	return 0
}

func runEvolveCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("evolve", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		customDir   string
		speciesFlag string
	)
	fs.StringVar(&profileFile, "profile", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom *.json species packs")
	fs.StringVar(&speciesFlag, "species", "", "Target species slug (defaults to active partner)")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	_, _ = growth.MigrateLegacyProfileIfNeeded(profileFile)
	reg, _ := loadRegistry(customDir)
	var (
		fromStage int
		toStage   int
		stageName string
		evolvedTh *sprite.Theme
		exitCode  int
	)
	_, err := growth.UpdateProfileAtomic(profileFile, func(prof *growth.Profile) (bool, error) {
		target := strings.TrimSpace(speciesFlag)
		if target == "" {
			target = prof.ActiveSpecies
		}
		th, ok := reg.Get(target)
		if !ok {
			fmt.Fprintf(stderr, "error: unknown species %q\n", target)
			exitCode = 2
			return false, nil
		}
		fsStage, tsStage, sName, cerr := growth.ConfirmEvolution(prof, th.Name, th, time.Now())
		if cerr != nil {
			fmt.Fprintf(stderr, "提示：%v\n", cerr)
			exitCode = 1
			return false, nil
		}
		fromStage, toStage, stageName, evolvedTh = fsStage, tsStage, sName, th
		return true, nil
	})
	if err != nil {
		fmt.Fprintf(stderr, "error loading/saving profile: %v\n", err)
		return 1
	}
	if exitCode != 0 {
		return exitCode
	}

	fromName := fmt.Sprintf("Stage %d", fromStage)
	if st := evolvedTh.StageFor(fromStage); st != nil && st.Title != "" {
		fromName = st.Title
	}
	fmt.Fprintf(stdout, "✨ 进化仪式完成！%s (Stage %d) ──▶ %s (Stage %d)\n", fromName, fromStage, stageName, toStage)
	return 0
}

func runNicknameCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("nickname", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		customDir   string
		speciesFlag string
		clearFlag   bool
	)
	fs.StringVar(&profileFile, "profile", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom *.json species packs")
	fs.StringVar(&speciesFlag, "species", "", "Target species slug (defaults to active partner)")
	fs.BoolVar(&clearFlag, "clear", false, "Clear custom nickname and restore default species name")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	_, _ = growth.MigrateLegacyProfileIfNeeded(profileFile)
	reg, _ := loadRegistry(customDir)
	rest := fs.Args()

	var (
		dexTag      string
		defaultName string
		currentNick string
		cleanNick   string
		exitCode    int
	)
	_, err := growth.UpdateProfileAtomic(profileFile, func(prof *growth.Profile) (bool, error) {
		target := strings.TrimSpace(speciesFlag)
		if target == "" {
			target = prof.ActiveSpecies
		}
		th, ok := reg.Get(target)
		if !ok {
			fmt.Fprintf(stderr, "error: unknown species %q\n", target)
			exitCode = 2
			return false, nil
		}
		sp := prof.EnsureSpecies(th.Name)
		st := th.StageFor(sp.EffectiveDisplayStage())
		defaultName = th.DisplayName
		if st != nil {
			dexTag = formatDexNum(st.DexNumber)
			if st.Title != "" {
				defaultName = st.Title
			} else if st.Name != "" {
				defaultName = st.Name
			}
		}
		if clearFlag {
			sp.Nickname = ""
			return true, nil
		}
		if len(rest) == 0 {
			currentNick = sp.Nickname
			return false, nil
		}
		rawNick := strings.Join(rest, " ")
		clean, serr := prof.SetNickname(th.Name, rawNick)
		if serr != nil {
			fmt.Fprintf(stderr, "error: %v\n", serr)
			exitCode = 2
			return false, nil
		}
		cleanNick = clean
		return true, nil
	})
	if err != nil {
		fmt.Fprintf(stderr, "error loading/saving profile: %v\n", err)
		return 1
	}
	if exitCode != 0 {
		return exitCode
	}
	if clearFlag {
		fmt.Fprintf(stdout, "✓ 已恢复默认名称：%s %s\n", dexTag, defaultName)
		return 0
	}
	if len(rest) == 0 {
		current := defaultName + " (默认)"
		if currentNick != "" {
			current = currentNick + " (自定义昵称，默认：" + defaultName + ")"
		}
		fmt.Fprintf(stdout, "当前伙伴：%s %s\n", dexTag, current)
		fmt.Fprintf(stdout, "规则：最多 6 个汉字或 12 个英文/数字（视觉宽度 ≤ %d），仅支持常用汉字、A-Z、0-9 及 - _ · 空格。\n", growth.MaxNicknameDisplayWidth)
		fmt.Fprintf(stdout, "用法：hexmoss nickname <新昵称>  |  hexmoss nickname --clear\n")
		return 0
	}
	if cleanNick == "" {
		fmt.Fprintf(stdout, "✓ 已恢复默认名称：%s %s\n", dexTag, defaultName)
	} else {
		fmt.Fprintf(stdout, "✓ 昵称已更新：%s %s  (已实时同步至 Hexmoss.app)\n", dexTag, cleanNick)
	}
	return 0
}

func runPersonalityCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("personality", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		profileFile string
		customDir   string
		speciesFlag string
	)
	fs.StringVar(&profileFile, "profile-file", growth.DefaultProfilePath(), "Growth profile JSON path")
	fs.StringVar(&profileFile, "profile", growth.DefaultProfilePath(), "Growth profile JSON path (alias)")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom *.json species packs")
	fs.StringVar(&speciesFlag, "species", "", "Target species slug (defaults to active partner)")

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
	rest := fs.Args()
	if len(rest) > 0 && strings.EqualFold(rest[0], "set") {
		rest = rest[1:]
	}

	var (
		targetTh *sprite.Theme
		curPers  growth.Personality
		newPers  growth.Personality
		exitCode int
	)
	_, err := growth.UpdateProfileAtomic(profileFile, func(prof *growth.Profile) (bool, error) {
		target := strings.TrimSpace(speciesFlag)
		if target == "" {
			target = prof.ActiveSpecies
		}
		th, ok := reg.Get(target)
		if !ok {
			fmt.Fprintf(stderr, "error: unknown species %q\n", target)
			exitCode = 2
			return false, nil
		}
		targetTh = th
		sp := prof.EnsureSpecies(th.Name)
		if len(rest) == 0 {
			curPers = sp.EffectivePersonality()
			return false, nil
		}
		_, pers, serr := growth.SetSpeciesPersonality(prof, th.Name, rest[0], time.Now())
		if serr != nil {
			fmt.Fprintf(stderr, "error: %v\n", serr)
			exitCode = 2
			return false, nil
		}
		newPers = pers
		return true, nil
	})
	if err != nil {
		fmt.Fprintf(stderr, "error loading/saving profile: %v\n", err)
		return 1
	}
	if exitCode != 0 {
		return exitCode
	}
	if len(rest) == 0 {
		info := growth.PersonalityMetadata(string(curPers))
		fmt.Fprintf(stdout, "当前伙伴：%s (%s)\n", targetTh.DisplayName, targetTh.Name)
		fmt.Fprintf(stdout, "当前性格：%s %s / %s — %s\n\n", info.Icon, info.TitleZh, info.TitleEn, info.DescZh)
		fmt.Fprintf(stdout, "全部性格一览：\n")
		for _, p := range growth.AllPersonalities() {
			mark := " "
			if p.ID == curPers {
				mark = "●"
			}
			fmt.Fprintf(stdout, "  %s %-8s %s %s / %-7s  %s\n", mark, p.ID, p.Icon, p.TitleZh, p.TitleEn, p.DescZh)
		}
		fmt.Fprintf(stdout, "\n用法：hexmoss personality <calm|driven|playful|feisty> [--species <slug>]\n")
		return 0
	}
	info := growth.PersonalityMetadata(string(newPers))
	fmt.Fprintf(stdout, "✓ 性格已切换：%s → %s %s / %s  (已实时同步至 Hexmoss.app)\n", targetTh.DisplayName, info.Icon, info.TitleZh, info.TitleEn)
	return 0
}

func countAtlasProgress(reg *sprite.Registry, prof *growth.Profile) (unlocked int, total int) {
	if reg == nil {
		return 0, 0
	}
	for _, th := range reg.ListSpecies() {
		sp := prof.EnsureSpecies(th.Name)
		for _, entry := range th.AtlasEntries() {
			total++
			if sp.HasUnlockedStage(entry.Stage) {
				unlocked++
			}
		}
	}
	return unlocked, total
}
