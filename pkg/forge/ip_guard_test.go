package forge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBuildChibiSpriteSheetPromptNoFranchiseTriggers(t *testing.T) {
	p := strings.ToLower(BuildChibiSpriteSheetPrompt("一只水系小乌龟", "aqua", "swimmer", 1, 1, 4))
	forbidden := []string{"monster-tamer", "gba", "pokemon", "pokémon", "nintendo", "squirtle", "pikachu"}
	for _, word := range forbidden {
		if strings.Contains(p, word) {
			t.Fatalf("sprite prompt must not contain franchise trigger %q", word)
		}
	}
}

func TestIPGuardAutoDivergeRetryLoop(t *testing.T) {
	sheetBytes := makeSynthetic4FrameSheetPNG(t)
	sheetB64 := base64.StdEncoding.EncodeToString(sheetBytes)

	var imgCalls int32
	var auditCalls int32
	var secondImgPrompt string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyRaw, _ := io.ReadAll(r.Body)
		bodyStr := string(bodyRaw)
		w.Header().Set("Content-Type", "application/json")

		// 1. Image generation call (gemini-2.5-flash-image)
		if strings.Contains(r.URL.Path, "gemini-2.5-flash-image") {
			n := atomic.AddInt32(&imgCalls, 1)
			if n == 2 {
				secondImgPrompt = bodyStr
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"candidates": []map[string]interface{}{
					{
						"content": map[string]interface{}{
							"parts": []map[string]interface{}{
								{"inlineData": map[string]string{"mimeType": "image/png", "data": sheetB64}},
							},
						},
					},
				},
			})
			return
		}

		// 2. Vision Originality Audit call (contains inlineData image!)
		if strings.Contains(bodyStr, `"inlineData"`) {
			n := atomic.AddInt32(&auditCalls, 1)
			var auditResp OriginalityAuditResult
			if n == 1 {
				auditResp = OriginalityAuditResult{
					RiskScore: 86,
					Resembles: "famous upright light-blue water turtle mascot",
					Reasons:   []string{"upright bipedal light-blue turtle with curled tail"},
					DivergenceDirectives: []string{
						"Switch to sleek quadruped sea-terrapin posture",
						"Use deep ocean-teal skin with hexagonal translucent crystal carapace",
						"Remove curled tail and add short translucent flipper tail",
					},
				}
			} else {
				auditResp = OriginalityAuditResult{
					RiskScore: 14,
				}
			}
			respBytes, _ := json.Marshal(auditResp)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"candidates": []map[string]interface{}{
					{"content": map[string]interface{}{"parts": []map[string]string{{"text": string(respBytes)}}}},
				},
			})
			return
		}

		// 3. Layer 2 Concept Diverger call (text-only JSON brief)
		divResp := ConceptDivergeResult{
			OriginalBrief: "Sleek quadruped deep-teal crystal-shell baby sea terrapin with coral ear-fins and flat flipper tail",
			SuggestedName: "晶甲海龟 (PrismTerrapin)",
			SuggestedSlug: "prism_terrapin",
			WasReframed:   true,
			ReframeNote:   "重构为四足透明晶壳海龟造型",
		}
		divBytes, _ := json.Marshal(divResp)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"candidates": []map[string]interface{}{
				{"content": map[string]interface{}{"parts": []map[string]string{{"text": string(divBytes)}}}},
			},
		})
	}))
	defer srv.Close()

	t.Setenv("TEST_IPGUARD_KEY", "fake-key")
	tmp := t.TempDir()
	id, _ := EnsureCreatorIdentity(filepath.Join(tmp, "creator.key"))

	res, err := ForgeWithImagePipeline(context.Background(), ImageForgeOptions{
		Prompt:      "水系小乌龟",
		Element:     "aqua",
		Locomotion:  "swimmer",
		PixelWidth:  32,
		PixelHeight: 32,
		StripFrames: 4,
		Stages:      1,
		Config: ForgeConfig{
			ImageProvider:        ProviderGemini,
			ImageBaseURL:         srv.URL,
			ImageModel:           "gemini-2.5-flash-image",
			ImageAPIKeyEnv:       "TEST_IPGUARD_KEY",
			ImageAPIKeyEnvOrigin: EndpointOriginKey(srv.URL),
		},
		Identity:   id,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("ForgeWithImagePipeline with IP guard failed: %v", err)
	}
	if atomic.LoadInt32(&imgCalls) != 2 || atomic.LoadInt32(&auditCalls) != 2 {
		t.Fatalf("expected 2 image calls + 2 audit calls (1 auto-diverge retry), got img=%d audit=%d", imgCalls, auditCalls)
	}
	if !strings.Contains(secondImgPrompt, "MANDATORY ORIGINALITY REDESIGN DIRECTIVES") ||
		!strings.Contains(secondImgPrompt, "quadruped sea-terrapin posture") {
		t.Fatalf("expected 2nd image prompt to inject vision divergence directives, got: %s", secondImgPrompt)
	}
	if res.Theme.Name != "prism_terrapin" || res.Theme.DisplayName != "晶甲海龟 (PrismTerrapin)" {
		t.Fatalf("expected reframed slug/name, got %q / %q", res.Theme.Name, res.Theme.DisplayName)
	}
}

