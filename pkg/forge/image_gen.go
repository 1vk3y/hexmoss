package forge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	maxImageAPIResponseBytes = 24 * 1024 * 1024 // 24 MiB safety cap for base64 image payloads
	maxRawImageDownloadBytes = 16 * 1024 * 1024 // 16 MiB cap for fetched PNG/JPEG bytes
)

// ImageForgeOptions configures the BYOK Image-API -> 4-frame PNG slicer pipeline.
type ImageForgeOptions struct {
	Prompt         string
	Slug           string
	DisplayName    string
	Description    string
	Element        string
	Locomotion     string
	Kind           string
	Starter        bool
	PixelWidth     int
	PixelHeight    int
	MaxColors      int
	StripFrames    int // defaults to 4 (4-frame horizontal animated Chibi sprite sheet)
	Stages         int // 1..3 evolution stages
	SaveSheetPath  string
	DisableIPGuard bool // false (default) enables 3-layer anti-lookalike originality harness
	MaxIPRisk      int  // max acceptable Vision IP risk score (default 54)
	Config         ForgeConfig
	Identity       *CreatorIdentity
	HTTPClient     *http.Client
	OnProgress     func(string)
}

// BuildChibiSpriteSheetPrompt wraps any short Chinese/English creature concept
// in Hexmoss's original cyber-naturalist 16-bit 1x4 horizontal sprite-sheet prompt
// specification (strictly free of monster-catching franchise triggers) so
// generated sheets slice cleanly into vivid, original 32x32 animations.
func BuildChibiSpriteSheetPrompt(userPrompt, element, locomotion string, stage, totalStages, stripFrames int, extraDirectives ...string) string {
	return BuildChibiSpriteSheetPromptWithBG(userPrompt, element, locomotion, stage, totalStages, stripFrames, false, extraDirectives...)
}

// BuildChibiSpriteSheetPromptWithBG builds the sprite-sheet generation prompt,
// optionally requesting native RGBA alpha transparency for models that support
// true transparent PNG output (such as Gemini Nano Banana 3).
func BuildChibiSpriteSheetPromptWithBG(userPrompt, element, locomotion string, stage, totalStages, stripFrames int, transparentBG bool, extraDirectives ...string) string {
	concept := strings.TrimSpace(userPrompt)
	if concept == "" {
		concept = "cute original cyberpunk-naturalist pixel companion creature"
	}
	if stripFrames != 1 && stripFrames != 4 {
		stripFrames = 4
	}
	elem := strings.ToLower(strings.TrimSpace(element))
	if elem == "" {
		elem = "cosmic"
	}
	loco := strings.ToLower(strings.TrimSpace(locomotion))
	if loco == "" {
		loco = "walker"
	}

	stageNote := ""
	if totalStages > 1 {
		switch stage {
		case 1:
			stageNote = "Evolution Stage 1 of 3 (adorable baby / hatchling form of this original species, smaller and rounder, establishing its signature Hexmoss palette & motif)."
		case 2:
			stageNote = "Evolution Stage 2 of 3 (juvenile / sleek evolved form of the EXACT SAME biological species, keeping the same palette & signature motif, clearly grown up)."
		case 3:
			stageNote = "Evolution Stage 3 of 3 (majestic final evolved form of the EXACT SAME biological species, keeping the same palette & signature motif, grand yet charming chibi proportions)."
		}
	}

	locoHint := ""
	switch loco {
	case "flier":
		locoHint = "Floating / hovering aerial silhouette with cute wings or buoyant posture."
	case "swimmer":
		locoHint = "Graceful aquatic / water-dwelling creature in natural swimming or horizontal aquatic posture (NO upright humanoid mascot stance, NO clay flower pot)."
	case "phaser":
		locoHint = "Ethereal cyber-phantom / digital floating silhouette with crisp neon spark accents."
	case "rooted":
		locoHint = "Charming stationary botanical / plant companion silhouette."
	default:
		locoHint = "Grounded charming creature in natural animal posture (quadruped animals stay on four legs/paws, NOT upright bald humanoid mascots)."
	}

	divBlock := ""
	var cleanDirs []string
	for _, d := range extraDirectives {
		if t := strings.TrimSpace(d); t != "" {
			cleanDirs = append(cleanDirs, "- "+t)
		}
	}
	if len(cleanDirs) > 0 {
		divBlock = "\nMANDATORY ORIGINALITY REDESIGN DIRECTIVES (must follow every item strictly):\n" + strings.Join(cleanDirs, "\n") + "\n"
	}

	bgLead := "on a solid flat pure white (#FFFFFF) background"
	bgGap := "generous empty white space"
	bgRule1 := "Solid flat pure white (#FFFFFF) background ONLY. Zero checkerboard, zero shadows underneath feet, zero text, zero borders, zero grid lines."
	bgRule2 := "Keep all 4 poses cleanly separated with generous white gaps between each frame so an automated horizontal alpha slicer can extract 4 exact frames."
	if transparentBG {
		bgLead = "on a 100% fully transparent RGBA alpha background (NO solid backdrop box, NO painted checkerboard)"
		bgGap = "generous empty transparent space"
		bgRule1 = "100% true transparent RGBA background ONLY. Zero painted checkerboard, zero white backdrop halo, zero shadows underneath feet, zero text, zero borders, zero grid lines."
		bgRule2 = "Keep all 4 poses cleanly separated with generous empty transparent gaps between each frame so an automated horizontal alpha slicer can extract 4 exact frames."
	}

	if stripFrames == 1 {
		return fmt.Sprintf(`Generate a single clean 16-bit indie pixel-art desktop companion sprite centered %s.
Subject: %s
Element theme: %s. Habitat: %s %s%s
Visual requirements:
- Original Hexmoss cyber-naturalist indie pixel art (~32x32 pixel grid aesthetic), charming proportions, crisp 1px dark outline.
- BIG expressive sparkling eyes with deep dark pupils and crisp pure-white catchlights.
- 100%% ORIGINAL silhouette, anatomy, and color palette — strictly AVOID imitating any existing commercial game, anime, or cartoon franchise mascot.
- NO blurry anti-aliasing, NO white glow halo, NO floor shadow, NO ground line, NO text, NO borders.`,
			bgLead, concept, elem, locoHint, stageNote, divBlock)
	}

	return fmt.Sprintf(`Generate a single clean 16-bit indie pixel-art desktop companion sprite sheet image (wide 16:9 horizontal strip containing EXACTLY 4 separate animation frames arranged left-to-right in a single horizontal row, evenly spaced with %s between them) %s.
Subject: %s
Element theme: %s. Habitat: %s %s%s

Visual design rules:
- Style: Original Hexmoss cyber-naturalist indie pixel art (cozy retro desktop companion aesthetic, ~32x32 pixel grid look per frame).
- Originality: 100%% ORIGINAL creature silhouette, natural biological posture, fresh color palette, and distinctive cyber/crystal micro-accent — NEVER mimic or copy any famous video game, anime, or cartoon mascot silhouette.
- Face: BIG expressive sparkling eyes with deep dark pupils and crisp pure-white catchlight sparkles.
- Outline: crisp 1px dark outline (NO blurry anti-aliasing, NO fuzzy glow halo).

The 4 horizontal frames (left to right, EXACT same character size and color palette across all 4 frames, consistently facing right in 3/4 view with head toward the right and tail toward the left, NO floor shadows, NO ground bars, NO boxes/gridlines/text):
1. Calm idle front-3/4 pose with bright sparkling open eyes.
2. Peaceful happy closed-eye smile (^ ^), relaxed cozy posture.
3. Excited joyful action / hop / flourish pose with happy smile and 2 tiny bright sparkle pixels nearby.
4. Friendly greeting / cheerful salute pose with bright sparkling eyes.

CRITICAL technical constraints:
- %s
- %s`,
		bgGap, bgLead, concept, elem, locoHint, stageNote, divBlock, bgRule1, bgRule2)
}

