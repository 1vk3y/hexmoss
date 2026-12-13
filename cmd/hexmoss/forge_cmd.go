package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/1vk3y/hexmoss/pkg/config"
	"github.com/1vk3y/hexmoss/pkg/forge"
	"github.com/1vk3y/hexmoss/pkg/growth"
	"github.com/1vk3y/hexmoss/pkg/sprite"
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
	fmt.Fprintf(w, `hexmoss forge — Hexmoss 创意工坊 (PNG 4帧切图 · BYOK 生图直连流水线 · 创作者蛋池)

Usage:
  hexmoss forge config [flags]                 查看/配置 BYOK 生图/文本插槽与创作者专属标签
  hexmoss forge --from-png <img.png> [flags]   从任意 PNG/JPEG（或横向 4 帧精灵表）转换 24x24 / 32x32 物种包
  hexmoss forge "<创意描述>" [flags]           调用自有生图 API 生成 1x4 精灵表并自动切片铸造（--mode image|text）
  hexmoss forge validate <pack.json>           运行沙箱、对比度与 Ed25519 基因签名校验
  hexmoss forge register <pack.json> [--equip] 登记物种包至个人图鉴 (~/.config/hexmoss/packs)
  hexmoss forge pool-export [flags]            导出标准社区蛋池索引 (pool-index.json)
  hexmoss forge pool-sync <url-or-file>        同步社区共享蛋池物种包（自动校验 SHA-256 与沙箱）

Examples:
  hexmoss forge config --image-provider gemini --image-model gemini-nano-banana-3 --handle @1vk3y --tag CyberLab
  hexmoss forge "一只背着发光星云壳的水晶寄居蟹" --mode image --element aqua --locomotion swimmer --register --equip
  hexmoss forge --from-png crane_sheet.png --frames 4 --name cyber_crane --title "霓虹纸鹤" --element cyber --locomotion flier --size 32x32 --register --equip
  hexmoss forge validate ./cyber_crane.json
  hexmoss forge pool-export --out ./pool-index.json
`)
}

