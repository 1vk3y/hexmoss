package forge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/1vk3y/nyxo/pkg/sprite"
)

// ForgePromptOptions controls BYOK LLM pixel-creature generation via the deterministic Harness.
type ForgePromptOptions struct {
	Prompt         string
	Slug           string // optional override
	Element        string // optional hint
	Locomotion     string // optional hint
	PixelWidth     int    // default 24 (supports 22, 24, 32)
	PixelHeight    int    // default 24 (even, <= 32)
	Stages         int    // 1..3 (default 1 for crisp reliability; 3 for full evolution line)
	MaxRepairTries int    // default 3
	Config         ForgeConfig
	Identity       *CreatorIdentity
	HTTPClient     *http.Client // optional custom client (used in unit tests)
	OnProgress     func(msg string)
}

// ForgeResult returns the validated, signed Theme plus repair-loop telemetry.
type ForgeResult struct {
	Theme         *sprite.Theme
	Attempts      int
	Contrast      ContrastReport
	ForgedWith    string
	RepairHistory []string
}

type llmMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// llmBlueprint is the compact creative JSON schema requested from the LLM; the
// deterministic Harness expands verified keyframes into all 7 Nyxo states so
// token usage stays lean and pixel alignment accuracy stays high.
type llmBlueprint struct {
	Slug        string              `json:"slug"`
	DisplayName string              `json:"display_name"`
	Description string              `json:"description"`
	Element     string              `json:"element"`
	Locomotion  string              `json:"locomotion"`
	Palette     map[string]string   `json:"palette"`
	Stages      []llmBlueprintStage `json:"stages"`
}

type llmBlueprintStage struct {
	Stage      int               `json:"stage"`
	Name       string            `json:"name"`
	Title      string            `json:"title"`
	MinLevel   int               `json:"min_level"`
	Locomotion string            `json:"locomotion,omitempty"`
	Palette    map[string]string `json:"palette,omitempty"`
	FrameA     []string          `json:"frame_a"`
	FrameB     []string          `json:"frame_b,omitempty"`
}