// ForgeWithImagePipeline calls the user's configured BYOK image-generation model
// to synthesize 1x4 Chibi pixel sprite sheet(s), then pipes them directly through
// Hexmoss's deterministic PNG auto-slicer, saliency-preserving quantizer, sandbox
// validator, and Ed25519 creator signature stamper.
func ForgeWithImagePipeline(ctx context.Context, opts ImageForgeOptions) (*ForgeResult, error) {
	prompt := strings.TrimSpace(opts.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("prompt cannot be empty")
	}
	cfg := opts.Config
	cfg.Normalize()

	pxW, pxH := opts.PixelWidth, opts.PixelHeight
	if pxW <= 0 || pxH <= 0 {
		pxW, pxH = 32, 32
	}
	if pxW > 32 {
		pxW = 32
	}
	if pxH > 32 {
		pxH = 32
	}
	if pxH%2 != 0 {
		pxH++
	}

	stripFrames := opts.StripFrames
	if stripFrames != 1 && stripFrames != 4 {
		stripFrames = 4
	}
	stages := opts.Stages
	if stages < 1 {
		stages = 1
	}
	if stages > 3 {
		stages = 3
	}
	maxColors := opts.MaxColors
	if maxColors <= 0 || maxColors > 26 {
		maxColors = 16
	}

	elem := strings.ToLower(strings.TrimSpace(opts.Element))
	if elem == "" {
		elem = inferElementFromPrompt(prompt)
	}
	loco := strings.ToLower(strings.TrimSpace(opts.Locomotion))
	if loco == "" {
		loco = inferLocomotionFromPrompt(prompt)
	}
	slug := strings.TrimSpace(opts.Slug)
	if slug == "" {
		slug = deriveSlugFromPrompt(prompt, elem)
	} else {
		slug = normalizeSlug(slug)
	}
	displayName := strings.TrimSpace(opts.DisplayName)
	if displayName == "" {
		displayName = deriveDisplayNameFromPrompt(prompt, slug)
	}
	desc := strings.TrimSpace(opts.Description)
	if desc == "" {
		desc = prompt
		if len([]rune(desc)) > 90 {
			desc = string([]rune(desc)[:89]) + "…"
		}
	}

	client := opts.HTTPClient
	if client == nil {
		client = NewForgeHTTPClient(cfg, 180*time.Second)
	}

	imgProv := cfg.EffectiveImageProvider()
	imgModel := cfg.EffectiveImageModel()

	maxIPRisk := opts.MaxIPRisk
	if maxIPRisk <= 0 || maxIPRisk > 100 {
		maxIPRisk = DefaultMaxIPRiskScore
	}

	var (
		progressMu sync.Mutex
		wg         sync.WaitGroup
		errMu      sync.Mutex
		firstErr   error
	)
	report := func(msg string) {
		if opts.OnProgress == nil {
			return
		}
		progressMu.Lock()
		opts.OnProgress(msg)
		progressMu.Unlock()
	}

	// Layer 2: Pre-Generation Concept Diverger (rewrites bare/trope-heavy prompts
	// into an unmistakable original Hexmoss visual brief + cohesive 1..3 stage briefs
	// and clean bilingual original names/slug).
	designPrompt := prompt
	stagePrompts := make([]string, stages)
	for i := range stagePrompts {
		stagePrompts[i] = designPrompt
	}
	baseZH, baseEN := splitBilingualDisplayName(displayName)
	stageTitles := []string{baseZH, baseZH + "·进阶", baseZH + "·究极"}
	stageNames := []string{baseEN, baseEN + " II", baseEN + " III"}
	if !opts.DisableIPGuard {
		report("🛡 启动原创度守卫：正在重构防撞脸视觉设计稿...")
		div, derr := DivergeConceptForOriginalityStages(ctx, cfg, prompt, elem, loco, stages, client)
		if derr == nil && div != nil {
			designPrompt = div.OriginalBrief
			for i := range stagePrompts {
				stagePrompts[i] = designPrompt
			}
			if strings.TrimSpace(opts.DisplayName) == "" && div.SuggestedName != "" {
				displayName = div.SuggestedName
				baseZH, baseEN = splitBilingualDisplayName(displayName)
				stageTitles = []string{baseZH, baseZH + "·进阶", baseZH + "·究极"}
				stageNames = []string{baseEN, baseEN + " II", baseEN + " III"}
			}
			if strings.TrimSpace(opts.Slug) == "" && div.SuggestedSlug != "" {
				slug = normalizeSlug(div.SuggestedSlug)
			}
			for _, sb := range div.StageBriefs {
				idx := sb.Stage - 1
				if idx >= 0 && idx < stages {
					if sb.Brief != "" {
						stagePrompts[idx] = sb.Brief
					}
					if sb.NameZH != "" {
						stageTitles[idx] = sb.NameZH
					}
					if sb.NameEN != "" {
						stageNames[idx] = sb.NameEN
					}
				}
			}
			if div.WasReframed {
				note := div.ReframeNote
				if note == "" {
					note = "已切换为原创体态、配色与赛博特征"
				}
				report(fmt.Sprintf("🛡 已自动防撞车重构：%s（%s）", displayName, note))
			} else if div.ReframeNote != "" {
				report(fmt.Sprintf("🛡 原创视觉蓝图就绪：%s（%s）", displayName, div.ReframeNote))
			}
		} else if derr != nil {
			report(fmt.Sprintf("⚠ 原创概念重构暂不可用（%s），启用第 1/3 层守卫继续", summarizeGuardError(derr)))
		}
	}

	tmpDir, err := os.MkdirTemp("", "hexmoss-forge-img-*")
	if err != nil {
		return nil, fmt.Errorf("create temp sheet dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	stageInputs := make([]PNGImportStageInput, stages)
	stageMinLevels := []int{1, 10, 25}
	var (
		usedModelMu sync.Mutex
		usedModel   = imgModel
	)

	for s := 1; s <= stages; s++ {
		stageNum := s
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Gentle stagger between concurrent stages to stay friendly to rate limits
			if stageNum > 1 {
				select {
				case <-time.After(time.Duration(stageNum-1) * 1200 * time.Millisecond):
				case <-ctx.Done():
					errMu.Lock()
					if firstErr == nil {
						firstErr = ctx.Err()
					}
					errMu.Unlock()
					return
				}
			}

			var (
				imgBytes        []byte
				ext             string
				extraDirectives []string
				lastAudit       *OriginalityAuditResult
			)
			maxLoops := 1
			if !opts.DisableIPGuard {
				maxLoops = 1 + DefaultMaxDivergeAttempts
			}

			for round := 1; round <= maxLoops; round++ {
				if round == 1 {
					bgTag := ""
					if SupportsNativeTransparentBG(imgProv, imgModel) {
						bgTag = " · 真透明底"
					}
					report(fmt.Sprintf("调用 %s / %s 生成 Stage %d/%d (%d 帧像素精灵表%s)...", imgProv, imgModel, stageNum, stages, stripFrames, bgTag))
				} else {
					report(fmt.Sprintf("🛡 Stage %d/%d 注入去雷同改造指令，第 %d/%d 轮重绘中...", stageNum, stages, round, maxLoops))
				}
				var (
					actualModel string
					gerr        error
				)
				imgBytes, ext, actualModel, gerr = generateStageSheetWithFallback(
					ctx, cfg, imgProv, imgModel,
					stagePrompts[stageNum-1], elem, loco, stageNum, stages, stripFrames, extraDirectives,
					client, report,
				)
				if gerr != nil {
					errMu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("generate stage %d sprite sheet: %w", stageNum, gerr)
					}
					errMu.Unlock()
					return
				}
				if actualModel != "" {
					usedModelMu.Lock()
					usedModel = actualModel
					usedModelMu.Unlock()
				}
				if ext == "" {
					ext = ".png"
				}

				// Layer 3: Post-Generation Multimodal Vision IP Originality Audit
				if opts.DisableIPGuard {
					break
				}
				audit, aerr := AuditSpriteSheetOriginality(ctx, cfg, imgBytes, ext, prompt, client)
				if aerr != nil {
					// Non-fatal if user's custom endpoint lacks vision support; proceed with Layer 1/2 protection.
					report(fmt.Sprintf("ℹ Stage %d/%d 视觉审计暂不可用（%s），保留前两层原创约束继续处理", stageNum, stages, summarizeGuardError(aerr)))
					break
				}
				lastAudit = audit
				if audit.RiskScore <= maxIPRisk {
					report(fmt.Sprintf("🛡 Stage %d/%d 原创度审计通过（撞脸风险 %d/100）", stageNum, stages, audit.RiskScore))
					break
				}
				resembles := strings.TrimSpace(audit.Resembles)
				if resembles == "" {
					resembles = "已知商业角色剪影"
				}
				if round < maxLoops {
					report(fmt.Sprintf("⚠ Stage %d/%d 检测到疑似撞脸（风险 %d/100 · %s），准备自动重塑...", stageNum, stages, audit.RiskScore, resembles))
					if len(audit.DivergenceDirectives) > 0 {
						extraDirectives = append(extraDirectives, audit.DivergenceDirectives...)
					} else {
						extraDirectives = append(extraDirectives,
							"Change body posture completely (e.g. quadruped/horizontal stance instead of upright bipedal)",
							"Shift primary color palette to a distinct fresh hue with glowing cyber-crystal markings",
							"Redesign head crest and tail anatomy so silhouette is 100% original",
						)
					}
				} else if audit.RiskScore >= HardRejectIPRiskScore {
					errMu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("原创度审计未通过（Stage %d 撞脸风险 %d/100 · 类似：%s），已阻止入库；请尝试更改动物形态/配色或加入独特赛博特征后重试", stageNum, audit.RiskScore, resembles)
					}
					errMu.Unlock()
					return
				} else {
					report(fmt.Sprintf("⚠ Stage %d/%d 复审风险 %d/100（低于拦截红线），已采用差异化版本", stageNum, stages, audit.RiskScore))
				}
			}
			_ = lastAudit
			tmpFile := filepath.Join(tmpDir, fmt.Sprintf("%s_stage%d%s", slug, stageNum, ext))
			if werr := os.WriteFile(tmpFile, imgBytes, 0600); werr != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("write temp sheet: %w", werr)
				}
				errMu.Unlock()
				return
			}

			if strings.TrimSpace(opts.SaveSheetPath) != "" {
				saveDst := strings.TrimSpace(opts.SaveSheetPath)
				if stages > 1 {
					baseExt := filepath.Ext(saveDst)
					if baseExt == "" {
						baseExt = ext
					}
					saveDst = strings.TrimSuffix(saveDst, filepath.Ext(saveDst)) + fmt.Sprintf("_s%d%s", stageNum, baseExt)
				}
				if dir := filepath.Dir(saveDst); dir != "" && dir != "." {
					_ = os.MkdirAll(dir, 0755)
				}
				_ = os.WriteFile(saveDst, imgBytes, 0644)
			}

			stageInputs[stageNum-1] = PNGImportStageInput{
				Stage:      stageNum,
				ImagePath:  tmpFile,
				Name:       stageNames[stageNum-1],
				Title:      stageTitles[stageNum-1],
				MinLevel:   stageMinLevels[stageNum-1],
				Locomotion: loco,
			}
			report(fmt.Sprintf("✓ Stage %d/%d 精灵表已就绪 (%d KB)", stageNum, stages, len(imgBytes)/1024))
		}()
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	if opts.OnProgress != nil {
		opts.OnProgress(fmt.Sprintf("自动切片 %d 帧 → 对齐头脚基准 → 眼神保真量化 (%dx%d px)...", stripFrames, pxW, pxH))
	}

	th, err := ImportFromPNG(PNGImportOptions{
		Slug:          slug,
		DisplayName:   displayName,
		Description:   desc,
		Element:       elem,
		Locomotion:    loco,
		Kind:          opts.Kind,
		Starter:       opts.Starter,
		PixelWidth:    pxW,
		PixelHeight:   pxH,
		MaxColors:     maxColors,
		BGMode:        "auto",
		StripFrames:   stripFrames,
		Stages:        stageInputs,
		Identity:      opts.Identity,
		CreatorHandle: cfg.CreatorHandle,
		CreatorTag:    cfg.CreatorTag,
	})
	if err != nil {
		return nil, fmt.Errorf("slice & quantize generated sprite sheet: %w", err)
	}

	// Stamp accurate image-pipeline provenance & refresh Ed25519 signature.
	if opts.Identity != nil {
		forgedWith := fmt.Sprintf("image:%s/%s", imgProv, usedModel)
		if err := StampTheme(th, opts.Identity, cfg.CreatorHandle, cfg.CreatorTag, forgedWith, time.Now()); err != nil {
			return nil, fmt.Errorf("sign forged image pack: %w", err)
		}
	}

	return &ForgeResult{
		Theme:    th,
		Attempts: 1,
	}, nil
}