func runForgeConfigCmd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("forge config", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		cfgPath         string
		keyPath         string
		provider        string
		model           string
		baseURL         string
		apiKeyEnv       string
		defaultMode     string
		imageProvider   string
		imageModel      string
		imageBaseURL    string
		imageAPIKeyEnv  string
		proxyURL        string
		handle          string
		tag             string
		defaultSize     string
		saveKeychain    bool
		migrateKeychain bool
		asJSON          bool
	)
	fs.StringVar(&cfgPath, "config", forge.DefaultForgeConfigPath(), "Forge config JSON path")
	fs.StringVar(&keyPath, "key", forge.DefaultIdentityKeyPath(), "Creator Ed25519 key path")
	fs.StringVar(&provider, "provider", "", "BYOK text provider: openai | anthropic | gemini | openrouter | deepseek | ollama | custom")
	fs.StringVar(&model, "model", "", "Text model ID (e.g. gpt-4o-mini, claude-sonnet-4-20250514, gemini-3.5-flash-lite)")
	fs.StringVar(&baseURL, "base-url", "", "Custom text API base URL override")
	fs.StringVar(&apiKeyEnv, "api-key-env", "", "Environment variable name holding your text API key")
	fs.StringVar(&defaultMode, "mode", "", "Default prompt forge mode: auto | image | text")
	fs.StringVar(&imageProvider, "image-provider", "", "BYOK image-sheet provider: gemini | openai | openrouter | custom")
	fs.StringVar(&imageModel, "image-model", "", "Image model ID (e.g. gemini-nano-banana-3, gemini-3.1-flash-image, gemini-2.5-flash-image, gpt-image-1)")
	fs.StringVar(&imageBaseURL, "image-base-url", "", "Custom image API base URL override (e.g. Flux/ComfyUI OpenAI gateway)")
	fs.StringVar(&imageAPIKeyEnv, "image-api-key-env", "", "Optional separate env var holding your image API key")
	fs.StringVar(&proxyURL, "proxy", "", "Optional outbound HTTP/SOCKS5 proxy URL (e.g. http://127.0.0.1:1087; auto-detects macOS system/PAC proxy when empty)")
	fs.StringVar(&handle, "handle", "", "Creator handle (e.g. @1vk3y)")
	fs.StringVar(&tag, "tag", "", "Personal creator badge/tagline (<= 24 chars)")
	fs.StringVar(&defaultSize, "size", "", "Default canvas size: 32x32 | 24x24 | 22x16")
	fs.BoolVar(&saveKeychain, "save-keychain", false, "Prompt for API key and store securely in macOS Keychain")
	fs.BoolVar(&migrateKeychain, "migrate-keychain", false, "Explicitly migrate a legacy custom-gateway Keychain entry to the confirmed full-origin account")
	fs.BoolVar(&asJSON, "json", false, "Output forge config status as JSON")

	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	seenFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		seenFlags[f.Name] = true
	})

	cfg, err := forge.LoadForgeConfig(cfgPath)
	if err != nil {
		fmt.Fprintf(stderr, "error loading forge config: %v\n", err)
		return 1
	}

	mutated := false
	if seenFlags["provider"] {
		if err := cfg.SetProvider(provider); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		mutated = true
	}
	if seenFlags["model"] {
		cfg.Model = model
		mutated = true
	}
	if seenFlags["base-url"] {
		if err := cfg.SetBaseURL(baseURL); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		mutated = true
	}
	if seenFlags["api-key-env"] {
		cfg.SetAPIKeyEnv(apiKeyEnv)
		mutated = true
	}
	if seenFlags["mode"] {
		cfg.DefaultMode = defaultMode
		mutated = true
	}
	if seenFlags["image-provider"] {
		if err := cfg.SetImageProvider(imageProvider); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		mutated = true
	}
	if seenFlags["image-model"] {
		cfg.ImageModel = imageModel
		mutated = true
	}
	if seenFlags["image-base-url"] {
		if err := cfg.SetImageBaseURL(imageBaseURL); err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 2
		}
		mutated = true
	}
	if seenFlags["image-api-key-env"] {
		cfg.SetImageAPIKeyEnv(imageAPIKeyEnv)
		mutated = true
	}
	if seenFlags["proxy"] {
		if strings.EqualFold(strings.TrimSpace(proxyURL), "none") || strings.EqualFold(strings.TrimSpace(proxyURL), "auto") {
			cfg.ProxyURL = ""
		} else {
			cfg.ProxyURL = proxyURL
		}
		mutated = true
	}
	if seenFlags["handle"] {
		cfg.CreatorHandle = handle
		mutated = true
	}
	if seenFlags["tag"] {
		cfg.CreatorTag = tag
		mutated = true
	}
	if seenFlags["size"] {
		cfg.DefaultSize = defaultSize
		mutated = true
	}

	cfg.Normalize()

	// Belt-and-suspenders check: if the user explicitly passed a non-reset
	// --base-url or --image-base-url, verify it actually became the effective
	// endpoint origin (never silently ignored in favor of an unrelated account).
	if seenFlags["base-url"] && cfg.BaseURL != "" {
		if forge.EndpointOriginKey(cfg.EffectiveBaseURL()) != forge.EndpointOriginKey(cfg.BaseURL) {
			fmt.Fprintf(stderr, "error: explicit --base-url %q does not match effective endpoint for provider %q\n", forge.RedactEndpointURL(cfg.BaseURL), cfg.Provider)
			return 2
		}
	}
	if seenFlags["image-base-url"] && cfg.ImageBaseURL != "" {
		if forge.EndpointOriginKey(cfg.EffectiveImageBaseURL()) != forge.EndpointOriginKey(cfg.ImageBaseURL) {
			fmt.Fprintf(stderr, "error: explicit --image-base-url %q does not match effective endpoint for image provider %q\n", forge.RedactEndpointURL(cfg.ImageBaseURL), cfg.EffectiveImageProvider())
			return 2
		}
	}

	// Validate raw config endpoints BEFORE any Keychain read/write/migration or
	// config persistence so a malformed legacy endpoint can never cause a partial
	// Keychain overwrite before SaveForgeConfigAtomic rejects the config!
	if migrateKeychain || saveKeychain || mutated {
		if err := cfg.Validate(); err != nil {
			fmt.Fprintf(stderr, "error: %v (pass --base-url default / --image-base-url default to reset invalid endpoints)\n", err)
			return 2
		}
	}

	wantImageKeychain := seenFlags["image-provider"] || seenFlags["image-base-url"]
	var partialCleanupErr *forge.KeychainPartialCleanupError

	if migrateKeychain {
		var oldAcct, newAcct string
		var aerr error
		if wantImageKeychain {
			newAcct, aerr = cfg.KeychainAccountForImage()
			if aerr != nil {
				fmt.Fprintf(stderr, "error: %v\n", aerr)
				return 2
			}
			oldAcct, aerr = cfg.LegacyKeychainAccountForImage()
			if aerr != nil {
				fmt.Fprintf(stderr, "error: %v\n", aerr)
				return 2
			}
		} else {
			newAcct, aerr = cfg.KeychainAccountForText()
			if aerr != nil {
				fmt.Fprintf(stderr, "error: %v\n", aerr)
				return 2
			}
			oldAcct, aerr = cfg.LegacyKeychainAccountForText()
			if aerr != nil {
				fmt.Fprintf(stderr, "error: %v\n", aerr)
				return 2
			}
		}
		if oldAcct == "" {
			// Official provider account: retry legacy-service migration/cleanup for the same account.
			oldAcct = newAcct
		}
		if err := forge.MigrateKeychainSecret(oldAcct, newAcct); err != nil {
			var cerr *forge.KeychainPartialCleanupError
			if errors.As(err, &cerr) {
				partialCleanupErr = cerr
				cfg.UseKeychain = true
				mutated = true
				fmt.Fprintf(stdout, "✓ 新凭据已安全迁移至 macOS Keychain (%s / %s)\n", forge.ActiveKeychainServiceName(), newAcct)
				fmt.Fprintf(stderr, "warning: 旧版钥匙串条目清理失败（可再次运行 `--migrate-keychain` 重试清理）: %v\n", cerr)
			} else {
				fmt.Fprintf(stderr, "error migrating keychain secret: %v\n", err)
				return 1
			}
		} else {
			cfg.UseKeychain = true
			mutated = true
			fmt.Fprintf(stdout, "✓ 已安全迁移/清理钥匙串凭据 (%s / %s)\n", forge.ActiveKeychainServiceName(), newAcct)
		}
	}

	if saveKeychain {
		var kcTarget string
		var aerr error
		if wantImageKeychain {
			kcTarget, aerr = cfg.KeychainAccountForImage()
		} else {
			kcTarget, aerr = cfg.KeychainAccountForText()
		}
		if aerr != nil {
			fmt.Fprintf(stderr, "error: %v\n", aerr)
			return 2
		}
		fmt.Fprintf(stdout, "请输入 %s API Key（无回显输入，安全存入 macOS 钥匙串，不写入任何明文文件）：", kcTarget)
		var secret string
		if term.IsTerminal(int(os.Stdin.Fd())) {
			rawBytes, rerr := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(stdout)
			if rerr != nil {
				fmt.Fprintf(stderr, "error reading secret: %v\n", rerr)
				return 1
			}
			secret = string(rawBytes)
		} else {
			reader := bufio.NewReader(os.Stdin)
			line, rerr := reader.ReadString('\n')
			if rerr != nil && len(line) == 0 {
				fmt.Fprintf(stderr, "error reading secret: %v\n", rerr)
				return 1
			}
			secret = line
		}
		secret = strings.TrimSpace(secret)
		if secret == "" {
			fmt.Fprintf(stderr, "error: empty API key\n")
			return 2
		}
		if err := forge.SaveKeychainSecret(kcTarget, secret); err != nil {
			var cerr *forge.KeychainPartialCleanupError
			if errors.As(err, &cerr) {
				partialCleanupErr = cerr
				cfg.UseKeychain = true
				mutated = true
				fmt.Fprintf(stdout, "✓ 新凭据已安全写入 macOS Keychain (%s / %s)\n", forge.ActiveKeychainServiceName(), kcTarget)
				fmt.Fprintf(stderr, "warning: 旧版钥匙串条目清理失败（可再次运行 `--save-keychain` 重试清理）: %v\n", cerr)
			} else {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
		} else {
			cfg.UseKeychain = true
			mutated = true
			fmt.Fprintf(stdout, "✓ 已写入 macOS Keychain (%s / %s)\n", forge.ActiveKeychainServiceName(), kcTarget)
		}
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

	if partialCleanupErr != nil {
		return 1
	}

	cfgValidErr := cfg.Validate()

	if asJSON {
		var (
			keySrc    string
			imgKeySrc string
			kerr      error
			ikerr     error
		)
		if cfgValidErr != nil {
			kerr = cfgValidErr
			ikerr = cfgValidErr
		} else {
			_, keySrc, kerr = cfg.ResolveAPIKey()
			_, imgKeySrc, ikerr = cfg.ResolveImageAPIKey()
		}
		_, proxySrc := forge.ResolveEffectiveProxyURL(cfg)
		outObj := map[string]interface{}{
			"config_path":         cfgPath,
			"provider":            cfg.Provider,
			"model":               cfg.EffectiveModel(),
			"base_url":            forge.RedactEndpointURL(cfg.EffectiveBaseURL()),
			"api_key_env":         cfg.EffectiveAPIKeyEnv(),
			"api_key_ready":       kerr == nil,
			"api_key_source":      keySrc,
			"default_mode":        cfg.DefaultMode,
			"image_provider":      cfg.EffectiveImageProvider(),
			"image_model":         cfg.EffectiveImageModel(),
			"image_base_url":      forge.RedactEndpointURL(cfg.EffectiveImageBaseURL()),
			"image_api_key_env":   cfg.EffectiveImageAPIKeyEnv(),
			"image_api_key_ready": ikerr == nil,
			"image_key_source":    imgKeySrc,
			"proxy_url":           forge.RedactProxyURL(cfg.ProxyURL),
			"proxy_source":        proxySrc,
			"default_size":        cfg.DefaultSize,
			"creator_handle":      cfg.CreatorHandle,
			"creator_tag":         cfg.CreatorTag,
			"pubkey_short":        id.PubKeyShort,
		}
		if cfgValidErr != nil {
			outObj["config_error"] = cfgValidErr.Error()
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(outObj)
		return 0
	}

	r := newUIRenderer(stdout)
	fmt.Fprintln(stdout, renderBrandHeader(r, "创意工坊配置 / Forge BYOK & Creator ID"))
	fmt.Fprintln(stdout)

	var keyStatus, imgKeyStatus string
	if cfgValidErr != nil {
		keyStatus = "⚠ 配置异常（已跳过密钥解析）：" + cfgValidErr.Error()
		imgKeyStatus = "⚠ 配置异常（已跳过密钥解析）：" + cfgValidErr.Error()
	} else {
		keyStatus = "未检测到 (请设置环境变量 " + cfg.EffectiveAPIKeyEnv() + " 或 --save-keychain)"
		if _, src, kerr := cfg.ResolveAPIKey(); kerr == nil {
			keyStatus = "✓ 已就绪 (" + src + ")"
		}
		imgKeyStatus = "未检测到 (请设置环境变量 " + cfg.EffectiveImageAPIKeyEnv() + " 或 --image-provider ... --save-keychain)"
		if _, src, ikerr := cfg.ResolveImageAPIKey(); ikerr == nil {
			imgKeyStatus = "✓ 已就绪 (" + src + ")"
		}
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

	_, proxySrc := forge.ResolveEffectiveProxyURL(cfg)
	lines := []string{
		dim.Render("配置文件 Config    ") + val.Render(cfgPath),
		dim.Render("造兽模式 Mode      ") + accent.Render(cfg.DefaultMode) + dim.Render("  (推荐 image: 生图 4 帧直连切图)"),
		dim.Render("生图管线 Image API ") + accent.Render(cfg.EffectiveImageProvider()) + dim.Render("  ·  ") + val.Render(cfg.EffectiveImageModel()),
		dim.Render("生图密钥 Image Key ") + val.Render(imgKeyStatus),
		dim.Render("文本模型 Text API  ") + accent.Render(cfg.Provider) + dim.Render("  ·  ") + val.Render(cfg.EffectiveModel()),
		dim.Render("文本密钥 Text Key  ") + val.Render(keyStatus),
		dim.Render("网络代理 Proxy     ") + val.Render(proxySrc),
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
		cfgPath       string
		keyPath       string
		packsDir      string
		fromPNG       string
		stage2PNG     string
		stage3PNG     string
		stripFrames   int
		bgMode        string
		modeFlag      string
		imageProvider string
		imageModel    string
		imageBaseURL  string
		saveSheetPath string
		ipGuard       bool
		maxIPRisk     int
		slug          string
		displayName   string
		description   string
		element       string
		locomotion    string
		sizeStr       string
		stages        int
		maxColors     int
		outPath       string
		registerFlag  bool
		equipFlag     bool
		starterFlag   bool
		kindFlag      string
	)
	fs.StringVar(&cfgPath, "config", forge.DefaultForgeConfigPath(), "Forge config JSON path")
	fs.StringVar(&keyPath, "key", forge.DefaultIdentityKeyPath(), "Creator Ed25519 key path")
	fs.StringVar(&packsDir, "packs-dir", forge.DefaultUserPacksDir(), "Local Atlas packs directory for --register")
	fs.StringVar(&fromPNG, "from-png", "", "Import stage 1 sprite from a local PNG/JPEG image")
	fs.StringVar(&stage2PNG, "stage2", "", "Optional stage 2 PNG/JPEG image (used with --from-png)")
	fs.StringVar(&stage3PNG, "stage3", "", "Optional stage 3 PNG/JPEG image (used with --from-png)")
	fs.IntVar(&stripFrames, "strip-frames", 0, "Horizontal sprite-sheet frame count per PNG (1 = static; 4 = 4-frame strip; default 1 for --from-png, 4 for --mode image)")
	fs.IntVar(&stripFrames, "frames", 0, "Alias for --strip-frames")
	fs.StringVar(&bgMode, "bg", "auto", "Background removal for --from-png: auto | transparent | #RRGGBB")
	fs.StringVar(&modeFlag, "mode", "", "AI prompt forge mode: auto | image (1x4 Chibi sheet -> PNG slicer) | text (LLM JSON grid)")
	fs.StringVar(&imageProvider, "image-provider", "", "Override BYOK image provider: gemini | openai | openrouter | custom")
	fs.StringVar(&imageModel, "image-model", "", "Override BYOK image model ID")
	fs.StringVar(&imageBaseURL, "image-base-url", "", "Override BYOK image API base URL")
	fs.StringVar(&saveSheetPath, "save-sheet", "", "Optional path to save the raw generated 1x4 PNG sprite sheet")
	fs.BoolVar(&ipGuard, "ip-guard", true, "Enable 3-layer anti-lookalike originality guard (concept diverger + multimodal Vision IP audit)")
	fs.IntVar(&maxIPRisk, "max-ip-risk", forge.DefaultMaxIPRiskScore, "Max acceptable IP lookalike risk score (0..100) before automatic divergence redraw")
	fs.StringVar(&slug, "name", "", "Species slug (lowercase a-z, 0-9, _, -)")
	fs.StringVar(&displayName, "title", "", "Display name (e.g. '霓虹纸鹤 (CyberCrane)')")
	fs.StringVar(&description, "desc", "", "Short creature description")
	fs.StringVar(&element, "element", "", "Element: cosmic | flame | grass | volt | shadow | cyber | aqua | light")
	fs.StringVar(&locomotion, "locomotion", "", "Habitat locomotion: walker | flier | swimmer | phaser | rooted")
	fs.StringVar(&sizeStr, "size", "", "Target pixel canvas: 32x32 | 24x24 | 22x16")
	fs.IntVar(&stages, "stages", 1, "Number of evolution stages to forge with AI (1..3)")
	fs.IntVar(&maxColors, "max-colors", 16, "Max quantized body colors for --from-png / --mode image (<= 26; saliency-preserved)")
	fs.StringVar(&outPath, "out", "", "Output pack JSON file path (default: ./<slug>.json)")
	fs.BoolVar(&registerFlag, "register", false, "Register forged species into personal Atlas (~/.config/hexmoss/packs)")
	fs.BoolVar(&equipFlag, "equip", false, "Register AND immediately switch active partner to forged species")
	fs.BoolVar(&starterFlag, "starter", false, "Mark pack with starter=true metadata")
	fs.StringVar(&kindFlag, "kind", "species", "Pack kind: species | egg")

	if err := fs.Parse(movePositionalAfterFlags(args)); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	seenCreateFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		seenCreateFlags[f.Name] = true
	})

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
		if stripFrames <= 0 {
			stripFrames = 1
		}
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
		if seenCreateFlags["image-provider"] {
			if err := cfg.SetImageProvider(imageProvider); err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
		}
		if seenCreateFlags["image-model"] {
			cfg.ImageModel = imageModel
		}
		if seenCreateFlags["image-base-url"] {
			if err := cfg.SetImageBaseURL(imageBaseURL); err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 2
			}
		}
		cfg.Normalize()

		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
		defer cancel()

		var res *forge.ForgeResult
		var ferr error
		if cfg.ShouldUseImagePipeline(modeFlag) {
			if stripFrames <= 0 {
				stripFrames = 4
			}
			res, ferr = forge.ForgeWithImagePipeline(ctx, forge.ImageForgeOptions{
				Prompt:         prompt,
				Slug:           slug,
				DisplayName:    displayName,
				Description:    description,
				Element:        element,
				Locomotion:     locomotion,
				Kind:           kindFlag,
				Starter:        starterFlag,
				PixelWidth:     pxW,
				PixelHeight:    pxH,
				MaxColors:      maxColors,
				StripFrames:    stripFrames,
				Stages:         stages,
				SaveSheetPath:  saveSheetPath,
				DisableIPGuard: !ipGuard,
				MaxIPRisk:      maxIPRisk,
				Config:         cfg,
				Identity:       id,
				OnProgress: func(msg string) {
					fmt.Fprintf(stdout, "  ▸ %s\n", msg)
				},
			})
		} else {
			res, ferr = forge.ForgeWithLLM(ctx, forge.ForgePromptOptions{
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
		}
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
		_, _ = growth.UpdateProfileAtomic(profFile, func(prof *growth.Profile) (bool, error) {
			prof.ActiveSpecies = theme.Name
			sp := prof.EnsureSpecies(theme.Name)
			if theme.Creator != nil {
				sp.CreatorHandle = theme.Creator.Handle
				sp.CreatorTag = theme.Creator.Tag
			}
			sp.GenomeHash = theme.GenomeHash
			return true, nil
		})
	}

	printForgedCard(stdout, theme, outPath, registeredPath, attempts, equipFlag)
	return 0
}

func runForgeValidateCmd(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintf(stderr, "usage: hexmoss forge validate <pack.json>\n")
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
		fmt.Fprintf(stderr, "usage: hexmoss forge register <pack.json> [--equip]\n")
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
	fmt.Fprintf(stdout, "  现在可运行 `hexmoss preview %s` 预览，或在 Hexmoss.app 菜单点击「刷新工坊图鉴」立即召唤！\n", th.Name)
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
	fs.StringVar(&poolName, "name", "hexmoss-community-egg-pool", "Egg pool display name")
	fs.StringVar(&desc, "desc", "Community forged Hexmoss species pool", "Egg pool description")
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
		fmt.Fprintf(stderr, "usage: hexmoss forge pool-sync <pool-index.json path or https:// URL>\n")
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

	fmt.Fprintln(stdout, renderBrandHeader(r, "创意工坊成片 / Hexmoss Forge Output"))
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
		meta = append(meta, dim.Render("下一步         ")+val.Render("hexmoss forge register "+outPath+" --equip"))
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