// ForgeWithLLM executes the BYOK AI pixel-creature Harness with deterministic
// sandbox validation and an automatic multi-turn repair loop.
func ForgeWithLLM(ctx context.Context, opts ForgePromptOptions) (*ForgeResult, error) {
	prompt := strings.TrimSpace(opts.Prompt)
	if prompt == "" {
		return nil, fmt.Errorf("prompt cannot be empty")
	}
	cfg := opts.Config
	cfg.Normalize()
	apiKey, _, err := cfg.ResolveAPIKey()
	if err != nil {
		return nil, err
	}

	pxW := opts.PixelWidth
	pxH := opts.PixelHeight
	if pxW <= 0 || pxH <= 0 {
		pxW, pxH = parsePixelSize(cfg.DefaultSize)
	}
	if pxH%2 != 0 {
		pxH++
	}
	if pxW > sprite.MaxPixelWidth || pxH > sprite.MaxPixelHeight {
		return nil, fmt.Errorf("pixel canvas %dx%d exceeds maximum %dx%d", pxW, pxH, sprite.MaxPixelWidth, sprite.MaxPixelHeight)
	}
	stages := opts.Stages
	if stages < 1 {
		stages = 1
	}
	if stages > 3 {
		stages = 3
	}
	maxTries := opts.MaxRepairTries
	if maxTries < 1 {
		maxTries = 3
	}
	client := opts.HTTPClient
	if client == nil {
		client = NewForgeHTTPClient(cfg, 90*time.Second)
	}

	sysPrompt := buildHarnessSystemPrompt(pxW, pxH, stages)
	userPrompt := buildHarnessUserPrompt(prompt, opts.Slug, opts.Element, opts.Locomotion, pxW, pxH, stages)
	messages := []llmMessage{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: userPrompt},
	}

	var repairHistory []string
	for attempt := 1; attempt <= maxTries; attempt++ {
		if opts.OnProgress != nil {
			if attempt == 1 {
				opts.OnProgress(fmt.Sprintf("正在调用 %s (%s) 生成 %dx%d 像素蓝图...", cfg.Provider, cfg.EffectiveModel(), pxW, pxH))
			} else {
				opts.OnProgress(fmt.Sprintf("沙箱检测到细节问题，正在执行第 %d/%d 轮自动修复...", attempt, maxTries))
			}
		}

		rawReply, callErr := callBYOKProvider(ctx, client, cfg, apiKey, messages)
		if callErr != nil {
			return nil, fmt.Errorf("LLM request failed on attempt %d: %w", attempt, callErr)
		}

		jsonStr, extractErr := extractJSONObject(rawReply)
		if extractErr != nil {
			diag := fmt.Sprintf("Response did not contain a valid JSON object: %v. Return ONLY raw JSON matching the schema.", extractErr)
			repairHistory = append(repairHistory, diag)
			messages = append(messages, llmMessage{Role: "assistant", Content: rawReply}, llmMessage{Role: "user", Content: diag})
			continue
		}

		var bp llmBlueprint
		if unmarshalErr := json.Unmarshal([]byte(jsonStr), &bp); unmarshalErr != nil {
			diag := fmt.Sprintf("JSON parse error: %v. Fix syntax and return ONLY valid JSON.", unmarshalErr)
			repairHistory = append(repairHistory, diag)
			messages = append(messages, llmMessage{Role: "assistant", Content: jsonStr}, llmMessage{Role: "user", Content: diag})
			continue
		}

		theme, valErrors := compileAndValidateBlueprint(&bp, opts, pxW, pxH, stages, cfg)
		if len(valErrors) > 0 {
			diag := "Sandbox validation failed. Fix EVERY error listed below and return the corrected full JSON object ONLY:\n- " + strings.Join(valErrors, "\n- ")
			repairHistory = append(repairHistory, strings.Join(valErrors, "; "))
			messages = append(messages, llmMessage{Role: "assistant", Content: jsonStr}, llmMessage{Role: "user", Content: diag})
			continue
		}

		forgedWith := fmt.Sprintf("%s/%s", cfg.Provider, cfg.EffectiveModel())
		if err := StampTheme(theme, opts.Identity, cfg.CreatorHandle, cfg.CreatorTag, forgedWith, time.Now()); err != nil {
			return nil, fmt.Errorf("stamp forged theme: %w", err)
		}
		norm, err := sprite.NormalizeTheme(theme)
		if err != nil {
			diag := fmt.Sprintf("Final sandbox normalize error: %v. Return fixed JSON ONLY.", err)
			repairHistory = append(repairHistory, err.Error())
			messages = append(messages, llmMessage{Role: "assistant", Content: jsonStr}, llmMessage{Role: "user", Content: diag})
			continue
		}

		return &ForgeResult{
			Theme:         norm,
			Attempts:      attempt,
			Contrast:      CheckContrast(norm),
			ForgedWith:    forgedWith,
			RepairHistory: repairHistory,
		}, nil
	}

	return nil, fmt.Errorf("auto-repair loop exhausted after %d attempts (last errors: %s)", maxTries, strings.Join(repairHistory, " | "))
}

func buildHarnessSystemPrompt(pxW, pxH, stages int) string {
	return fmt.Sprintf(`You are Nyxo Forge, an expert cyber-pixel creature designer.
Output ONLY a single raw JSON object (no markdown fences, no commentary).

CRITICAL DESIGN RULES:
1. ORIGINALITY & SILHOUETTE: Never draw a plain generic round blob or recolor a circle! Give the creature an unmistakable, asymmetrical or iconic silhouette (wings, horns, antennae, tail, legs, mechanical limbs, origami folds, fins, petals, floating crystals, etc.) with crisp dark outlines, 2-3 shading tones, bright eyes, and glowing cyber accents.
2. EXACT GRID: Every pixel frame MUST have EXACTLY %d rows, and EVERY row MUST have EXACTLY %d ASCII characters (no spaces, no tabs, no emojis, no Unicode).
3. PALETTE: Use '.' as "transparent". Define 6 to 16 single-character ASCII keys (a-z, A-Z, 0-9) mapped strictly to "#RRGGBB" hex colors. Include at least one dark outline color (luma < 80) AND one bright highlight/eye color (luma > 180) so the sprite reads crisply on BOTH dark and light macOS terminals.
4. DENSITY: Opaque pixels (non-'.') should cover roughly 15%% to 72%% of the canvas, grounded cleanly near row %d..%d.
5. LOCOMOTION: Choose one of "walker", "flier", "swimmer", "phaser", or "rooted" matching the anatomy.
6. ELEMENT: Choose one of "cosmic", "flame", "grass", "volt", "shadow", "cyber", "aqua", or "light".
7. STAGES: Output exactly %d stage object(s) in "stages", each with "frame_a" (idle pose) and "frame_b" (subtle breathing/wing/tail/glow movement frame of exact %dx%d size).

JSON SCHEMA:
{
  "slug": "lowercase_slug",
  "display_name": "中文名 (EnglishName)",
  "description": "Concise 1-sentence lore description.",
  "element": "cyber",
  "locomotion": "flier",
  "palette": { ".": "transparent", "o": "#141A29", "b": "#3B82F6", "w": "#F8FAFC" },
  "stages": [
    {
      "stage": 1,
      "name": "EnglishName",
      "title": "中文简称",
      "min_level": 1,
      "locomotion": "flier",
      "frame_a": ["...%d chars...", "...(%d rows total)..."],
      "frame_b": ["...%d chars...", "...(%d rows total)..."]
    }
  ]
}`, pxH, pxW, pxH-3, pxH-2, stages, pxW, pxH, pxW, pxH, pxW, pxH)
}