func TestIPGuardHardRejectStubbornClone(t *testing.T) {
	sheetBytes := makeSynthetic4FrameSheetPNG(t)
	sheetB64 := base64.StdEncoding.EncodeToString(sheetBytes)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyRaw, _ := io.ReadAll(r.Body)
		bodyStr := string(bodyRaw)
		w.Header().Set("Content-Type", "application/json")

		if strings.Contains(r.URL.Path, "gemini-2.5-flash-image") {
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"candidates": []map[string]interface{}{
					{"content": map[string]interface{}{"parts": []map[string]interface{}{
						{"inlineData": map[string]string{"mimeType": "image/png", "data": sheetB64}},
					}}},
				},
			})
			return
		}
		if strings.Contains(bodyStr, `"inlineData"`) {
			auditResp := OriginalityAuditResult{
				RiskScore:            88,
				Resembles:            "famous yellow electric rodent mascot",
				DivergenceDirectives: []string{"Redesign completely"},
			}
			b, _ := json.Marshal(auditResp)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"candidates": []map[string]interface{}{
					{"content": map[string]interface{}{"parts": []map[string]string{{"text": string(b)}}}},
				},
			})
			return
		}
		divResp := ConceptDivergeResult{
			OriginalBrief: "Original cyber electric jerboa",
			SuggestedName: "电跃跳鼠",
			SuggestedSlug: "volt_jerboa",
			WasReframed:   true,
		}
		b, _ := json.Marshal(divResp)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"candidates": []map[string]interface{}{
				{"content": map[string]interface{}{"parts": []map[string]string{{"text": string(b)}}}},
			},
		})
	}))
	defer srv.Close()

	t.Setenv("TEST_IPGUARD_REJECT_KEY", "fake-key")
	tmp := t.TempDir()
	id, _ := EnsureCreatorIdentity(filepath.Join(tmp, "creator.key"))

	_, err := ForgeWithImagePipeline(context.Background(), ImageForgeOptions{
		Prompt:      "电老鼠",
		Element:     "volt",
		Locomotion:  "walker",
		PixelWidth:  32,
		PixelHeight: 32,
		StripFrames: 4,
		Stages:      1,
		Config: ForgeConfig{
			ImageProvider:        ProviderGemini,
			ImageBaseURL:         srv.URL,
			ImageModel:           "gemini-2.5-flash-image",
			ImageAPIKeyEnv:       "TEST_IPGUARD_REJECT_KEY",
			ImageAPIKeyEnvOrigin: EndpointOriginKey(srv.URL),
		},
		Identity:   id,
		HTTPClient: srv.Client(),
	})
	if err == nil || !strings.Contains(err.Error(), "原创度审计未通过") {
		t.Fatalf("expected hard rejection on stubborn 88/100 clone, got err=%v", err)
	}
}

