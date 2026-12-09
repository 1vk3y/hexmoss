package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/1vk3y/nyxo/pkg/config"
	"github.com/1vk3y/nyxo/pkg/forge"
	"github.com/1vk3y/nyxo/pkg/growth"
	"github.com/1vk3y/nyxo/pkg/sprite"
)

func runForgeCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printForgeUsage(stdout)
		return 0
	}

	first := strings.ToLower(strings.TrimSpace(args[0]))
	switch first {
	case "help", "-h", "--help":
		printForgeUsage(stdout)
		return 0
	case "config", "cfg":
		return runForgeConfigCmd(args[1:], stdout, stderr)
	case "validate", "check":
		return runForgeValidateCmd(args[1:], stdout, stderr)
	case "register", "install":
		return runForgeRegisterCmd(args[1:], stdout, stderr)
	case "pool-export":
		return runForgePoolExportCmd(args[1:], stdout, stderr)
	case "pool-sync":
		return runForgePoolSyncCmd(args[1:], stdout, stderr)
	default:
		return runForgeCreateCmd(args, stdout, stderr)
	}
}

func printForgeUsage(w io.Writer) {
	fmt.Fprintf(w, `nyxo forge — 霓索创意工坊 (PNG 图像转包 · BYOK AI 造兽 · 创作者蛋池)

Usage:
  nyxo forge config [flags]                 查看/配置 BYOK AI 插槽与创作者专属标签
  nyxo forge --from-png <img.png> [flags]   从任意 PNG/JPEG（或横向帧条）转换 24x24 / 32x32 像素物种包
  nyxo forge "<创意描述>" [flags]           调用自有 AI API-KEY + 自动校验修复 Harness 一键造兽
  nyxo forge validate <pack.json>           运行沙箱、对比度与 Ed25519 基因签名校验
  nyxo forge register <pack.json> [--equip] 登记物种包至个人图鉴 (~/.config/nyxo/packs)
  nyxo forge pool-export [flags]            导出标准社区蛋池索引 (pool-index.json)
  nyxo forge pool-sync <url-or-file>        同步社区共享蛋池物种包（自动校验 SHA-256 与沙箱）

Examples:
  nyxo forge config --provider openai --model gpt-4o-mini --handle @1vk3y --tag CyberLab
  nyxo forge --from-png crane.png --name cyber_crane --title "霓虹纸鹤" --element cyber --locomotion flier --size 32x32 --register --equip
  nyxo forge "一只折纸风格的赛博机械千纸鹤" --element cyber --locomotion flier --size 24x24 --register
  nyxo forge validate ./cyber_crane.json
  nyxo forge pool-export --out ./pool-index.json
`)
}

func runForgeConfigCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("forge config", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		cfgPath      string
		keyPath      string
		provider     string
		model        string
		baseURL      string
		apiKeyEnv    string
		handle       string
		tag          string
		defaultSize  string
		saveKeychain bool
	)
	fs.StringVar(&cfgPath, "config", forge.DefaultForgeConfigPath(), "Forge config JSON path")
	fs.StringVar(&keyPath, "key", forge.DefaultIdentityKeyPath(), "Creator Ed25519 key path")
	fs.StringVar(&provider, "provider", "", "BYOK provider: openai | anthropic | gemini | openrouter | deepseek | ollama | custom")
	fs.StringVar(&model, "model", "", "Model ID (e.g. gpt-4o-mini, claude-sonnet-4-20250514, gemini-2.5-flash)")
	fs.StringVar(&baseURL, "base-url", "", "Custom API base URL override")
	fs.StringVar(&apiKeyEnv, "api-key-env", "", "Environment variable name holding your API key")
	fs.StringVar(&handle, "handle", "", "Creator handle (e.g. @1vk3y)")
	fs.StringVar(&tag, "tag", "", "Personal creator badge/tagline (<= 24 chars)")
	fs.StringVar(&defaultSize, "size", "", "Default canvas size: 24x24 | 32x32 | 22x16")
	fs.BoolVar(&saveKeychain, "save-keychain", false, "Prompt for API key and store securely in macOS Keychain")

	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	cfg, err := forge.LoadForgeConfig(cfgPath)
	if err != nil {
		fmt.Fprintf(stderr, "error loading forge config: %v\n", err)
		return 1
	}

	mutated := false
	if strings.TrimSpace(provider) != "" {
		cfg.Provider = provider
		mutated = true
	}
	if strings.TrimSpace(model) != "" {
		cfg.Model = model
		mutated = true
	}
	if strings.TrimSpace(baseURL) != "" {
		cfg.BaseURL = baseURL
		mutated = true
	}
	if strings.TrimSpace(apiKeyEnv) != "" {
		cfg.APIKeyEnv = apiKeyEnv
		mutated = true
	}
	if strings.TrimSpace(handle) != "" {
		cfg.CreatorHandle = handle
		mutated = true
	}
	if strings.TrimSpace(tag) != "" {
		cfg.CreatorTag = tag
		mutated = true
	}
	if strings.TrimSpace(defaultSize) != "" {
		cfg.DefaultSize = defaultSize
		mutated = true
	}

	cfg.Normalize()

	if saveKeychain {
		fmt.Fprintf(stdout, "请输入 %s API Key（将安全存入 macOS 钥匙串，不写入任何明文文件）：", cfg.Provider)
		reader := bufio.NewReader(os.Stdin)
		secret, rerr := reader.ReadString('\n')
		if rerr != nil && len(secret) == 0 {
			fmt.Fprintf(stderr, "error reading secret: %v\n", rerr)
			return 1
		}
		secret = strings.TrimSpace(secret)
		if secret == "" {
			fmt.Fprintf(stderr, "error: empty API key\n")
			return 2
		}
		if err := forge.SaveKeychainSecret(cfg.Provider, secret); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		cfg.UseKeychain = true
		mutated = true
		fmt.Fprintf(stdout, "✓ 已写入 macOS Keychain (%s / %s)\n", forge.KeychainServiceName, cfg.Provider)
	}

	id, err := forge.EnsureCreatorIdentity(keyPath)
	if err != nil {
		fmt.Fprintf(stderr, "error initializing creator Ed25519 identity: %v\n", err)
		return 1
	}

	if mutated {
		if err := forge.SaveForgeConfigAtomic(cfgPath, cfg); err != nil {
			fmt.Fprintf(stderr, "error saving forge config: %v\n", err)
			return 1
		}
	}

	r := newUIRenderer(stdout)
	fmt.Fprintln(stdout, renderBrandHeader(r, "创意工坊配置 / Forge BYOK & Creator ID"))
	fmt.Fprintln(stdout)

	keyStatus := "未检测到 (请设置环境变量 " + cfg.EffectiveAPIKeyEnv() + " 或 --save-keychain)"
	if _, src, kerr := cfg.ResolveAPIKey(); kerr == nil {
		keyStatus = "✓ 已就绪 (" + src + ")"
	}
	handleShow := cfg.CreatorHandle
	if handleShow == "" {
		handleShow = "(未设置，可用 --handle @你的署名 配置)"
	}
	tagShow := cfg.CreatorTag
	if tagShow == "" {
		tagShow = "(未设置，可用 --tag 专属徽记 配置)"
	}

	dim := r.NewStyle().Foreground(lipgloss.Color("#7D95BD"))
	val := r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true)
	accent := r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true)

	lines := []string{
		dim.Render("配置文件 Config    ") + val.Render(cfgPath),
		dim.Render("AI 服务 Provider   ") + accent.Render(cfg.Provider) + dim.Render("  ·  ") + val.Render(cfg.EffectiveModel()),
		dim.Render("接口地址 Base URL  ") + val.Render(cfg.EffectiveBaseURL()),
		dim.Render("密钥状态 API Key   ") + val.Render(keyStatus),
		dim.Render("默认画幅 Canvas    ") + val.Render(cfg.DefaultSize+" px (支持最高 32x32)"),
		"",
		dim.Render("创作者署名 Handle  ") + accent.Render(handleShow),
		dim.Render("专属徽记 Tag       ") + val.Render(tagShow),
		dim.Render("基因公钥 Ed25519   ") + val.Render(id.PubKeyShort+"...  ("+keyPath+")"),
	}
	card := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2E4466")).
		Padding(1, 2).
		Render(strings.Join(lines, "\n"))
	fmt.Fprintln(stdout, card)
	return 0
}

func runForgeCreateCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("forge", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		cfgPath      string
		keyPath      string
		packsDir     string
		fromPNG      string
		stage2PNG    string
		stage3PNG    string
		stripFrames  int
		bgMode       string
		slug         string
		displayName  string
		description  string
		element      string
		locomotion   string
		sizeStr      string
		stages       int
		maxColors    int
		outPath      string
		registerFlag bool
		equipFlag    bool
		starterFlag  bool
		kindFlag     string
	)
	fs.StringVar(&cfgPath, "config", forge.DefaultForgeConfigPath(), "Forge config JSON path")
	fs.StringVar(&keyPath, "key", forge.DefaultIdentityKeyPath(), "Creator Ed25519 key path")
	fs.StringVar(&packsDir, "packs-dir", forge.DefaultUserPacksDir(), "Local Atlas packs directory for --register")
	fs.StringVar(&fromPNG, "from-png", "", "Import stage 1 sprite from a local PNG/JPEG image")
	fs.StringVar(&stage2PNG, "stage2", "", "Optional stage 2 PNG/JPEG image (used with --from-png)")
	fs.StringVar(&stage3PNG, "stage3", "", "Optional stage 3 PNG/JPEG image (used with --from-png)")
	fs.IntVar(&stripFrames, "strip-frames", 1, "Horizontal sprite-sheet frame count per PNG (1 = static image; 4 = 4-frame animated strip)")
	fs.IntVar(&stripFrames, "frames", 1, "Alias for --strip-frames")
	fs.StringVar(&bgMode, "bg", "auto", "Background removal for --from-png: auto | transparent | #RRGGBB")
	fs.StringVar(&slug, "name", "", "Species slug (lowercase a-z, 0-9, _, -)")
	fs.StringVar(&displayName, "title", "", "Display name (e.g. '霓虹纸鹤 (CyberCrane)')")
	fs.StringVar(&description, "desc", "", "Short creature description")
	fs.StringVar(&element, "element", "", "Element: cosmic | flame | grass | volt | shadow | cyber | aqua | light")
	fs.StringVar(&locomotion, "locomotion", "", "Habitat locomotion: walker | flier | swimmer | phaser | rooted")
	fs.StringVar(&sizeStr, "size", "", "Target pixel canvas: 22x16 | 24x24 | 32x32")
	fs.IntVar(&stages, "stages", 1, "Number of evolution stages to forge with AI (1..3)")
	fs.IntVar(&maxColors, "max-colors", 16, "Max quantized body colors for --from-png (<= 26; saliency-preserved)")
	fs.StringVar(&outPath, "out", "", "Output pack JSON file path (default: ./<slug>.json)")
	fs.BoolVar(&registerFlag, "register", false, "Register forged species into personal Atlas (~/.config/nyxo/packs)")
	fs.BoolVar(&equipFlag, "equip", false, "Register AND immediately switch active partner to forged species")
	fs.BoolVar(&starterFlag, "starter", false, "Mark pack with starter=true metadata")
	fs.StringVar(&kindFlag, "kind", "species", "Pack kind: species | egg")

	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	cfg, err := forge.LoadForgeConfig(cfgPath)
	if err != nil {
		fmt.Fprintf(stderr, "error loading forge config: %v\n", err)
		return 1
	}
	id, err := forge.EnsureCreatorIdentity(keyPath)
	if err != nil {
		fmt.Fprintf(stderr, "error initializing creator identity: %v\n", err)
		return 1
	}

	pxW, pxH := parseCanvasSizeFlag(sizeStr, cfg.DefaultSize)
	if equipFlag {
		registerFlag = true
	}

	var theme *sprite.Theme
	var attempts int

	if strings.TrimSpace(fromPNG) != "" {
		inSlug := slug
		if inSlug == "" {
			base := filepath.Base(fromPNG)
			inSlug = strings.TrimSuffix(base, filepath.Ext(base))
		}
		stageInputs := []forge.PNGImportStageInput{
			{Stage: 1, ImagePath: fromPNG, Name: displayName, Title: displayName, MinLevel: 1, Locomotion: locomotion},
		}
		if strings.TrimSpace(stage2PNG) != "" {
			stageInputs = append(stageInputs, forge.PNGImportStageInput{
				Stage: 2, ImagePath: stage2PNG, Name: displayName + " II", Title: displayName + "·进阶", MinLevel: 10,
			})
		}
		if strings.TrimSpace(stage3PNG) != "" {
			stageInputs = append(stageInputs, forge.PNGImportStageInput{
				Stage: 3, ImagePath: stage3PNG, Name: displayName + " III", Title: displayName + "·究极", MinLevel: 25,
			})
		}
		th, ierr := forge.ImportFromPNG(forge.PNGImportOptions{
			Slug:          inSlug,
			DisplayName:   displayName,
			Description:   description,
			Element:       element,
			Locomotion:    locomotion,
			Kind:          kindFlag,
			Starter:       starterFlag,
			PixelWidth:    pxW,
			PixelHeight:   pxH,
			MaxColors:     maxColors,
			BGMode:        bgMode,
			StripFrames:   stripFrames,
			Stages:        stageInputs,
			Identity:      id,
			CreatorHandle: cfg.CreatorHandle,
			CreatorTag:    cfg.CreatorTag,
		})
		if ierr != nil {
			fmt.Fprintf(stderr, "error importing PNG: %v\n", ierr)
			return 1
		}
		theme = th
		attempts = 1
	} else {
		prompt := strings.TrimSpace(strings.Join(fs.Args(), " "))
		if prompt == "" {
			fmt.Fprintf(stderr, "error: provide a creature prompt or --from-png <file.png>\n\n")
			printForgeUsage(stderr)
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()

		res, ferr := forge.ForgeWithLLM(ctx, forge.ForgePromptOptions{
			Prompt:      prompt,
			Slug:        slug,
			Element:     element,
			Locomotion:  locomotion,
			PixelWidth:  pxW,
			PixelHeight: pxH,
			Stages:      stages,
			Config:      cfg,
			Identity:    id,
			OnProgress: func(msg string) {
				fmt.Fprintf(stdout, "  ▸ %s\n", msg)
			},
		})
		if ferr != nil {
			fmt.Fprintf(stderr, "error forging creature: %v\n", ferr)
			return 1
		}
		theme = res.Theme
		attempts = res.Attempts
	}

	if strings.TrimSpace(outPath) == "" {
		outPath = theme.Name + ".json"
	}
	if err := forge.SaveThemePack(outPath, theme); err != nil {
		fmt.Fprintf(stderr, "error saving pack: %v\n", err)
		return 1
	}

	var registeredPath string
	if registerFlag {
		_, regPath, rerr := forge.RegisterPackFile(outPath, packsDir)
		if rerr != nil {
			fmt.Fprintf(stderr, "error registering pack: %v\n", rerr)
			return 1
		}
		registeredPath = regPath
	}
	if equipFlag {
		cfgFile := config.DefaultConfigPath()
		if appCfg, cerr := config.Load(cfgFile); cerr == nil {
			appCfg.ActiveSpecies = theme.Name
			_ = config.SaveAtomic(cfgFile, appCfg)
		}
		profFile := growth.DefaultProfilePath()
		if prof, perr := growth.LoadProfile(profFile); perr == nil && prof != nil {
			prof.ActiveSpecies = theme.Name
			sp := prof.EnsureSpecies(theme.Name)
			if theme.Creator != nil {
				sp.CreatorHandle = theme.Creator.Handle
				sp.CreatorTag = theme.Creator.Tag
			}
			sp.GenomeHash = theme.GenomeHash
			_ = growth.SaveProfileAtomic(profFile, prof)
		}
	}

	printForgedCard(stdout, theme, outPath, registeredPath, attempts, equipFlag)
	return 0
}

func runForgeValidateCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, "usage: nyxo forge validate <pack.json>\n")
		return 2
	}
	path := args[0]
	th, err := sprite.LoadThemeFile(path)
	if err != nil {
		fmt.Fprintf(stderr, "✕ 沙箱校验未通过 (%s): %v\n", path, err)
		return 1
	}
	verified, sigErr := forge.VerifyThemeSignature(th)
	if sigErr != nil {
		fmt.Fprintf(stderr, "✕ 基因签名校验失败 (%s): %v\n", path, sigErr)
		return 1
	}
	contrast := forge.CheckContrast(th)
	fmt.Fprintf(stdout, "✓ 沙箱校验通过：%s (%s)\n", th.DisplayName, th.Name)
	fmt.Fprintf(stdout, "  画幅：%dx%d px  ·  阶段数：%d  ·  生态：%s  ·  属性：%s\n",
		th.Width, th.Height*2, th.StageCount(), sprite.LocomotionLabel(th.LocomotionForStage(1)), sprite.ElementLabel(th.Element))
	fmt.Fprintf(stdout, "  对比度：颜色 %d 色 · 暗底 %v · 亮底 %v\n", contrast.PaletteCount, contrast.DarkOK, contrast.LightOK)
	if len(contrast.Warnings) > 0 {
		fmt.Fprintf(stdout, "  ⚠ 提示：%s\n", strings.Join(contrast.Warnings, "; "))
	}
	if th.GenomeHash != "" {
		sigStatus := "未签名"
		if verified {
			sigStatus = "✓ Ed25519 签名有效"
		}
		fmt.Fprintf(stdout, "  基因指纹：%s  (%s)\n", th.GenomeHash, sigStatus)
	}
	if th.Creator != nil && th.Creator.Handle != "" {
		fmt.Fprintf(stdout, "  创作者：%s  %s  (%s)\n", th.Creator.Handle, th.Creator.Tag, th.Creator.ForgedWith)
	}
	return 0
}

func runForgeRegisterCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("forge register", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		packsDir  string
		equipFlag bool
	)
	fs.StringVar(&packsDir, "packs-dir", forge.DefaultUserPacksDir(), "Target Atlas packs directory")
	fs.BoolVar(&equipFlag, "equip", false, "Immediately switch active partner to this species")
	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintf(stderr, "usage: nyxo forge register <pack.json> [--equip]\n")
		return 2
	}
	th, dst, err := forge.RegisterPackFile(fs.Arg(0), packsDir)
	if err != nil {
		fmt.Fprintf(stderr, "error registering pack: %v\n", err)
		return 1
	}
	if equipFlag {
		cfgFile := config.DefaultConfigPath()
		if appCfg, cerr := config.Load(cfgFile); cerr == nil {
			appCfg.ActiveSpecies = th.Name
			_ = config.SaveAtomic(cfgFile, appCfg)
		}
	}
	fmt.Fprintf(stdout, "✓ 已登记至个人图鉴：%s (%s) -> %s\n", th.DisplayName, th.Name, dst)
	fmt.Fprintf(stdout, "  现在可运行 `nyxo preview %s` 预览，或在 Nyxo.app 菜单点击「刷新工坊图鉴」立即召唤！\n", th.Name)
	return 0
}

func runForgePoolExportCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("forge pool-export", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		dirPath  string
		outPath  string
		poolName string
		desc     string
	)
	fs.StringVar(&dirPath, "dir", forge.DefaultUserPacksDir(), "Directory containing validated *.json packs")
	fs.StringVar(&outPath, "out", "pool-index.json", "Output pool-index.json file path")
	fs.StringVar(&poolName, "name", "nyxo-community-egg-pool", "Egg pool display name")
	fs.StringVar(&desc, "desc", "Community forged Nyxo species pool", "Egg pool description")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	idx, err := forge.BuildPoolIndex(dirPath, poolName, desc)
	if err != nil {
		fmt.Fprintf(stderr, "error building pool index: %v\n", err)
		return 1
	}
	data, err := json.MarshalIndent(idx, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "error encoding pool index: %v\n", err)
		return 1
	}
	data = append(data, '\n')
	if err := os.WriteFile(outPath, data, 0644); err != nil {
		fmt.Fprintf(stderr, "error writing %s: %v\n", outPath, err)
		return 1
	}
	fmt.Fprintf(stdout, "✓ 已导出社区蛋池索引：%s（收录 %d 个合规物种）\n", outPath, len(idx.Entries))
	return 0
}

func runForgePoolSyncCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("forge pool-sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var packsDir string
	fs.StringVar(&packsDir, "packs-dir", forge.DefaultUserPacksDir(), "Target local packs directory")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintf(stderr, "usage: nyxo forge pool-sync <pool-index.json path or https:// URL>\n")
		return 2
	}
	installed, warns, err := forge.SyncPoolSource(fs.Arg(0), packsDir, nil)
	if err != nil {
		fmt.Fprintf(stderr, "error syncing pool: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "✓ 社区蛋池同步完成：成功安装 %d 个物种至 %s\n", len(installed), packsDir)
	if len(installed) > 0 {
		fmt.Fprintf(stdout, "  物种列表：%s\n", strings.Join(installed, ", "))
	}
	for _, w := range warns {
		fmt.Fprintf(stderr, "  ⚠ %s\n", w)
	}
	return 0
}

func printForgedCard(stdout io.Writer, th *sprite.Theme, outPath, regPath string, attempts int, equipped bool) {
	r := newUIRenderer(stdout)
	scheme, _ := resolveColorSchemeFlag("auto")
	useColor := os.Getenv("NO_COLOR") == ""
	contrast := forge.CheckContrast(th)
	ev := visualForElement(th.Element)

	fmt.Fprintln(stdout, renderBrandHeader(r, "创意工坊成片 / Nyxo Forge Output"))
	fmt.Fprintln(stdout)

	// Render TrueColor sprite portrait preview on left.
	portraitLines := renderSpriteLines(th, 1, sprite.StateIdle, scheme, useColor)
	portraitCard := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(ev.Border).
		Padding(0, 1).
		Render(strings.Join(portraitLines, "\n"))

	dim := r.NewStyle().Foreground(lipgloss.Color("#7D95BD"))
	val := r.NewStyle().Foreground(lipgloss.Color("#F0F6FF")).Bold(true)
	okStyle := r.NewStyle().Foreground(lipgloss.Color("#4CE0C5")).Bold(true)

	meta := []string{
		val.Render(th.DisplayName) + "  " + renderElementBadge(r, th.Element),
		dim.Render("代号 Slug      ") + val.Render(th.Name),
		dim.Render("画幅 Canvas    ") + val.Render(fmt.Sprintf("%dx%d px  ·  %d 阶段", th.Width, th.Height*2, th.StageCount())),
		dim.Render("生态 Habitat   ") + val.Render(sprite.LocomotionLabel(th.LocomotionForStage(1))),
		dim.Render("基因 Genome    ") + val.Render(th.GenomeHash),
	}
	if th.Creator != nil {
		creatorLine := th.Creator.Handle
		if th.Creator.Tag != "" {
			creatorLine += " · " + th.Creator.Tag
		}
		if th.Creator.PubKeyShort != "" {
			creatorLine += " [" + th.Creator.PubKeyShort + "]"
		}
		meta = append(meta, dim.Render("创作者 Tag     ")+r.NewStyle().Foreground(lipgloss.Color("#FFE066")).Bold(true).Render(creatorLine))
		meta = append(meta, dim.Render("工坊来源       ")+val.Render(fmt.Sprintf("%s (第 %d 轮通过沙箱)", th.Creator.ForgedWith, attempts)))
	}
	meta = append(meta, dim.Render("输出文件       ")+val.Render(outPath))
	if regPath != "" {
		status := "✓ 已登记图鉴 (" + regPath + ")"
		if equipped {
			status += " · 已设为活跃伙伴"
		}
		meta = append(meta, okStyle.Render(status))
	} else {
		meta = append(meta, dim.Render("下一步         ")+val.Render("nyxo forge register "+outPath+" --equip"))
	}
	if len(contrast.Warnings) > 0 {
		meta = append(meta, r.NewStyle().Foreground(lipgloss.Color("#FFD166")).Render("⚠ "+strings.Join(contrast.Warnings, "; ")))
	}

	infoCard := r.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color("#2E4466")).
		Padding(1, 2).
		Render(strings.Join(meta, "\n"))

	fmt.Fprintln(stdout, lipgloss.JoinHorizontal(lipgloss.Top, portraitCard, "  ", infoCard))
}

func parseCanvasSizeFlag(flagVal, fallback string) (int, int) {
	raw := strings.ToLower(strings.TrimSpace(flagVal))
	if raw == "" {
		raw = strings.ToLower(strings.TrimSpace(fallback))
	}
	switch raw {
	case "22x16":
		return 22, 16
	case "32x32":
		return 32, 32
	default:
		return 24, 24
	}
}