func buildHarnessUserPrompt(prompt, slugHint, elemHint, locHint string, pxW, pxH, stages int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Design an original cyber-pixel creature for Nyxo based on this concept:\n%s\n\n", prompt)
	fmt.Fprintf(&b, "Canvas: %dx%d pixels (%d evolution stage(s)).\n", pxW, pxH, stages)
	if strings.TrimSpace(slugHint) != "" {
		fmt.Fprintf(&b, "Use slug: %q.\n", normalizeSlug(slugHint))
	}
	if strings.TrimSpace(elemHint) != "" {
		fmt.Fprintf(&b, "Use element: %q.\n", strings.ToLower(strings.TrimSpace(elemHint)))
	}
	if strings.TrimSpace(locHint) != "" {
		fmt.Fprintf(&b, "Use locomotion: %q.\n", normalizeLocomotion(locHint))
	}
	b.WriteString("Return ONLY the valid JSON object now.")
	return b.String()
}

func compileAndValidateBlueprint(bp *llmBlueprint, opts ForgePromptOptions, pxW, pxH, expectedStages int, cfg ForgeConfig) (*sprite.Theme, []string) {
	var errs []string
	if len(bp.Palette) == 0 {
		errs = append(errs, "palette is empty")
	}
	pal := make(map[string]string, len(bp.Palette)+4)
	pal["."] = "transparent"
	for k, v := range bp.Palette {
		if len(k) != 1 {
			errs = append(errs, fmt.Sprintf("palette key %q must be a single ASCII character", k))
			continue
		}
		if _, err := sprite.ParsePaletteColor(v); err != nil {
			errs = append(errs, fmt.Sprintf("palette[%q]: %v", k, err))
			continue
		}
		pal[k] = v
	}
	if len(pal) > sprite.MaxPaletteColors {
		errs = append(errs, fmt.Sprintf("palette has %d entries (max %d)", len(pal), sprite.MaxPaletteColors))
	}
	if len(bp.Stages) == 0 {
		errs = append(errs, "stages array is empty")
		return nil, errs
	}

	slug := bp.Slug
	if strings.TrimSpace(opts.Slug) != "" {
		slug = opts.Slug
	}
	slug = normalizeSlug(slug)
	if err := sprite.ValidateThemeName(slug); err != nil {
		errs = append(errs, fmt.Sprintf("invalid slug %q: %v", slug, err))
	}

	element := strings.ToLower(strings.TrimSpace(bp.Element))
	if strings.TrimSpace(opts.Element) != "" {
		element = strings.ToLower(strings.TrimSpace(opts.Element))
	}
	if element == "" {
		element = "cyber"
	}
	locomotion := normalizeLocomotion(bp.Locomotion)
	if strings.TrimSpace(opts.Locomotion) != "" {
		locomotion = normalizeLocomotion(opts.Locomotion)
	}

	fxCyan := reservePaletteColor(pal, "#4CE0C5")
	fxGold := reservePaletteColor(pal, "#FFD166")
	fxRed := reservePaletteColor(pal, "#FF5A73")

	var evStages []sprite.EvolutionStage
	for idx, st := range bp.Stages {
		stageNum := st.Stage
		if stageNum <= 0 {
			stageNum = idx + 1
		}
		mergedPal := make(map[string]string, len(pal)+len(st.Palette))
		for k, v := range pal {
			mergedPal[k] = v
		}
		for k, v := range st.Palette {
			if len(k) != 1 {
				errs = append(errs, fmt.Sprintf("stage %d palette key %q must be 1 ASCII char", stageNum, k))
				continue
			}
			if _, err := sprite.ParsePaletteColor(v); err != nil {
				errs = append(errs, fmt.Sprintf("stage %d palette[%q]: %v", stageNum, k, err))
				continue
			}
			mergedPal[k] = v
		}

		if frameErrs := validatePixelGrid(st.FrameA, pxW, pxH, mergedPal, fmt.Sprintf("stage %d frame_a", stageNum)); len(frameErrs) > 0 {
			errs = append(errs, frameErrs...)
		}
		grids := [][]string{st.FrameA}
		if len(st.FrameB) > 0 {
			if frameErrs := validatePixelGrid(st.FrameB, pxW, pxH, mergedPal, fmt.Sprintf("stage %d frame_b", stageNum)); len(frameErrs) > 0 {
				errs = append(errs, frameErrs...)
			} else {
				grids = append(grids, st.FrameB)
			}
		}

		if len(errs) == 0 {
			minLv := st.MinLevel
			if minLv <= 0 {
				switch stageNum {
				case 1:
					minLv = 1
				case 2:
					minLv = 10
				default:
					minLv = 25
				}
			}
			states := synthesizeAnimatedStates(grids, pxW, pxH, fxCyan, fxGold, fxRed)
			ev := sprite.EvolutionStage{
				Stage:      stageNum,
				Name:       strings.TrimSpace(st.Name),
				Title:      strings.TrimSpace(st.Title),
				MinLevel:   minLv,
				Locomotion: st.Locomotion,
				Palette:    st.Palette,
				States:     states,
			}
			if ev.Name == "" {
				ev.Name = bp.DisplayName
			}
			if ev.Title == "" {
				ev.Title = ev.Name
			}
			evStages = append(evStages, ev)
		}
	}

	if len(errs) > 0 {
		return nil, errs
	}

	displayName := strings.TrimSpace(bp.DisplayName)
	if displayName == "" {
		displayName = slug
	}
	theme := &sprite.Theme{
		ThemeMetadata: sprite.ThemeMetadata{
			Name:        slug,
			DisplayName: displayName,
			Description: strings.TrimSpace(bp.Description),
			Kind:        sprite.KindSpecies,
			Element:     element,
			Locomotion:  locomotion,
			Rarity:      "forged",
			RenderMode:  sprite.RenderModePixel,
			Width:       pxW,
			Height:      pxH / 2,
			Source:      sprite.SourceCustom,
		},
		Palette:    pal,
		Evolutions: evStages,
	}
	if err := sprite.ValidateTheme(theme); err != nil {
		return nil, []string{err.Error()}
	}
	return theme, nil
}