// GenerateSpriteSheetBytes invokes the configured BYOK image generation API
// (Gemini generateContent / Imagen :predict / OpenAI images/generations / OpenRouter)
// and returns raw decoded PNG/JPEG image bytes + extension.
func GenerateSpriteSheetBytes(ctx context.Context, cfg ForgeConfig, prompt string, client *http.Client) ([]byte, string, error) {
	cfg.Normalize()
	if client == nil {
		client = NewForgeHTTPClient(cfg, 120*time.Second)
	}
	apiKey, _, err := cfg.ResolveImageAPIKey()
	if err != nil {
		return nil, "", err
	}
	prov := cfg.EffectiveImageProvider()
	baseURL := cfg.EffectiveImageBaseURL()
	customBase := cfg.HasCustomImageBaseURL()
	model := cfg.EffectiveImageModel()

	switch prov {
	case ProviderGemini:
		if strings.HasPrefix(strings.ToLower(model), "imagen-") {
			return callGeminiImagenPredict(ctx, client, baseURL, customBase, model, apiKey, prompt)
		}
		return callGeminiImageGenerateContent(ctx, client, baseURL, customBase, model, apiKey, prompt)
	case ProviderOpenRouter:
		return callOpenRouterImageAPI(ctx, client, baseURL, model, apiKey, prompt)
	default:
		return callOpenAIImageGenerations(ctx, client, baseURL, model, apiKey, prompt)
	}
}

