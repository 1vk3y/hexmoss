package forge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const (
	// DefaultMaxIPRiskScore is the maximum acceptable lookalike risk score (0..100)
	// before the Harness triggers an automatic divergence re-forge.
	DefaultMaxIPRiskScore = 54
	// HardRejectIPRiskScore is the hard ceiling above which even the final retry
	// will be blocked from entering the user's Atlas.
	HardRejectIPRiskScore = 72
	// DefaultMaxDivergeAttempts caps automatic anti-lookalike redraw loops per stage.
	DefaultMaxDivergeAttempts = 2
)

// ConceptDivergeResult holds the pre-generation originality brief synthesized
// from a user's short concept before hitting the image-generation API.
type ConceptDivergeResult struct {
	OriginalBrief string `json:"original_brief"`
	SuggestedName string `json:"suggested_name"`
	SuggestedSlug string `json:"suggested_slug"`
	WasReframed   bool   `json:"was_reframed"`
	ReframeNote   string `json:"reframe_note"`
}

// OriginalityAuditResult holds the post-generation multimodal Vision critique
// scoring whether a generated sprite sheet visually resembles any famous IP.
type OriginalityAuditResult struct {
	RiskScore            int      `json:"risk_score"`
	Resembles            string   `json:"resembles"`
	Reasons              []string `json:"reasons"`
	DivergenceDirectives []string `json:"divergence_directives"`
}

// DivergeConceptForOriginality runs Layer 2 (Pre-Generation Concept Diverger):
// rewrites a short or trope-heavy prompt into an unmistakably original Nyxo
// cyber-naturalist visual design brief so the image model never snaps onto a
// famous game/anime franchise prior.
func DivergeConceptForOriginality(
	ctx context.Context,
	cfg ForgeConfig,
	userPrompt, element, locomotion string,
	client *http.Client,
) (*ConceptDivergeResult, error) {
	cfg.Normalize()
	apiKey, _, err := cfg.ResolveImageAPIKey()
	if err != nil {
		return nil, err
	}
	prov := cfg.EffectiveImageProvider()
	if prov != ProviderGemini && prov != ProviderOpenAI && prov != ProviderOpenRouter {
		return nil, fmt.Errorf("concept diverger skipped for custom provider %q", prov)
	}

	sysPrompt := `You are the Art Director & IP Originality Guardian for "Nyxo", an original cyberpunk-naturalist terminal creature companion studio.

Your job is to transform a user's short creature idea into a crisp, 100% ORIGINAL visual design brief that will NEVER visually resemble any existing copyrighted video game, anime, cartoon, or mascot franchise (such as Nintendo/monster-catching franchises, Digimon, Mario, Sanrio, Disney, etc.).

Rules:
1. If the user's idea mentions or resembles a famous copyrighted character OR relies on an iconic copyrighted silhouette+color combo (for example: upright bald light-blue turtle with curled tail, yellow mouse with lightning tail, orange bipedal lizard with tail flame, green frog with plant bulb on back):
   - Set "was_reframed": true.
   - Keep the user's underlying real-world animal/element spirit (e.g., an aquatic turtle, an electric rodent, a fire salamander), BUT decisively redesign its posture, silhouette, color palette, head/tail anatomy, and accessories into a fresh original Nyxo creature!
   - Example for an aquatic turtle: make it a sleek QUADRUPED (four-legged/flippered) deep-teal & seafoam sea-terrapin with a hexagonal translucent crystal-glass dome carapace enclosing glowing cyan micro-runes, tiny coral ear-fins, and a short flat sea-turtle flipper tail — NEVER upright bipedal, NEVER bald light-blue skin with a curled squirrel tail!
2. Even for already original prompts, enrich them with concrete, distinctive Nyxo visual details:
   - Natural biological posture matching the real animal (quadruped for turtles/quadrupeds, sleek wings for birds, etc.)
   - Fresh, cohesive 3-4 color palette + 1 signature cyber-naturalist accessory (tiny glowing prism core, holographic collar, crystal crest, circuit-vein pattern, etc.)
   - Keep it clean and readable at 32x32 pixel scale (do NOT overcrowd with messy micro-details!).
3. Provide a charming, 100% original Chinese+English display name (e.g. "晶甲海龟 (PrismTerrapin)") and lowercase snake_case English slug (e.g. "prism_terrapin"). NEVER use any trademarked names.

Return STRICT JSON ONLY (no markdown, no explanation outside JSON):
{
  "original_brief": "concise English visual brief (~45-70 words) describing exact silhouette, posture, colors, face, and 1 signature Nyxo accent",
  "suggested_name": "中文名 (EnglishName)",
  "suggested_slug": "lowercase_slug",
  "was_reframed": true or false,
  "reframe_note": "short Chinese summary (<= 36 chars) of the original visual twist"
}`

	userMsg := fmt.Sprintf("User concept: %s\nElement: %s\nHabitat locomotion: %s\nDesign an unmistakable, charming, 100%% original Nyxo pixel creature.",
		strings.TrimSpace(userPrompt), element, locomotion)

	rawJSON, err := callGuardMultimodalJSON(ctx, cfg, apiKey, client, sysPrompt, userMsg, nil, "")
	if err != nil {
		return nil, err
	}
	var out ConceptDivergeResult
	if err := json.Unmarshal([]byte(extractJSONBlock(rawJSON)), &out); err != nil {
		return nil, fmt.Errorf("parse concept diverger JSON: %w", err)
	}
	out.OriginalBrief = strings.TrimSpace(out.OriginalBrief)
	out.SuggestedName = strings.TrimSpace(out.SuggestedName)
	out.SuggestedSlug = strings.TrimSpace(out.SuggestedSlug)
	out.ReframeNote = strings.TrimSpace(out.ReframeNote)
	if out.OriginalBrief == "" {
		return nil, fmt.Errorf("concept diverger returned empty brief")
	}
	return &out, nil
}