func validatePixelGrid(rows []string, wantW, wantH int, palette map[string]string, label string) []string {
	var errs []string
	if len(rows) != wantH {
		errs = append(errs, fmt.Sprintf("%s has %d rows, MUST have exactly %d rows", label, len(rows), wantH))
		return errs
	}
	opaque := 0
	total := wantW * wantH
	unknownKeys := make(map[byte]bool)
	for rIdx, row := range rows {
		if len(row) != wantW {
			errs = append(errs, fmt.Sprintf("%s row %d has length %d, MUST be exactly %d ASCII chars", label, rIdx, len(row), wantW))
			if len(errs) >= 6 {
				break
			}
			continue
		}
		for cIdx := 0; cIdx < len(row); cIdx++ {
			ch := row[cIdx]
			if ch == '.' || ch == ' ' {
				continue
			}
			if _, ok := palette[string(ch)]; !ok {
				unknownKeys[ch] = true
				continue
			}
			opaque++
		}
	}
	if len(unknownKeys) > 0 {
		keys := make([]string, 0, len(unknownKeys))
		for k := range unknownKeys {
			keys = append(keys, string(k))
		}
		errs = append(errs, fmt.Sprintf("%s uses undefined palette keys: %s", label, strings.Join(keys, ", ")))
	}
	if len(errs) == 0 && total > 0 {
		ratio := float64(opaque) / float64(total)
		if ratio < 0.08 {
			errs = append(errs, fmt.Sprintf("%s is almost empty (only %.0f%% opaque pixels); draw a clear creature silhouette", label, ratio*100))
		} else if ratio > 0.85 {
			errs = append(errs, fmt.Sprintf("%s is too solidly filled (%.0f%% opaque); leave transparent '.' margins around silhouette", label, ratio*100))
		}
	}
	return errs
}