// resolveGeminiEndpoints builds ordered candidate endpoints for Gemini API keys.
// New Google AI Studio keys AND Vertex AI Express keys can both carry an `AQ.`
// prefix, so we always try the primary Gemini Developer API first and only fall
// back to Vertex AI Express Mode when an `AQ.` key is rejected on the primary
// endpoint (and never embed the API key in the URL query string).
func resolveGeminiEndpoints(baseURL string, customBase bool, model, action, apiKey string) []string {
	primary := fmt.Sprintf("%s/models/%s:%s", strings.TrimRight(baseURL, "/"), model, action)
	if !customBase && strings.HasPrefix(strings.TrimSpace(apiKey), "AQ.") {
		vertexExpress := fmt.Sprintf("https://aiplatform.googleapis.com/v1/publishers/google/models/%s:%s", model, action)
		return []string{primary, vertexExpress}
	}
	return []string{primary}
}

func resolveGeminiImageFallbackModels(provider, primary string) []string {
	primary = strings.TrimSpace(primary)
	if strings.ToLower(strings.TrimSpace(provider)) != ProviderGemini {
		return []string{primary}
	}
	var out []string
	seen := make(map[string]bool)
	add := func(m string) {
		m = strings.TrimSpace(m)
		if m != "" && !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	add(primary)
	low := strings.ToLower(primary)
	if strings.Contains(low, "nano-banana-3") {
		add("gemini-3.1-flash-image")
		add("gemini-2.5-flash-image")
	} else if strings.Contains(low, "3.1-flash-image") || strings.Contains(low, "nano-banana-2") {
		add("gemini-2.5-flash-image")
	}
	return out
}

func shouldFallbackImageModel(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "http 503") ||
		strings.Contains(m, "http 429") ||
		strings.Contains(m, "http 404") ||
		strings.Contains(m, "unavailable") ||
		strings.Contains(m, "no capacity") ||
		strings.Contains(m, "not_found") ||
		strings.Contains(m, "no longer available")
}

