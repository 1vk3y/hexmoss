package forge

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1vk3y/hexmoss/pkg/sprite"
)

// makeSynthetic4FrameSheetPNG generates a crisp 1x4 horizontal chibi sprite-sheet
// PNG on a pure white (#FFFFFF) background so tests exercise the REAL end-to-end
// image-API -> 4-frame alpha slicer -> saliency quantizer -> sandbox -> Ed25519 pipeline!
func makeSynthetic4FrameSheetPNG(t *testing.T) []byte {
	t.Helper()
	w, h := 256, 64
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	white := color.RGBA{255, 255, 255, 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, white)
		}
	}

	outline := color.RGBA{20, 26, 52, 255}
	body := color.RGBA{72, 165, 240, 255}
	belly := color.RGBA{225, 248, 250, 255}
	accent := color.RGBA{250, 200, 50, 255}
	eyeWhite := color.RGBA{255, 255, 255, 255}

	for f := 0; f < 4; f++ {
		cx := 32 + f*64
		cy := 34
		if f == 2 {
			cy = 30 // slight excited jump on frame 3
		}
		// Draw crisp chibi circle body with dark outline + eyes + accent
		for dy := -16; dy <= 16; dy++ {
			for dx := -14; dx <= 14; dx++ {
				distSq := dx*dx + dy*dy
				if distSq <= 14*14 {
					col := body
					if distSq >= 12*12 {
						col = outline
					} else if dy > 3 && dx > -7 && dx < 7 {
						col = belly
					}
					img.SetRGBA(cx+dx, cy+dy, col)
				}
			}
		}
		// Crisp eyes with white catchlights (frame 1 = closed smile!)
		if f == 1 {
			for dx := -7; dx <= -3; dx++ {
				img.SetRGBA(cx+dx, cy-3, outline)
			}
			for dx := 3; dx <= 7; dx++ {
				img.SetRGBA(cx+dx, cy-3, outline)
			}
		} else {
			for _, ex := range []int{-5, 5} {
				for dy := -5; dy <= -2; dy++ {
					for dx := -2; dx <= 2; dx++ {
						img.SetRGBA(cx+ex+dx, cy+dy, outline)
					}
				}
				img.SetRGBA(cx+ex-1, cy-4, eyeWhite)
			}
		}
		// Golden sparkle crest
		for dy := -18; dy <= -15; dy++ {
			for dx := -2; dx <= 2; dx++ {
				img.SetRGBA(cx+dx, cy+dy, accent)
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestForgeWithImagePipelineGeminiAndSaveSheet(t *testing.T) {
	sheetBytes := makeSynthetic4FrameSheetPNG(t)
	sheetB64 := base64.StdEncoding.EncodeToString(sheetBytes)

	var seenPath, seenKeyHeader, seenRawQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenKeyHeader = r.Header.Get("x-goog-api-key")
		seenRawQuery = r.URL.RawQuery
		resp := map[string]interface{}{
			"candidates": []map[string]interface{}{
				{
					"content": map[string]interface{}{
						"parts": []map[string]interface{}{
							{
								"inlineData": map[string]string{
									"mimeType": "image/png",
									"data":     sheetB64,
								},
							},
						},
					},
				},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	t.Setenv("TEST_GEMINI_IMG_KEY", "fake-gemini-key")
	tmp := t.TempDir()
	id, err := EnsureCreatorIdentity(filepath.Join(tmp, "creator.key"))
	if err != nil {
		t.Fatalf("EnsureCreatorIdentity: %v", err)
	}

	saveSheet := filepath.Join(tmp, "raw_sheet.png")
	cfg := ForgeConfig{
		Provider:             ProviderGemini,
		DefaultMode:          "image",
		ImageProvider:        ProviderGemini,
		ImageBaseURL:         srv.URL,
		ImageModel:           "gemini-2.5-flash-image",
		ImageAPIKeyEnv:       "TEST_GEMINI_IMG_KEY",
		ImageAPIKeyEnvOrigin: EndpointOriginKey(srv.URL),
		CreatorHandle:        "@testmaker",
		CreatorTag:           "PixelLab",
	}

	res, err := ForgeWithImagePipeline(context.Background(), ImageForgeOptions{
		Prompt:         "一只赛博霓虹机械独角仙",
		Slug:           "cyber_beetle",
		DisplayName:    "机甲独角仙 (CyberBeetle)",
		Element:        "cyber",
		Locomotion:     "walker",
		PixelWidth:     32,
		PixelHeight:    32,
		StripFrames:    4,
		SaveSheetPath:  saveSheet,
		DisableIPGuard: true,
		Config:         cfg,
		Identity:       id,
		HTTPClient:     srv.Client(),
	})
	if err != nil {
		t.Fatalf("ForgeWithImagePipeline(gemini): %v", err)
	}
	if !strings.Contains(seenPath, "/models/gemini-2.5-flash-image:generateContent") {
		t.Fatalf("unexpected gemini path: %q", seenPath)
	}
	if seenKeyHeader != "fake-gemini-key" || strings.Contains(seenRawQuery, "key=") {
		t.Fatalf("expected API key in x-goog-api-key header (never query string): header=%q query=%q", seenKeyHeader, seenRawQuery)
	}
	if res.Theme == nil || res.Theme.Name != "cyber_beetle" || res.Theme.Width != 32 || res.Theme.Height != 16 {
		t.Fatalf("unexpected forged theme: %+v", res.Theme)
	}
	if err := sprite.ValidateTheme(res.Theme); err != nil {
		t.Fatalf("forged theme failed sandbox ValidateTheme: %v", err)
	}
	if ok, err := VerifyThemeSignature(res.Theme); err != nil || !ok {
		t.Fatalf("VerifyThemeSignature failed: ok=%v err=%v", ok, err)
	}
	if res.Theme.Creator == nil || !strings.HasPrefix(res.Theme.Creator.ForgedWith, "image:gemini/") {
		t.Fatalf("unexpected ForgedWith metadata: %+v", res.Theme.Creator)
	}
	if _, err := os.Stat(saveSheet); err != nil {
		t.Fatalf("expected raw sheet saved at %s: %v", saveSheet, err)
	}
}

func TestGenerateSpriteSheetBytesOpenAIAndOpenRouterAndImagen(t *testing.T) {
	sheetBytes := makeSynthetic4FrameSheetPNG(t)
	sheetB64 := base64.StdEncoding.EncodeToString(sheetBytes)

	// 1. OpenAI images/generations returning b64_json
	oaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/images/generations") {
			t.Errorf("unexpected openai path: %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"data": []map[string]string{{"b64_json": sheetB64}},
		})
	}))
	defer oaSrv.Close()

	t.Setenv("TEST_OAI_IMG_KEY", "fake-oai-key")
	gotOA, extOA, err := GenerateSpriteSheetBytes(context.Background(), ForgeConfig{
		ImageProvider:        ProviderOpenAI,
		ImageBaseURL:         oaSrv.URL,
		ImageModel:           "gpt-image-1",
		ImageAPIKeyEnv:       "TEST_OAI_IMG_KEY",
		ImageAPIKeyEnvOrigin: EndpointOriginKey(oaSrv.URL),
	}, "pixel cyber crane", oaSrv.Client())
	if err != nil || !bytes.Equal(gotOA, sheetBytes) || extOA != ".png" {
		t.Fatalf("OpenAI image gen failed: len=%d ext=%q err=%v", len(gotOA), extOA, err)
	}

	// 2. OpenRouter chat/completions returning data URI in message.images
	orSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"choices": []map[string]interface{}{
				{
					"message": map[string]interface{}{
						"images": []map[string]interface{}{
							{"image_url": map[string]string{"url": "data:image/png;base64," + sheetB64}},
						},
					},
				},
			},
		})
	}))
	defer orSrv.Close()

	t.Setenv("TEST_OR_IMG_KEY", "fake-or-key")
	gotOR, extOR, err := GenerateSpriteSheetBytes(context.Background(), ForgeConfig{
		ImageProvider:        ProviderOpenRouter,
		ImageBaseURL:         orSrv.URL,
		ImageModel:           "google/gemini-2.5-flash-image",
		ImageAPIKeyEnv:       "TEST_OR_IMG_KEY",
		ImageAPIKeyEnvOrigin: EndpointOriginKey(orSrv.URL),
	}, "pixel jellyfish", orSrv.Client())
	if err != nil || !bytes.Equal(gotOR, sheetBytes) || extOR != ".png" {
		t.Fatalf("OpenRouter image gen failed: len=%d ext=%q err=%v", len(gotOR), extOR, err)
	}

	// 3. Gemini Imagen :predict endpoint
	imSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ":predict") {
			t.Errorf("expected :predict path, got %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{
			"predictions": []map[string]string{
				{"bytesBase64Encoded": sheetB64, "mimeType": "image/png"},
			},
		})
	}))
	defer imSrv.Close()

	t.Setenv("TEST_IMAGEN_KEY", "fake-imagen-key")
	gotIM, extIM, err := GenerateSpriteSheetBytes(context.Background(), ForgeConfig{
		ImageProvider:        ProviderGemini,
		ImageBaseURL:         imSrv.URL,
		ImageModel:           "imagen-3.0-generate-002",
		ImageAPIKeyEnv:       "TEST_IMAGEN_KEY",
		ImageAPIKeyEnvOrigin: EndpointOriginKey(imSrv.URL),
	}, "pixel dragon", imSrv.Client())
	if err != nil || !bytes.Equal(gotIM, sheetBytes) || extIM != ".png" {
		t.Fatalf("Gemini Imagen predict failed: len=%d ext=%q err=%v", len(gotIM), extIM, err)
	}
}