func callBYOKProvider(ctx context.Context, client *http.Client, cfg ForgeConfig, apiKey string, messages []llmMessage) (string, error) {
	switch cfg.Provider {
	case ProviderAnthropic:
		return callAnthropic(ctx, client, cfg, apiKey, messages)
	case ProviderGemini:
		return callGemini(ctx, client, cfg, apiKey, messages)
	default:
		return callOpenAICompat(ctx, client, cfg, apiKey, messages)
	}
}

func callOpenAICompat(ctx context.Context, client *http.Client, cfg ForgeConfig, apiKey string, messages []llmMessage) (string, error) {
	endpoint := cfg.EffectiveBaseURL() + "/chat/completions"
	reqBody := map[string]interface{}{
		"model":       cfg.EffectiveModel(),
		"messages":    messages,
		"temperature": 0.45,
	}
	raw, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, endpoint, truncateStr(string(body), 300))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("decode OpenAI-compatible response: %w", err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("empty choices returned by %s", cfg.Provider)
	}
	return parsed.Choices[0].Message.Content, nil
}

func callAnthropic(ctx context.Context, client *http.Client, cfg ForgeConfig, apiKey string, messages []llmMessage) (string, error) {
	endpoint := cfg.EffectiveBaseURL() + "/messages"
	var sys string
	var conv []map[string]string
	for _, m := range messages {
		if m.Role == "system" {
			sys = m.Content
			continue
		}
		conv = append(conv, map[string]string{"role": m.Role, "content": m.Content})
	}
	reqBody := map[string]interface{}{
		"model":       cfg.EffectiveModel(),
		"max_tokens":  4096,
		"temperature": 0.45,
		"system":      sys,
		"messages":    conv,
	}
	raw, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-api-key", apiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d from Anthropic: %s", resp.StatusCode, truncateStr(string(body), 300))
	}
	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("decode Anthropic response: %w", err)
	}
	var out strings.Builder
	for _, c := range parsed.Content {
		if c.Type == "text" {
			out.WriteString(c.Text)
		}
	}
	if out.Len() == 0 {
		return "", fmt.Errorf("empty content returned by Anthropic")
	}
	return out.String(), nil
}

func callGemini(ctx context.Context, client *http.Client, cfg ForgeConfig, apiKey string, messages []llmMessage) (string, error) {
	endpoint := resolveGeminiEndpoint(cfg.EffectiveBaseURL(), strings.TrimSpace(cfg.BaseURL) != "", cfg.EffectiveModel(), "generateContent", apiKey)
	var sysText string
	var contents []map[string]interface{}
	for _, m := range messages {
		if m.Role == "system" {
			sysText = m.Content
			continue
		}
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}
		contents = append(contents, map[string]interface{}{
			"role":  role,
			"parts": []map[string]string{{"text": m.Content}},
		})
	}
	reqBody := map[string]interface{}{
		"contents": contents,
		"generationConfig": map[string]interface{}{
			"temperature":      0.45,
			"responseMimeType": "application/json",
		},
	}
	if sysText != "" {
		reqBody["systemInstruction"] = map[string]interface{}{
			"parts": []map[string]string{{"text": sysText}},
		}
	}
	raw, _ := json.Marshal(reqBody)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", apiKey)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d from Gemini: %s", resp.StatusCode, truncateStr(string(body), 300))
	}
	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("decode Gemini response: %w", err)
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("empty candidates returned by Gemini")
	}
	return parsed.Candidates[0].Content.Parts[0].Text, nil
}

func extractJSONObject(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	// Strip optional ```json ... ``` fences.
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
		s = strings.TrimSpace(s)
	}
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start < 0 || end <= start {
		return "", fmt.Errorf("no JSON object braces found")
	}
	return s[start : end+1], nil
}

func parsePixelSize(raw string) (int, int) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "22x16":
		return 22, 16
	case "32x32":
		return 32, 32
	default:
		return 24, 24
	}
}

func truncateStr(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	return s[:max] + "..."
}