func generateStageSheetWithFallback(
	ctx context.Context,
	cfg ForgeConfig,
	imgProv, primaryModel string,
	stagePrompt, elem, loco string,
	stageNum, totalStages, stripFrames int,
	extraDirectives []string,
	client *http.Client,
	report func(string),
) ([]byte, string, string, error) {
	candidates := resolveGeminiImageFallbackModels(imgProv, primaryModel)
	var lastErr error
	for idx, candModel := range candidates {
		candCfg := cfg
		candCfg.ImageModel = candModel
		transparentBG := SupportsNativeTransparentBG(imgProv, candModel)
		sheetPrompt := BuildChibiSpriteSheetPromptWithBG(stagePrompt, elem, loco, stageNum, totalStages, stripFrames, transparentBG, extraDirectives...)

		// When fallback models are available, retry primary at most once before
		// swiftly failing over so users aren't stuck waiting on 503 capacity spikes.
		maxAttempts := 3
		if idx+1 < len(candidates) {
			maxAttempts = 2
		}
		data, ext, err := generateSpriteSheetWithRetryMax(ctx, candCfg, sheetPrompt, client, maxAttempts, func(retry int, cause error) {
			if report != nil {
				report(fmt.Sprintf("Stage %d/%d 遇到临时波动，正在自动第 %d 次重试...", stageNum, totalStages, retry))
			}
		})
		if err == nil {
			return data, ext, candModel, nil
		}
		lastErr = err
		if idx+1 < len(candidates) && shouldFallbackImageModel(err) {
			if report != nil {
				report(fmt.Sprintf("⚠ Stage %d/%d %s 算力暂满，自动回退至 %s...", stageNum, totalStages, candModel, candidates[idx+1]))
			}
			continue
		}
		break
	}
	return nil, "", primaryModel, lastErr
}

func generateSpriteSheetWithRetry(ctx context.Context, cfg ForgeConfig, prompt string, client *http.Client, onRetry func(int, error)) ([]byte, string, error) {
	return generateSpriteSheetWithRetryMax(ctx, cfg, prompt, client, 3, onRetry)
}

func generateSpriteSheetWithRetryMax(ctx context.Context, cfg ForgeConfig, prompt string, client *http.Client, maxAttempts int, onRetry func(int, error)) ([]byte, string, error) {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			if onRetry != nil {
				onRetry(attempt, lastErr)
			}
			backoff := time.Duration(attempt) * 2 * time.Second
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
				return nil, "", ctx.Err()
			}
		}
		data, ext, err := GenerateSpriteSheetBytes(ctx, cfg, prompt, client)
		if err == nil {
			return data, ext, nil
		}
		lastErr = err
		if !isRetryableImageError(err) {
			return nil, "", err
		}
	}
	return nil, "", lastErr
}