func TestVertexExpressAutoRoutingAndPACProxyParsing(t *testing.T) {
	// 1. AQ.* keys try Gemini Developer API first (new AI Studio AQ.* keys), then fall back to Vertex Express Mode
	epsAQ := resolveGeminiEndpoints("https://generativelanguage.googleapis.com/v1beta", false, "gemini-2.5-flash-image", "generateContent", "AQ.exampleKey")
	if len(epsAQ) != 2 ||
		epsAQ[0] != "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash-image:generateContent" ||
		epsAQ[1] != "https://aiplatform.googleapis.com/v1/publishers/google/models/gemini-2.5-flash-image:generateContent" {
		t.Fatalf("unexpected AQ.* endpoints: %v", epsAQ)
	}
	for _, ep := range epsAQ {
		if strings.Contains(ep, "AQ.") || strings.Contains(ep, "key=") {
			t.Fatalf("endpoint must never expose API key: %q", ep)
		}
	}

	// 2. Standard AI Studio keys use Gemini Dev API only
	epsDev := resolveGeminiEndpoints("https://generativelanguage.googleapis.com/v1beta", false, "gemini-2.5-flash-image", "generateContent", "AIzaFakeKey")
	if len(epsDev) != 1 || epsDev[0] != "https://generativelanguage.googleapis.com/v1beta/models/gemini-2.5-flash-image:generateContent" {
		t.Fatalf("expected Gemini Dev API endpoint, got %v", epsDev)
	}

	// 3. PAC directive parsing (SOCKS5 and HTTP PROXY)
	uSocks, ok := ParsePACProxyDirective(`var proxy = "SOCKS5 127.0.0.1:1086; SOCKS 127.0.0.1:1086; DIRECT;";`)
	if !ok || uSocks.String() != "socks5://127.0.0.1:1086" {
		t.Fatalf("ParsePACProxyDirective(SOCKS5) = (%v, %v), want socks5://127.0.0.1:1086", uSocks, ok)
	}
	uHTTP, ok := ParsePACProxyDirective(`function FindProxyForURL(){ return "PROXY 127.0.0.1:7890; DIRECT"; }`)
	if !ok || uHTTP.String() != "http://127.0.0.1:7890" {
		t.Fatalf("ParsePACProxyDirective(HTTP) = (%v, %v), want http://127.0.0.1:7890", uHTTP, ok)
	}
}