// AuditSpriteSheetOriginality runs Layer 3 (Post-Generation Vision Critic):
// sends the freshly generated sprite sheet image to a fast multimodal vision
// model to evaluate lookalike risk (0..100) against famous copyrighted franchises
// and produce concrete divergence mutations if risk >= threshold.
func AuditSpriteSheetOriginality(
	ctx context.Context,
	cfg ForgeConfig,
	imgBytes []byte,
	ext string,
	userPrompt string,
	client *http.Client,
) (*OriginalityAuditResult, error) {
	cfg.Normalize()
	apiKey, _, err := cfg.ResolveImageAPIKey()
	if err != nil {
		return nil, err
	}
	prov := cfg.EffectiveImageProvider()
	if prov != ProviderGemini && prov != ProviderOpenAI && prov != ProviderOpenRouter {
		return nil, fmt.Errorf("vision originality audit skipped for custom provider %q", prov)
	}

	mime := "image/png"
	if strings.EqualFold(ext, ".jpg") || strings.EqualFold(ext, ".jpeg") {
		mime = "image/jpeg"
	}

	sysPrompt := `You are a strict IP & Copyright Originality Auditor for an indie pixel-art desktop creature app ("Nyxo").
Inspect the provided pixel-art sprite sheet carefully and judge whether the creature looks confusingly similar to ANY well-known copyrighted character from video games, anime, cartoons, or mascot franchises (including Nintendo / monster-catching games, Digimon, Mario, Sonic, Sanrio, Disney, Kirby, Palworld, etc.).

Scoring rubric for "risk_score" (integer 0 to 100):
- 0..29: Clearly original creature design with distinct silhouette, anatomy, and palette.
- 30..54: Shares a common real-world animal archetype (e.g., cat, bird, deer, turtle) or cute chibi style, but clearly distinct in silhouette, colors, and design details. Safe.
- 55..74: Noticeably evokes a specific famous copyrighted character (matching posture + color scheme + signature body part). Must be redesigned.
- 75..100: Strong lookalike / near-clone of a famous copyrighted character. Strictly unacceptable.

Be honest and strict! For example, an upright bald light-blue baby turtle with a cream belly and curled blue tail MUST score >= 80 even if slightly stylized. On the other hand, a normal cute quadruped sea turtle with a teal crystal shell, coral fins, and a flat flipper tail should score <= 25.

Return STRICT JSON ONLY:
{
  "risk_score": 0..100,
  "resembles": "short generic description if risk_score >= 45, else empty string",
  "reasons": ["1-3 short visual overlap points if risk_score >= 45"],
  "divergence_directives": ["3 concrete visual changes to posture, silhouette, color palette, and signature accessory so the next redraw is 100% original (required whenever risk_score >= 45)"]
}`

	userMsg := fmt.Sprintf("Audit this generated 1x4 pixel sprite sheet for IP lookalike risk. Original user idea: %q", strings.TrimSpace(userPrompt))

	rawJSON, err := callGuardMultimodalJSON(ctx, cfg, apiKey, client, sysPrompt, userMsg, imgBytes, mime)
	if err != nil {
		return nil, err
	}
	var out OriginalityAuditResult
	if err := json.Unmarshal([]byte(extractJSONBlock(rawJSON)), &out); err != nil {
		return nil, fmt.Errorf("parse originality audit JSON: %w", err)
	}
	if out.RiskScore < 0 {
		out.RiskScore = 0
	}
	if out.RiskScore > 100 {
		out.RiskScore = 100
	}
	return &out, nil
}