func TestIPGuardModel404FallbackAndMultiStageBlueprints(t *testing.T) {
	sheetBytes := makeSynthetic4FrameSheetPNG(t)
	sheetB64 := base64.StdEncoding.EncodeToString(sheetBytes)

	var saw404Fallback int32
	var seenStagePrompts int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyRaw, _ := io.ReadAll(r.Body)
		bodyStr := string(bodyRaw)
		w.Header().Set("Content-Type", "application/json")

		// Simulate primary guard model 404 sunset -> must seamlessly fall back to next candidate model!
		if strings.Contains(r.URL.Path, "gemini-3.5-flash-lite") {
			atomic.AddInt32(&saw404Fallback, 1)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":404,"message":"model no longer available"}}`))
			return
		}
		if strings.Contains(r.URL.Path, "gemini-2.5-flash-image") {
			if strings.Contains(bodyStr, "STAGE_ONE_BRIEF") || strings.Contains(bodyStr, "STAGE_TWO_BRIEF") || strings.Contains(bodyStr, "STAGE_THREE_BRIEF") {
				atomic.AddInt32(&seenStagePrompts, 1)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"candidates": []map[string]interface{}{
					{"content": map[string]interface{}{"parts": []map[string]interface{}{
						{"inlineData": map[string]string{"mimeType": "image/png", "data": sheetB64}},
					}}},
				},
			})
			return
		}
		if strings.Contains(bodyStr, `"inlineData"`) {
			b, _ := json.Marshal(OriginalityAuditResult{RiskScore: 12})
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"candidates": []map[string]interface{}{
					{"content": map[string]interface{}{"parts": []map[string]string{{"text": string(b)}}}},
				},
			})
			return
		}
		divResp := ConceptDivergeResult{
			OriginalBrief: "STAGE_ONE_BRIEF",
			SuggestedName: "霓电跳鼠 (ArcJerboa)",
			SuggestedSlug: "arc_jerboa",
			WasReframed:   true,
			ReframeNote:   "重构为青蓝双耳赛博跳鼠三阶演化",
			StageBriefs: []StageBlueprint{
				{Stage: 1, NameZH: "电跳芽", NameEN: "Sparkhop", Brief: "STAGE_ONE_BRIEF"},
				{Stage: 2, NameZH: "弧影跳", NameEN: "Arcjerb", Brief: "STAGE_TWO_BRIEF"},
				{Stage: 3, NameZH: "雷穹跃", NameEN: "Voltstride", Brief: "STAGE_THREE_BRIEF"},
			},
		}
		b, _ := json.Marshal(divResp)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"candidates": []map[string]interface{}{
				{"content": map[string]interface{}{"parts": []map[string]string{{"text": string(b)}}}},
			},
		})
	}))
	defer srv.Close()

	t.Setenv("TEST_IPGUARD_FALLBACK_KEY", "fake-key")
	tmp := t.TempDir()
	id, _ := EnsureCreatorIdentity(filepath.Join(tmp, "creator.key"))

	res, err := ForgeWithImagePipeline(context.Background(), ImageForgeOptions{
		Prompt:      "黄色电老鼠",
		Element:     "volt",
		Locomotion:  "walker",
		PixelWidth:  32,
		PixelHeight: 32,
		StripFrames: 4,
		Stages:      3,
		Config: ForgeConfig{
			ImageProvider:        ProviderGemini,
			ImageBaseURL:         srv.URL,
			ImageModel:           "gemini-2.5-flash-image",
			ImageAPIKeyEnv:       "TEST_IPGUARD_FALLBACK_KEY",
			ImageAPIKeyEnvOrigin: EndpointOriginKey(srv.URL),
		},
		Identity:   id,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("ForgeWithImagePipeline 3-stage fallback failed: %v", err)
	}
	if atomic.LoadInt32(&saw404Fallback) < 4 {
		t.Fatalf("expected 404 fallback across diverger + 3 vision audits, got %d", saw404Fallback)
	}
	if atomic.LoadInt32(&seenStagePrompts) != 3 {
		t.Fatalf("expected all 3 stages to receive stage-specific briefs, got %d", seenStagePrompts)
	}
	if len(res.Theme.Evolutions) != 3 ||
		res.Theme.Evolutions[0].Title != "电跳芽" ||
		res.Theme.Evolutions[1].Title != "弧影跳" ||
		res.Theme.Evolutions[2].Title != "雷穹跃" {
		t.Fatalf("unexpected 3-stage bilingual titles: %+v", res.Theme.Evolutions)
	}
}