func isRetryableImageError(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "http 429") ||
		strings.Contains(m, "http 500") ||
		strings.Contains(m, "http 502") ||
		strings.Contains(m, "http 503") ||
		strings.Contains(m, "http 504") ||
		strings.Contains(m, "timeout") ||
		strings.Contains(m, "eof") ||
		strings.Contains(m, "connection reset")
}

func postGeminiWithFallback(ctx context.Context, client *http.Client, endpoints []string, apiKey string, payload interface{}) ([]byte, error) {
	headers := map[string]string{
		"x-goog-api-key": apiKey,
	}
	var primaryErr error
	for idx, ep := range endpoints {
		body, err := postJSONAndRead(ctx, client, ep, headers, payload)
		if err == nil {
			return body, nil
		}
		if idx == 0 {
			primaryErr = err
		}
		// Only fall back to Vertex AI Express when primary explicitly rejects the key itself;
		// never mask real quota/safety/bad-request errors with a secondary Vertex 403!
		if idx+1 < len(endpoints) {
			msg := strings.ToLower(err.Error())
			if strings.Contains(msg, "api_key_invalid") || strings.Contains(msg, "api key not valid") || strings.Contains(msg, "api_key_service_blocked") {
				continue
			}
		}
		break
	}
	return nil, primaryErr
}

func callGeminiImageGenerateContent(ctx context.Context, client *http.Client, baseURL string, customBase bool, model, apiKey, prompt string) ([]byte, string, error) {
	endpoints := resolveGeminiEndpoints(baseURL, customBase, model, "generateContent", apiKey)
	imageConfig := map[string]string{
		"aspectRatio": "16:9",
	}
	if SupportsNativeTransparentBG(ProviderGemini, model) {
		imageConfig["background"] = "transparent"
	}
	payload := map[string]interface{}{
		"contents": []map[string]interface{}{
			{
				"role": "user",
				"parts": []map[string]string{
					{"text": prompt},
				},
			},
		},
		"generationConfig": map[string]interface{}{
			"responseModalities": []string{"TEXT", "IMAGE"},
			"imageConfig":        imageConfig,
		},
	}
	bodyBytes, err := postGeminiWithFallback(ctx, client, endpoints, apiKey, payload)
	if err != nil {
		return nil, "", err
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					InlineData *struct {
						MimeType string `json:"mimeType"`
						Data     string `json:"data"`
					} `json:"inlineData"`
					InlineDataSnake *struct {
						MimeType string `json:"mime_type"`
						Data     string `json:"data"`
					} `json:"inline_data"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return nil, "", fmt.Errorf("parse gemini image response: %w", err)
	}
	for _, cand := range parsed.Candidates {
		for _, part := range cand.Content.Parts {
			if part.InlineData != nil && strings.TrimSpace(part.InlineData.Data) != "" {
				raw, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(part.InlineData.Data))
				if derr != nil {
					return nil, "", fmt.Errorf("decode gemini inlineData: %w", derr)
				}
				return raw, extForMime(part.InlineData.MimeType), nil
			}
			if part.InlineDataSnake != nil && strings.TrimSpace(part.InlineDataSnake.Data) != "" {
				raw, derr := base64.StdEncoding.DecodeString(strings.TrimSpace(part.InlineDataSnake.Data))
				if derr != nil {
					return nil, "", fmt.Errorf("decode gemini inline_data: %w", derr)
				}
				return raw, extForMime(part.InlineDataSnake.MimeType), nil
			}
		}
	}
	return nil, "", fmt.Errorf("gemini image response contained no inline image payload (try model gemini-2.5-flash-image or imagen-3.0-generate-002)")
}

func callGeminiImagenPredict(ctx context.Context, client *http.Client, baseURL string, customBase bool, model, apiKey, prompt string) ([]byte, string, error) {
	endpoints := resolveGeminiEndpoints(baseURL, customBase, model, "predict", apiKey)
	payload := map[string]interface{}{
		"instances": []map[string]string{
			{"prompt": prompt},
		},
		"parameters": map[string]interface{}{
			"sampleCount": 1,
			"aspectRatio": "16:9",
		},
	}
	bodyBytes, err := postGeminiWithFallback(ctx, client, endpoints, apiKey, payload)
	if err != nil {
		return nil, "", err
	}

	var parsed struct {
		Predictions []struct {
			BytesBase64Encoded string `json:"bytesBase64Encoded"`
			MimeType           string `json:"mimeType"`
		} `json:"predictions"`
	}
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return nil, "", fmt.Errorf("parse imagen response: %w", err)
	}
	if len(parsed.Predictions) == 0 || strings.TrimSpace(parsed.Predictions[0].BytesBase64Encoded) == "" {
		return nil, "", fmt.Errorf("imagen response returned empty predictions")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(parsed.Predictions[0].BytesBase64Encoded))
	if err != nil {
		return nil, "", fmt.Errorf("decode imagen base64: %w", err)
	}
	return raw, extForMime(parsed.Predictions[0].MimeType), nil
}

func callOpenAIImageGenerations(ctx context.Context, client *http.Client, baseURL, model, apiKey, prompt string) ([]byte, string, error) {
	endpoint := strings.TrimRight(baseURL, "/") + "/images/generations"
	size := "1536x1024"
	if strings.Contains(strings.ToLower(model), "dall-e-3") {
		size = "1792x1024"
	} else if strings.Contains(strings.ToLower(model), "dall-e-2") {
		size = "1024x1024"
	}
	payload := map[string]interface{}{
		"model":  model,
		"prompt": prompt,
		"n":      1,
		"size":   size,
	}
	if !strings.HasPrefix(strings.ToLower(model), "gpt-image-") {
		payload["response_format"] = "b64_json"
	}
	headers := map[string]string{}
	if apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	bodyBytes, err := postJSONAndRead(ctx, client, endpoint, headers, payload)
	if err != nil {
		return nil, "", err
	}

	var parsed struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return nil, "", fmt.Errorf("parse openai image response: %w", err)
	}
	if len(parsed.Data) == 0 {
		return nil, "", fmt.Errorf("openai image response returned empty data array")
	}
	if b64 := strings.TrimSpace(parsed.Data[0].B64JSON); b64 != "" {
		raw, derr := base64.StdEncoding.DecodeString(b64)
		if derr != nil {
			return nil, "", fmt.Errorf("decode openai b64_json: %w", derr)
		}
		return raw, detectImageExt(raw), nil
	}
	if imgURL := strings.TrimSpace(parsed.Data[0].URL); imgURL != "" {
		return fetchImageURLOrDataURI(ctx, client, imgURL)
	}
	return nil, "", fmt.Errorf("openai image response contained neither b64_json nor url")
}

func callOpenRouterImageAPI(ctx context.Context, client *http.Client, baseURL, model, apiKey, prompt string) ([]byte, string, error) {
	endpoint := strings.TrimRight(baseURL, "/") + "/chat/completions"
	payload := map[string]interface{}{
		"model":      model,
		"modalities": []string{"image", "text"},
		"messages": []map[string]string{
			{"role": "user", "content": prompt},
		},
	}
	headers := map[string]string{
		"Authorization": "Bearer " + apiKey,
		"HTTP-Referer":  "https://github.com/1vk3y/hexmoss",
		"X-Title":       "Hexmoss Forge",
	}
	bodyBytes, err := postJSONAndRead(ctx, client, endpoint, headers, payload)
	if err != nil {
		return nil, "", err
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Images []struct {
					ImageURL struct {
						URL string `json:"url"`
					} `json:"image_url"`
					URL string `json:"url"`
				} `json:"images"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(bodyBytes, &parsed); err != nil {
		return nil, "", fmt.Errorf("parse openrouter image response: %w", err)
	}
	for _, ch := range parsed.Choices {
		for _, img := range ch.Message.Images {
			u := strings.TrimSpace(img.ImageURL.URL)
			if u == "" {
				u = strings.TrimSpace(img.URL)
			}
			if u != "" {
				return fetchImageURLOrDataURI(ctx, client, u)
			}
		}
		// Fallback: structured content parts containing image_url
		var parts []struct {
			Type     string `json:"type"`
			ImageURL *struct {
				URL string `json:"url"`
			} `json:"image_url"`
		}
		if json.Unmarshal(ch.Message.Content, &parts) == nil {
			for _, part := range parts {
				if part.ImageURL != nil && strings.TrimSpace(part.ImageURL.URL) != "" {
					return fetchImageURLOrDataURI(ctx, client, part.ImageURL.URL)
				}
			}
		}
	}
	return nil, "", fmt.Errorf("openrouter response contained no generated image")
}

func postJSONAndRead(ctx context.Context, client *http.Client, endpoint string, headers map[string]string, payload interface{}) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxImageAPIResponseBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 320 {
			snippet = snippet[:320] + "…"
		}
		return nil, fmt.Errorf("image API HTTP %d: %s", resp.StatusCode, snippet)
	}
	return body, nil
}