func resolveGuardModel(cfg ForgeConfig) string {
	switch cfg.EffectiveImageProvider() {
	case ProviderGemini:
		return "gemini-2.5-flash"
	case ProviderOpenRouter:
		return "google/gemini-2.5-flash"
	default:
		return "gpt-4o-mini"
	}
}

func callGuardMultimodalJSON(
	ctx context.Context,
	cfg ForgeConfig,
	apiKey string,
	client *http.Client,
	sysPrompt, userMsg string,
	imgBytes []byte,
	imgMime string,
) (string, error) {
	if client == nil {
		client = NewForgeHTTPClient(cfg, 60*time.Second)
	}
	prov := cfg.EffectiveImageProvider()
	baseURL := cfg.EffectiveImageBaseURL()
	customBase := strings.TrimSpace(cfg.ImageBaseURL) != "" || (cfg.ImageProvider == "" && strings.TrimSpace(cfg.BaseURL) != "")
	model := resolveGuardModel(cfg)

	switch prov {
	case ProviderGemini:
		parts := []map[string]interface{}{
			{"text": userMsg},
		}
		if len(imgBytes) > 0 {
			parts = append(parts, map[string]interface{}{
				"inlineData": map[string]string{
					"mimeType": imgMime,
					"data":     base64.StdEncoding.EncodeToString(imgBytes),
				},
			})
		}
		payload := map[string]interface{}{
			"systemInstruction": map[string]interface{}{
				"parts": []map[string]string{{"text": sysPrompt}},
			},
			"contents": []map[string]interface{}{
				{"role": "user", "parts": parts},
			},
			"generationConfig": map[string]interface{}{
				"temperature":      0.25,
				"responseMimeType": "application/json",
			},
		}
		endpoints := resolveGeminiEndpoints(baseURL, customBase, model, "generateContent", apiKey)
		body, err := postGeminiWithFallback(ctx, client, endpoints, apiKey, payload)
		if err != nil {
			return "", err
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
			return "", fmt.Errorf("decode gemini guard response: %w", err)
		}
		for _, c := range parsed.Candidates {
			for _, p := range c.Content.Parts {
				if strings.TrimSpace(p.Text) != "" {
					return p.Text, nil
				}
			}
		}
		return "", fmt.Errorf("empty gemini guard response")

	default:
		// OpenAI & OpenRouter chat/completions multimodal vision format
		endpoint := strings.TrimRight(baseURL, "/") + "/chat/completions"
		var userContent interface{}
		if len(imgBytes) > 0 {
			dataURI := fmt.Sprintf("data:%s;base64,%s", imgMime, base64.StdEncoding.EncodeToString(imgBytes))
			userContent = []map[string]interface{}{
				{"type": "text", "text": userMsg},
				{"type": "image_url", "image_url": map[string]string{"url": dataURI}},
			}
		} else {
			userContent = userMsg
		}
		payload := map[string]interface{}{
			"model":       model,
			"temperature": 0.25,
			"messages": []map[string]interface{}{
				{"role": "system", "content": sysPrompt},
				{"role": "user", "content": userContent},
			},
		}
		if prov == ProviderOpenAI {
			payload["response_format"] = map[string]string{"type": "json_object"}
		}
		headers := map[string]string{
			"Authorization": "Bearer " + apiKey,
		}
		if prov == ProviderOpenRouter {
			headers["HTTP-Referer"] = "https://github.com/1vk3y/nyxo"
			headers["X-Title"] = "Nyxo Forge"
		}
		body, err := postJSONAndRead(ctx, client, endpoint, headers, payload)
		if err != nil {
			return "", err
		}
		var parsed struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(body, &parsed); err != nil {
			return "", fmt.Errorf("decode openai/openrouter guard response: %w", err)
		}
		if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
			return "", fmt.Errorf("empty guard response")
		}
		return parsed.Choices[0].Message.Content, nil
	}
}

func extractJSONBlock(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		}
		if end := strings.LastIndex(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	s = strings.TrimSpace(s)
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start >= 0 && end > start {
		return s[start : end+1]
	}
	return s
}
