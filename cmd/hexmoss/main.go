package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/1vk3y/hexmoss/pkg/adapter"
	"github.com/1vk3y/hexmoss/pkg/config"
	"github.com/1vk3y/hexmoss/pkg/growth"
	"github.com/1vk3y/hexmoss/pkg/sprite"
)

// Version is overridden at build time via -ldflags "-X main.Version=v0.8.2".
var Version = "v0.8.2"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stdout)
		return 0
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]

	switch sub {
	case "start", "adopt":
		return runStartCmd(rest, stdout, stderr)
	case "hatch", "egg":
		return runHatchCmd(rest, stdout, stderr)
	case "config", "cfg":
		return runConfigCmd(rest, stdout, stderr)
	case "stats":
		return runStatsCmd(rest, stdout, stderr)
	case "atlas", "dex":
		return runAtlasCmd(rest, stdout, stderr)
	case "lock":
		return runLockCmd(rest, stdout, stderr)
	case "evolve":
		return runEvolveCmd(rest, stdout, stderr)
	case "forge", "workshop":
		return runForgeCmd(rest, stdout, stderr)
	case "dlc", "expansion":
		return runDLCCmd(rest, stdout, stderr)
	case "trade", "exchange":
		return runTradeCmd(rest, stdout, stderr)
	case "nickname", "rename", "nick":
		return runNicknameCmd(rest, stdout, stderr)
	case "personality", "temperament", "mood":
		return runPersonalityCmd(rest, stdout, stderr)
	case "watch":
		return runWatchCmd(rest, stdout, stderr)
	case "emit":
		return runEmitCmd(rest, stdin, stdout, stderr)
	case "init":
		return runInitCmd(rest, stdout, stderr)
	case "tmux":
		return runTmuxCmd(rest, stdout, stderr)
	case "preview":
		return runPreviewCmd(rest, stdout, stderr)
	case "list", "ls":
		return runListCmd(rest, stdout, stderr)
	case "migrate-legacy":
		return runMigrateLegacyCmd(rest, stdout, stderr)
	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "hexmoss %s\n", Version)
		return 0
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "error: unknown subcommand %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `hexmoss %s (/ˈhɛks.mɔs/) — AI 终端数字共生图鉴与免分屏伴侣

Usage:
  hexmoss <command> [flags]

Commands:
  start     交互式开局向导：挑选御三家或 3 枚候选神秘蛋（支持 --pick / --fast）
  hatch     查看神秘蛋双因子孵化进度（真实时长 + AI 热量）并触发破壳诞生
  config    交互式配置开关面板 (TTY) 或 list/get/set/reset，与 Hexmoss.app 双向实时同步
  stats     查看成长档案、5 维 AI 养分、等级 XP 进度条、成就与多 CLI 统计
  atlas     查看图鉴名录、属性对照与各阶段解锁状态
  evolve    手动确认并触发达到门槛的小怪兽进化仪式
  lock      管理定形锁 (Lock)、切换已解锁形态或切换活跃伙伴物种
  forge     创意工坊：PNG 图像转像素包、BYOK AI 造兽 Harness、沙箱校验与蛋池管理
  dlc       资料片扩展：安装/启停/卸载/打包 .hexmossdlc.zip 主题扩展包与成长换肤
  trade     端到端签名交换：离线三步码 (HMO1/HMA1/HMF1)、局域网直连房间与棱彩 (Chroma) 异变
  nickname     查看或修改小怪兽昵称（支持 --clear 恢复默认名称，限制宽度与安全字符）
  personality  查看或切换小怪兽性格（安静 calm / 进取 driven / 调皮 playful / 暴躁 feisty）
  emit      接收并归一化 agy / Claude / Gemini / Codex / OpenCode 事件
  init      输出各 AI CLI 一键接入配置模板
  watch     在终端分屏运行无边框像素伴侣
  tmux      在 tmux 右侧开启 28 列无焦点伴侣分屏
  preview   非交互式预览 TrueColor 像素物种与进化阶段 (--stage 1|2|3)
  list      列出内置与本地发现的 JSON 物种包与神秘蛋 (支持 --json 导出)
  migrate-legacy  无损复制旧版 ~/.cache/nyxo 与 ~/.config/nyxo 存档至 Hexmoss（不覆盖现有文件）
  version   显示版本信息