func TestForgeWithImagePipeline3StagesConcurrentAndChineseSlug(t *testing.T) {
	sheetBytes := makeSynthetic4FrameSheetPNG(t)
	sheetB64 := base64.StdEncoding.EncodeToString(sheetBytes)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	}))
	defer srv.Close()

	t.Setenv("TEST_3STAGE_KEY", "fake-key")
	tmp := t.TempDir()
	id, _ := EnsureCreatorIdentity(filepath.Join(tmp, "creator.key"))

	res, err := ForgeWithImagePipeline(context.Background(), ImageForgeOptions{
		Prompt:      "一只蓝色水系小乌龟，背着水晶龟壳",
		Element:     "aqua",
		Locomotion:  "swimmer",
		PixelWidth:  32,
		PixelHeight: 32,
		StripFrames: 4,
		Stages:      3,
		Config: ForgeConfig{
			ImageProvider:        ProviderGemini,
			ImageBaseURL:         srv.URL,
			ImageModel:           "gemini-2.5-flash-image",
			ImageAPIKeyEnv:       "TEST_3STAGE_KEY",
			ImageAPIKeyEnvOrigin: EndpointOriginKey(srv.URL),
		},
		Identity:   id,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("3-stage concurrent forge failed: %v", err)
	}
	if res.Theme.StageCount() != 3 {
		t.Fatalf("expected 3 evolution stages, got %d", res.Theme.StageCount())
	}
	if res.Theme.Name == "forged_creature" || !strings.HasPrefix(res.Theme.Name, "aqua_") {
		t.Fatalf("expected derived aqua_xxxx slug for Chinese prompt, got %q", res.Theme.Name)
	}
	if err := SaveThemePack(filepath.Join(tmp, res.Theme.Name+".json"), res.Theme); err != nil {
		t.Fatalf("SaveThemePack for 3-stage pack failed: %v", err)
	}
}