func fetchImageURLOrDataURI(ctx context.Context, client *http.Client, rawURL string) ([]byte, string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if strings.HasPrefix(trimmed, "data:") {
		comma := strings.IndexByte(trimmed, ',')
		if comma < 0 {
			return nil, "", fmt.Errorf("malformed data URI in image response")
		}
		meta := trimmed[5:comma]
		b64 := strings.TrimSpace(trimmed[comma+1:])
		decoded, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, "", fmt.Errorf("decode image data URI: %w", err)
		}
		mime := strings.SplitN(meta, ";", 2)[0]
		ext := extForMime(mime)
		if ext == "" {
			ext = detectImageExt(decoded)
		}
		return decoded, ext, nil
	}

	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
		return nil, "", fmt.Errorf("unsupported image URL scheme")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, trimmed, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("download generated image HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRawImageDownloadBytes))
	if err != nil {
		return nil, "", err
	}
	ext := extForMime(resp.Header.Get("Content-Type"))
	if ext == "" {
		ext = detectImageExt(data)
	}
	return data, ext, nil
}

func extForMime(mime string) string {
	m := strings.ToLower(strings.TrimSpace(mime))
	switch {
	case strings.Contains(m, "jpeg"), strings.Contains(m, "jpg"):
		return ".jpg"
	case strings.Contains(m, "png"):
		return ".png"
	default:
		return ""
	}
}

func detectImageExt(data []byte) string {
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return ".jpg"
	}
	return ".png"
}