Examples:
  hexmoss start
  hexmoss hatch
  hexmoss config
  hexmoss stats
  hexmoss atlas
  hexmoss preview sylva --stage 2
  hexmoss init claude

Run "hexmoss <command> --help" for command-specific flags.
`, Version)
}

func loadRegistry(customDir string) (*sprite.Registry, sprite.LoadResult) {
	reg := sprite.NewRegistry()
	dirs := append(sprite.DefaultPackDirs(), sprite.DefaultCustomDirs()...)
	if strings.TrimSpace(customDir) != "" {
		dirs = append([]string{strings.TrimSpace(customDir)}, dirs...)
	}
	res := sprite.LoadCustomThemesIntoRegistry(reg, dirs)
	cfg, _ := config.Load(config.DefaultConfigPath())
	_, dlcWarns := sprite.LoadDLCsIntoRegistry(reg, sprite.DefaultDLCDir(), cfg.DisabledDLCs)
	res.Warnings = append(res.Warnings, dlcWarns...)
	return reg, res
}

func resolveColorSchemeFlag(raw string) (sprite.ColorScheme, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == "auto" {
		if lipgloss.HasDarkBackground() {
			return sprite.ColorSchemeDark, nil
		}
		return sprite.ColorSchemeLight, nil
	}
	return sprite.ParseColorScheme(trimmed)
}

func runWatchCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	fs.SetOutput(stderr)

	cfg, _ := config.Load(config.DefaultConfigPath())
	var (
		speciesName string
		schemeFlag  string
		speedFlag   string
		stateFile   string
		customDir   string
		idleAfter   time.Duration
		demoMode    bool
		minimalMode bool
	)
	fs.StringVar(&speciesName, "species", cfg.ActiveSpecies, "Species slug (astra, pyro, or local JSON pack)")
	fs.StringVar(&schemeFlag, "color-scheme", "auto", "Terminal background adaptation: auto, dark, or light")
	fs.StringVar(&speedFlag, "speed", cfg.Speed, "Animation speed: fast, medium, slow, or off")
	fs.StringVar(&stateFile, "state-file", adapter.DefaultStatePath(), "Shared state JSON path populated by `hexmoss emit`")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom *.json species packs")
	fs.DurationVar(&idleAfter, "idle-after", adapter.DefaultIdleAfter, "Decay stale active states back to idle after duration (0 disables)")
	fs.BoolVar(&demoMode, "demo", false, "Start in auto-cycling demo carousel mode")
	fs.BoolVar(&minimalMode, "minimal", false, "Hide dim source/activity sub-label")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	speed, err := sprite.ParseSpeedMode(speedFlag)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	scheme, err := resolveColorSchemeFlag(schemeFlag)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}

	reg, _ := loadRegistry(customDir)
	eng := sprite.NewEngine(reg)
	_ = eng.SetSpeed(speed)
	_ = eng.SetColorScheme(scheme)
	eng.SetEnabled(true)

	if _, err := eng.SelectTheme(speciesName); err != nil {
		suggestions := reg.Suggest(speciesName, 3)
		fmt.Fprintf(stderr, "error: %s\n", sprite.FormatUnknownThemeMessage(speciesName, suggestions))
		return 1
	}
	if demoMode {
		eng.SetDemoMode(true)
	}

	m := newWatchModel(eng, stateFile, idleAfter, minimalMode)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithOutput(stdout))
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(stderr, "tui error: %v\n", err)
		return 1
	}
	return 0
}

func runEmitCmd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("emit", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		fromFlag         string
		stateFlag        string
		labelFlag        string
		subagentsFlag    int
		stateFile        string
		passthroughTitle bool
		jsonOK           bool
		quiet            bool
	)
	fs.StringVar(&fromFlag, "from", string(adapter.SourceAuto), "Source CLI schema: auto, agy, claude, gemini, codex, opencode, or generic")
	fs.StringVar(&stateFlag, "state", "", "Explicit state override: idle, working, subagents, approval, or error")
	fs.StringVar(&labelFlag, "label", "", "Optional short activity label (sanitized)")
	fs.IntVar(&subagentsFlag, "subagents", -1, "Optional running subagent count override")
	fs.StringVar(&stateFile, "state-file", adapter.DefaultStatePath(), "Shared state JSON path read by `hexmoss watch` / Hexmoss.app")
	fs.BoolVar(&passthroughTitle, "passthrough-title", false, "Print a clean single-line window title to stdout (for agy `title` integration)")
	fs.BoolVar(&jsonOK, "json-ok", false, "Print \"{}\" to stdout on exit 0 (for strict JSON hook hosts such as Gemini CLI)")
	fs.BoolVar(&quiet, "quiet", false, "Suppress non-fatal parse errors and exit 0 so upstream CLI hooks never fail")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	fail := func(err error) int {
		if passthroughTitle {
			fmt.Fprintln(stdout, "agy")
		} else if jsonOK && quiet {
			fmt.Fprintln(stdout, "{}")
		}
		if quiet {
			return 0
		}
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	src, err := adapter.ParseSource(fromFlag)
	if err != nil {
		return fail(err)
	}

	now := time.Now().UTC()
	var (
		raw []byte
		ev  adapter.Event
	)

	if fs.NArg() > 0 {
		joined := strings.Join(fs.Args(), " ")
		if int64(len(joined)) > adapter.MaxStateFileBytes {
			return fail(fmt.Errorf("argument payload exceeds %d bytes", adapter.MaxStateFileBytes))
		}
		raw = []byte(joined)
	} else if strings.TrimSpace(stateFlag) == "" {
		raw, err = readBoundedStdin(stdin, adapter.MaxStateFileBytes)
		if err != nil {
			return fail(err)
		}
	}

	if len(bytes.TrimSpace(raw)) > 0 {
		ev, err = adapter.Normalize(src, raw, now)
		if err != nil {
			if strings.TrimSpace(stateFlag) == "" {
				return fail(err)
			}
			ev = adapter.Event{Version: adapter.SchemaVersion, Source: src, UpdatedAt: now}
		}
	} else if strings.TrimSpace(stateFlag) != "" {
		if src == adapter.SourceAuto {
			src = adapter.SourceGeneric
		}
		ev = adapter.Event{
			Version:   adapter.SchemaVersion,
			Source:    src,
			UpdatedAt: now,
		}
	} else {
		return fail(fmt.Errorf("provide a JSON payload on stdin/argument or specify --state"))
	}

	if strings.TrimSpace(stateFlag) != "" {
		st, err := sprite.ParseBuddyState(stateFlag)
		if err != nil {
			return fail(err)
		}
		ev.State = st
	}
	if strings.TrimSpace(labelFlag) != "" {
		ev.Label = labelFlag
	}
	if subagentsFlag >= 0 {
		ev.SubagentCount = subagentsFlag
		if subagentsFlag > 0 && ev.State == sprite.StateWorking {
			ev.State = sprite.StateSubagentsRunning
		}
	}
	termCtx := adapter.DetectTerminalContext()
	if ev.TerminalProgram == "" {
		ev.TerminalProgram = termCtx.Program
	}
	if ev.TerminalSessionID == "" {
		ev.TerminalSessionID = termCtx.SessionID
	}
	if ev.TerminalTTY == "" {
		ev.TerminalTTY = termCtx.TTY
	}
	if ev.HostPID == 0 {
		ev.HostPID = termCtx.HostPID
	}
	if ev.Workspace == "" {
		if wd, werr := os.Getwd(); werr == nil {
			ev.Workspace = adapter.WorkspaceBaseName(wd)
		}
	}
	ev.Sanitize()

	if err := adapter.WriteEventAtomic(stateFile, ev); err != nil {
		return fail(err)
	}

	// Best-effort serialized growth XP & achievement settlement (never fails upstream CLI hooks).
	profilePath := growth.ProfilePathForState(stateFile)
	if profilePath == growth.DefaultProfilePath() {
		_, _ = growth.MigrateLegacyProfileIfNeeded(profilePath)
	}
	reg, _ := loadRegistry("")
	_, _ = growth.UpdateProfileAtomic(profilePath, func(prof *growth.Profile) (bool, error) {
		activeTheme, _ := reg.Get(prof.ActiveSpecies)
		outcome := growth.RecordEvent(prof, ev, activeTheme, now)
		return outcome.ProfileChanged, nil
	})

	if passthroughTitle {
		fmt.Fprintln(stdout, adapter.FormatAgyTitle(raw))
	} else if jsonOK {
		fmt.Fprintln(stdout, "{}")
	}
	return 0
}

func readBoundedStdin(r io.Reader, limit int64) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	if f, ok := r.(*os.File); ok {
		if info, err := f.Stat(); err == nil && (info.Mode()&os.ModeCharDevice) != 0 {
			return nil, nil
		}
	}
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read stdin: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("stdin payload exceeds %d bytes", limit)
	}
	return data, nil
}

func runInitCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var stateFile string
	fs.StringVar(&stateFile, "state-file", adapter.DefaultStatePath(), "Shared state JSON path to reference in instructions")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	target := "all"
	if fs.NArg() > 0 {
		target = strings.ToLower(strings.TrimSpace(fs.Arg(0)))
	}

	if target == "all" {
		for i, src := range adapter.AllSources() {
			if i > 0 {
				fmt.Fprintln(stdout, strings.Repeat("─", 72))
			}
			snip, _ := adapter.InitSnippet(src, stateFile)
			fmt.Fprint(stdout, snip)
		}
		return 0
	}

	src, err := adapter.ParseSource(target)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	snip, err := adapter.InitSnippet(src, stateFile)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	fmt.Fprint(stdout, snip)
	return 0
}

func buildTmuxSplitArgs(binPath string, width int, speciesName, scheme, speed, stateFile, customDir string, demo, minimal bool) []string {
	if width < 24 {
		width = 24
	}
	watchArgs := []string{
		binPath,
		"watch",
		"--species", speciesName,
		"--color-scheme", scheme,
		"--speed", speed,
		"--state-file", stateFile,
	}
	if strings.TrimSpace(customDir) != "" {
		watchArgs = append(watchArgs, "--custom-dir", strings.TrimSpace(customDir))
	}
	if demo {
		watchArgs = append(watchArgs, "--demo")
	}
	if minimal {
		watchArgs = append(watchArgs, "--minimal")
	}
	args := []string{
		"split-window",
		"-h",
		"-d",
		"-l", strconv.Itoa(width),
	}
	args = append(args, watchArgs...)
	return args
}

func runTmuxCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("tmux", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		speciesName string
		schemeFlag  string
		speedFlag   string
		stateFile   string
		customDir   string
		width       int
		demoMode    bool
		minimal     bool
		dryRun      bool
	)
	fs.StringVar(&speciesName, "species", sprite.DefaultThemeName, "Species slug (astra, pyro, or local JSON pack)")
	fs.StringVar(&schemeFlag, "color-scheme", "auto", "Terminal background adaptation: auto, dark, or light")
	fs.StringVar(&speedFlag, "speed", string(sprite.SpeedMedium), "Animation speed: fast, medium, slow, or off")
	fs.StringVar(&stateFile, "state-file", adapter.DefaultStatePath(), "Shared state JSON path")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom *.json packs")
	fs.IntVar(&width, "width", 28, "Right-hand companion tmux pane width in columns (min 24)")
	fs.BoolVar(&demoMode, "demo", false, "Start companion pane in demo carousel mode")
	fs.BoolVar(&minimal, "minimal", false, "Hide dim source/activity sub-label")
	fs.BoolVar(&dryRun, "dry-run", false, "Print the tmux command without executing it")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if _, err := sprite.ParseSpeedMode(speedFlag); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	if schemeFlag != "auto" {
		if _, err := sprite.ParseColorScheme(schemeFlag); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
	}

	binPath, err := os.Executable()
	if err != nil || strings.TrimSpace(binPath) == "" {
		binPath = "hexmoss"
	}
	tmuxArgs := buildTmuxSplitArgs(binPath, width, speciesName, schemeFlag, speedFlag, stateFile, customDir, demoMode, minimal)

	if dryRun {
		fmt.Fprintf(stdout, "tmux %s\n", strings.Join(tmuxArgs, " "))
		return 0
	}
	if strings.TrimSpace(os.Getenv("TMUX")) == "" {
		fmt.Fprintf(stderr, "error: not inside a tmux session ($TMUX is empty).\nRun `hexmoss watch --species %s` or launch Hexmoss.app instead.\n", speciesName)
		return 1
	}

	cmd := exec.Command("tmux", tmuxArgs...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(stderr, "error launching tmux companion pane: %v\n", err)
		return 1
	}
	return 0
}

func runPreviewCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		schemeFlag string
		customDir  string
		stageFlag  int
	)
	fs.StringVar(&schemeFlag, "color-scheme", "dark", "Terminal color scheme adaptation: auto, dark, or light")
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom *.json packs")
	fs.IntVar(&stageFlag, "stage", 1, "Evolution stage to preview (1, 2, or 3)")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	scheme, err := resolveColorSchemeFlag(schemeFlag)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	target := "all"
	if fs.NArg() > 0 {
		target = strings.TrimSpace(fs.Arg(0))
	}

	reg, _ := loadRegistry(customDir)
	var themes []*sprite.Theme
	if strings.EqualFold(target, "all") {
		themes = reg.List()
	} else {
		t, ok := reg.Get(target)
		if !ok {
			fmt.Fprintf(stderr, "error: %s\n", sprite.FormatUnknownThemeMessage(target, reg.Suggest(target, 3)))
			return 1
		}
		themes = []*sprite.Theme{t}
	}

	useColor := os.Getenv("NO_COLOR") == ""
	r := newUIRenderer(stdout)
	fmt.Fprintln(stdout, renderBrandHeader(r, fmt.Sprintf("形态预览 / Species Preview (%d pack(s), scheme=%s)", len(themes), scheme)))
	fmt.Fprintln(stdout)

	states := sprite.AllStates()
	for _, t := range themes {
		ev := visualForElement(t.Element)
		activeStageNum := stageFlag
		if stObj := t.StageFor(stageFlag); stObj != nil {
			activeStageNum = stObj.Stage
		}

		// Stage evolution timeline pill row
		var timeline []string
		entries := t.AtlasEntries()
		for i, entry := range entries {
			name := entry.Name
			if entry.Title != "" {
				name = entry.Title + " " + entry.Name
			}
			if entry.Stage == activeStageNum {
				timeline = append(timeline, r.NewStyle().
					Foreground(lipgloss.Color("#0B101A")).
					Background(ev.FG).
					Bold(true).
					Padding(0, 1).
					Render(fmt.Sprintf("● %s %s", formatDexNum(entry.DexNumber), name)))
			} else {
				timeline = append(timeline, r.NewStyle().
					Foreground(lipgloss.Color("#7D95BD")).
					Background(lipgloss.Color("#1A2232")).
					Padding(0, 1).
					Render(fmt.Sprintf("○ %s %s", formatDexNum(entry.DexNumber), name)))
			}
			if i < len(entries)-1 {
				timeline = append(timeline, r.NewStyle().Foreground(lipgloss.Color("#3D4A61")).Render(" ─ "))
			}
		}

		headerTop := r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true).Render(t.DisplayName) +
			"  " + r.NewStyle().Foreground(lipgloss.Color("#7D95BD")).Render("("+t.Name+")") +
			"  " + renderElementBadge(r, t.Element) +
			"  " + r.NewStyle().Foreground(lipgloss.Color("#637491")).Render(fmt.Sprintf("%dx%dpx", t.Width, t.Height*2))
		headerLines := []string{headerTop}
		if t.Description != "" {
			headerLines = append(headerLines, r.NewStyle().Foreground(lipgloss.Color("#8EA3C4")).Render(t.Description))
		}
		if len(timeline) > 0 {
			headerLines = append(headerLines, "", strings.Join(timeline, ""))
		}
		headerCard := r.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ev.Border).
			Padding(0, 2).
			Render(strings.Join(headerLines, "\n"))
		fmt.Fprintln(stdout, headerCard)

		rowGroups := [][]sprite.BuddyState{
			{states[0], sprite.StateThinking, states[1]},
			{states[2], states[3], states[4]},
			{sprite.StateSleeping},
		}
		if t.IsEgg() {
			rowGroups = [][]sprite.BuddyState{
				{sprite.StateIdle, sprite.StateWorking, sprite.StateHatching},
			}
		}
		for _, grp := range rowGroups {
			cards := make([]string, 0, len(grp)*2)
			for i, st := range grp {
				stColor := colorForState(st)
				sprLines := renderSpriteLines(t, activeStageNum, st, scheme, useColor)
				pill := r.NewStyle().
					Foreground(stColor).
					Bold(true).
					Align(lipgloss.Center).
					Width(t.Width).
					Render(stateShortPill(st))
				body := strings.Join(sprLines, "\n") + "\n\n" + pill
				card := r.NewStyle().
					Border(lipgloss.RoundedBorder()).
					BorderForeground(stColor).
					Padding(0, 2).
					Render(body)
				if i > 0 {
					cards = append(cards, " ")
				}
				cards = append(cards, card)
			}
			fmt.Fprintln(stdout, lipgloss.JoinHorizontal(lipgloss.Top, cards...))
		}
		fmt.Fprintln(stdout)
	}
	return 0
}

func runListCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		customDir   string
		asJSON      bool
		builtinOnly bool
	)
	fs.StringVar(&customDir, "custom-dir", "", "Optional extra directory for custom *.json packs")
	fs.BoolVar(&asJSON, "json", false, "Export full validated species definitions (including evolutions & palettes) as JSON")
	fs.BoolVar(&builtinOnly, "builtin-only", false, "Only list built-in Core Atlas packs (excludes local custom packs and DLCs)")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	var (
		reg     *sprite.Registry
		loadRes sprite.LoadResult
	)
	if builtinOnly {
		reg = sprite.NewRegistry()
	} else {
		reg, loadRes = loadRegistry(customDir)
	}
	themes := reg.List()
	if asJSON {
		exported := make([]*sprite.Theme, 0, len(themes))
		for _, t := range themes {
			cp := *t
			if t.IsPixel() {
				cp.States = stripPixelStateLines(t.States)
				if len(t.Evolutions) > 0 {
					evCopy := make([]sprite.EvolutionStage, len(t.Evolutions))
					for i, ev := range t.Evolutions {
						ev.States = stripPixelStateLines(ev.States)
						evCopy[i] = ev
					}
					cp.Evolutions = evCopy
				}
			}
			exported = append(exported, &cp)
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(exported); err != nil {
			fmt.Fprintf(stderr, "error encoding species JSON: %v\n", err)
			return 1
		}
		for _, w := range loadRes.Warnings {
			fmt.Fprintf(stderr, "warning: %s\n", w.String())
		}
		return 0
	}

	speciesList := reg.ListSpecies()
	eggList := reg.Eggs()
	fmt.Fprintln(stdout, "Species / 物种:")
	for _, t := range speciesList {
		kind := fmt.Sprintf("text %dx%d", t.Width, t.Height)
		if t.IsPixel() {
			kind = fmt.Sprintf("pixel %dx%dpx", t.Width, t.Height*2)
		}
		starterTag := ""
		if t.Starter {
			starterTag = " · starter"
		}
		srcTag := string(t.Source)
		if t.DLCPack != "" {
			srcTag = "dlc:" + t.DLCPack
		}
		fmt.Fprintf(stdout, "  %-10s %-16s [%-12s · %d stages%s · %s, %s]\n",
			t.Name, t.DisplayName, sprite.ElementLabel(t.Element), t.StageCount(), starterTag, kind, srcTag)
	}
	if len(eggList) > 0 {
		fmt.Fprintln(stdout, "\nMystery Eggs / 候选神秘蛋:")
		for _, t := range eggList {
			fmt.Fprintf(stdout, "  %-10s %-18s [%-12s · %d incubation stages, %s]\n",
				t.Name, t.DisplayName, sprite.ElementLabel(t.Element), t.StageCount(), t.Source)
		}
	}
	for _, w := range loadRes.Warnings {
		fmt.Fprintf(stderr, "warning: %s\n", w.String())
	}
	return 0
}

func movePositionalAfterFlags(args []string) []string {
	var flags, pos, afterDash []string
	hasDashDash := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			hasDashDash = true
			afterDash = append(afterDash, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	if hasDashDash {
		out := make([]string, 0, len(flags)+1+len(pos)+len(afterDash))
		out = append(out, flags...)
		out = append(out, "--")
		out = append(out, pos...)
		out = append(out, afterDash...)
		return out
	}
	return append(flags, pos...)
}

func stripPixelStateLines(src map[sprite.BuddyState]sprite.StateAnimation) map[sprite.BuddyState]sprite.StateAnimation {
	out := make(map[sprite.BuddyState]sprite.StateAnimation, len(src))
	for st, anim := range src {
		framesCopy := make([]sprite.Frame, len(anim.Frames))
		for i, fr := range anim.Frames {
			framesCopy[i] = sprite.Frame{
				Color:  fr.Color,
				Pixels: fr.Pixels,
			}
		}
		out[st] = sprite.StateAnimation{
			FPS:    anim.FPS,
			Frames: framesCopy,
		}
	}
	return out
}