func TestNanoBanana3TransparentBackgroundAnd503Fallback(t *testing.T) {
	sheetBytes := makeSynthetic4FrameSheetPNG(t)
	sheetB64 := base64.StdEncoding.EncodeToString(sheetBytes)

	var nb3SawTransparentBG bool
	var fallbackSawWhitePrompt bool
	var sawFallbackModel bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyRaw, _ := io.ReadAll(r.Body)
		bodyStr := string(bodyRaw)
		w.Header().Set("Content-Type", "application/json")

		// 1. Primary Nano Banana 3 must request native transparent background,
		// then simulate a 503 capacity spike to verify seamless failover.
		if strings.Contains(r.URL.Path, "gemini-nano-banana-3") {
			if strings.Contains(bodyStr, `"background":"transparent"`) && strings.Contains(bodyStr, "transparent RGBA") {
				nb3SawTransparentBG = true
			}
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":503,"status":"UNAVAILABLE","message":"No capacity available for model gemini-nano-banana-3"}}`))
			return
		}
		// 2. Fallback model gemini-3.1-flash-image must automatically switch back to
		// pure white background prompt (no unsupported background field) and succeed!
		if strings.Contains(r.URL.Path, "gemini-3.1-flash-image") {
			sawFallbackModel = true
			if !strings.Contains(bodyStr, `"background"`) && strings.Contains(bodyStr, "#FFFFFF") {
				fallbackSawWhitePrompt = true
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
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	t.Setenv("TEST_NB3_KEY", "fake-nb3-key")
	tmp := t.TempDir()
	id, _ := EnsureCreatorIdentity(filepath.Join(tmp, "creator.key"))

	res, err := ForgeWithImagePipeline(context.Background(), ImageForgeOptions{
		Prompt:         "一只雪白赛博小狐狸",
		Slug:           "snow_fox",
		DisplayName:    "雪狐 (SnowFox)",
		Element:        "light",
		Locomotion:     "walker",
		PixelWidth:     32,
		PixelHeight:    32,
		StripFrames:    4,
		Stages:         1,
		DisableIPGuard: true,
		Config: ForgeConfig{
			ImageProvider:        ProviderGemini,
			ImageBaseURL:         srv.URL,
			ImageModel:           "gemini-nano-banana-3",
			ImageAPIKeyEnv:       "TEST_NB3_KEY",
			ImageAPIKeyEnvOrigin: EndpointOriginKey(srv.URL),
		},
		Identity:   id,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("ForgeWithImagePipeline(nb3 fallback): %v", err)
	}
	if !nb3SawTransparentBG {
		t.Fatalf("expected gemini-nano-banana-3 request to set imageConfig.background=transparent + transparent prompt")
	}
	if !sawFallbackModel || !fallbackSawWhitePrompt {
		t.Fatalf("expected 503 failover to gemini-3.1-flash-image with white-BG prompt: fallback=%v whitePrompt=%v", sawFallbackModel, fallbackSawWhitePrompt)
	}
	if res.Theme.Creator == nil || res.Theme.Creator.ForgedWith != "image:gemini/gemini-3.1-flash-image" {
		t.Fatalf("expected ForgedWith to record actual fallback model, got %+v", res.Theme.Creator)
	}
}