func inferElementFromPrompt(prompt string) string {
	p := strings.ToLower(prompt)
	switch {
	case strings.Contains(p, "火"), strings.Contains(p, "焰"), strings.Contains(p, "炎"), strings.Contains(p, "flame"), strings.Contains(p, "fire"), strings.Contains(p, "phoenix"):
		return "flame"
	case strings.Contains(p, "水"), strings.Contains(p, "海"), strings.Contains(p, "鱼"), strings.Contains(p, "鲸"), strings.Contains(p, "蝾螈"), strings.Contains(p, "水母"), strings.Contains(p, "aqua"), strings.Contains(p, "water"), strings.Contains(p, "axolotl"), strings.Contains(p, "jellyfish"):
		return "aqua"
	case strings.Contains(p, "草"), strings.Contains(p, "叶"), strings.Contains(p, "花"), strings.Contains(p, "森"), strings.Contains(p, "莲"), strings.Contains(p, "仙人掌"), strings.Contains(p, "grass"), strings.Contains(p, "leaf"), strings.Contains(p, "plant"):
		return "grass"
	case strings.Contains(p, "电"), strings.Contains(p, "雷"), strings.Contains(p, "volt"), strings.Contains(p, "spark"), strings.Contains(p, "thunder"):
		return "volt"
	case strings.Contains(p, "机"), strings.Contains(p, "赛博"), strings.Contains(p, "芯片"), strings.Contains(p, "cyber"), strings.Contains(p, "mecha"), strings.Contains(p, "robot"):
		return "cyber"
	case strings.Contains(p, "幽"), strings.Contains(p, "暗"), strings.Contains(p, "影"), strings.Contains(p, "鬼"), strings.Contains(p, "shadow"), strings.Contains(p, "ghost"), strings.Contains(p, "phantom"):
		return "shadow"
	case strings.Contains(p, "光"), strings.Contains(p, "圣"), strings.Contains(p, "light"), strings.Contains(p, "angel"), strings.Contains(p, "prism"):
		return "light"
	default:
		return "cosmic"
	}
}

func inferLocomotionFromPrompt(prompt string) string {
	p := strings.ToLower(prompt)
	switch {
	case strings.Contains(p, "鸟"), strings.Contains(p, "鹤"), strings.Contains(p, "蝶"), strings.Contains(p, "蜂"), strings.Contains(p, "翼"), strings.Contains(p, "飞"), strings.Contains(p, "鹰"), strings.Contains(p, "bird"), strings.Contains(p, "crane"), strings.Contains(p, "butterfly"), strings.Contains(p, "fly"), strings.Contains(p, "wing"):
		return "flier"
	case strings.Contains(p, "鱼"), strings.Contains(p, "鲸"), strings.Contains(p, "海"), strings.Contains(p, "水母"), strings.Contains(p, "蝾螈"), strings.Contains(p, "莲"), strings.Contains(p, "swim"), strings.Contains(p, "fish"), strings.Contains(p, "axolotl"), strings.Contains(p, "jellyfish"):
		return "swimmer"
	case strings.Contains(p, "幽灵"), strings.Contains(p, "鬼"), strings.Contains(p, "瞬移"), strings.Contains(p, "数据"), strings.Contains(p, "ghost"), strings.Contains(p, "phantom"), strings.Contains(p, "glitch"):
		return "phaser"
	case strings.Contains(p, "盆栽"), strings.Contains(p, "仙人掌"), strings.Contains(p, "捕蝇草"), strings.Contains(p, "扎根"), strings.Contains(p, "cactus"), strings.Contains(p, "bonsai"), strings.Contains(p, "rooted"):
		return "rooted"
	default:
		return "walker"
	}
}

func deriveSlugFromPrompt(prompt, elem string) string {
	var b strings.Builder
	lastUnderscore := false
	for _, r := range strings.ToLower(prompt) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastUnderscore = false
		} else if !lastUnderscore && b.Len() > 0 {
			b.WriteByte('_')
			lastUnderscore = true
		}
		if b.Len() >= 20 {
			break
		}
	}
	s := strings.Trim(b.String(), "_")
	if len(s) >= 3 {
		return normalizeSlug(s)
	}
	// Pure non-ASCII prompt (e.g. Chinese): build deterministic readable slug
	var sum uint32 = 2166136261
	for _, b := range []byte(prompt) {
		sum ^= uint32(b)
		sum *= 16777619
	}
	prefix := elem
	if prefix == "" {
		prefix = "hexmoss"
	}
	return normalizeSlug(fmt.Sprintf("%s_%04x", prefix, sum&0xFFFF))
}

func deriveDisplayNameFromPrompt(prompt, slug string) string {
	trimmed := strings.TrimSpace(prompt)
	runes := []rune(trimmed)
	if len(runes) == 0 {
		return slug
	}
	if len(runes) <= 12 {
		return trimmed
	}
	return string(runes[:12])
}

// splitBilingualDisplayName separates "中文名 (EnglishName)" into clean CN/EN
// labels so multi-stage fallback names never look like "晶甲海龟 (Prism)·进阶".
func splitBilingualDisplayName(display string) (zh, en string) {
	s := strings.TrimSpace(display)
	if s == "" {
		return "Hexmoss", "Hexmoss"
	}
	open := strings.IndexByte(s, '(')
	close := strings.LastIndexByte(s, ')')
	if open > 0 && close > open+1 {
		left := strings.TrimSpace(s[:open])
		right := strings.TrimSpace(s[open+1 : close])
		if left != "" && right != "" {
			return left, right
		}
	}
	return s, s
}
