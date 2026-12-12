package forge

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIdentitySignVerifyAndPNGImport32x32(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "creator_ed25519.key")
	id, err := EnsureCreatorIdentity(keyPath)
	if err != nil {
		t.Fatalf("EnsureCreatorIdentity: %v", err)
	}
	// Reloading must yield the exact same key fingerprint.
	id2, err := EnsureCreatorIdentity(keyPath)
	if err != nil || id2.PubKeyShort != id.PubKeyShort {
		t.Fatalf("reloaded identity mismatch: %v vs %v (%v)", id2, id, err)
	}

	// Synthesize a distinct winged cyber-origami crane PNG on a solid white background
	// (testing corner flood-fill bg removal + crisp 32x32 pixelization + quantization).
	imgPath := filepath.Join(dir, "crane.png")
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	bg := color.NRGBA{250, 250, 250, 255}
	outline := color.NRGBA{20, 28, 44, 255}
	wingCyan := color.NRGBA{64, 224, 198, 255}
	goldEye := color.NRGBA{255, 210, 90, 255}
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}
	// Draw triangular folded wings + body + interior white eye (must NOT be erased by edge flood fill!).
	for y := 12; y < 52; y++ {
		for x := 10; x < 54; x++ {
			dx := x - 32
			dy := y - 34
			if dx*dx/4+dy*dy < 180 || (y >= 16 && y <= 34 && (x <= 24 || x >= 40) && (x+y)%2 == 0) {
				if (x-32)*(x-32)+(y-30)*(y-30) < 12 {
					img.SetNRGBA(x, y, goldEye)
				} else if y == 12 || y == 51 || x == 10 || x == 53 {
					img.SetNRGBA(x, y, outline)
				} else {
					img.SetNRGBA(x, y, wingCyan)
				}
			}
		}
	}
	// Crisp dark outline ring
	for x := 18; x < 46; x++ {
		img.SetNRGBA(x, 22, outline)
		img.SetNRGBA(x, 46, outline)
	}

	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatalf("create test png: %v", err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("encode test png: %v", err)
	}
	_ = f.Close()

	theme, err := ImportFromPNG(PNGImportOptions{
		Slug:          "cyber_crane",
		DisplayName:   "霓虹纸鹤 (CyberCrane)",
		Element:       "cyber",
		Locomotion:    "flier",
		PixelWidth:    32,
		PixelHeight:   32,
		Stages:        []PNGImportStageInput{{Stage: 1, ImagePath: imgPath, Name: "CyberCrane", Title: "霓虹纸鹤"}},
		Identity:      id,
		CreatorHandle: "1vk3y",
		CreatorTag:    "FounderForge",
	})
	if err != nil {
		t.Fatalf("ImportFromPNG(32x32): %v", err)
	}
	if theme.Width != 32 || theme.Height != 16 {
		t.Fatalf("unexpected theme dimensions %dx%d (want 32x16 cells = 32x32 px)", theme.Width, theme.Height)
	}
	if theme.Creator == nil || theme.Creator.Handle != "@1vk3y" || theme.Creator.Tag != "FounderForge" {
		t.Fatalf("unexpected creator metadata: %+v", theme.Creator)
	}
	verified, err := VerifyThemeSignature(theme)
	if err != nil || !verified {
		t.Fatalf("VerifyThemeSignature failed: verified=%v err=%v", verified, err)
	}

	// Register pack + export & sync local Community Egg Pool round-trip!
	packsDir := filepath.Join(dir, "packs")
	outPack := filepath.Join(dir, "cyber_crane.json")
	if err := SaveThemePack(outPack, theme); err != nil {
		t.Fatalf("SaveThemePack: %v", err)
	}
	if _, _, err := RegisterPackFile(outPack, packsDir); err != nil {
		t.Fatalf("RegisterPackFile: %v", err)
	}
	poolIdx, err := BuildPoolIndex(packsDir, "test-pool", "Test Community Egg Pool")
	if err != nil || len(poolIdx.Entries) != 1 || poolIdx.Entries[0].Name != "cyber_crane" {
		t.Fatalf("BuildPoolIndex failed: err=%v idx=%+v", err, poolIdx)
	}
	idxPath := filepath.Join(packsDir, "pool-index.json")
	rawIdx, _ := json.MarshalIndent(poolIdx, "", "  ")
	if err := os.WriteFile(idxPath, rawIdx, 0644); err != nil {
		t.Fatalf("write pool-index: %v", err)
	}

	syncedDir := filepath.Join(dir, "synced")
	installed, warns, err := SyncPoolSource(idxPath, syncedDir, nil)
	if err != nil || len(warns) != 0 || len(installed) != 1 || installed[0] != "cyber_crane" {
		t.Fatalf("SyncPoolSource failed: installed=%v warns=%v err=%v", installed, warns, err)
	}
}

func TestBYOKHarnessAutoRepairLoop(t *testing.T) {
	dir := t.TempDir()
	id, err := EnsureCreatorIdentity(filepath.Join(dir, "creator.key"))
	if err != nil {
		t.Fatalf("EnsureCreatorIdentity: %v", err)
	}

	// Build a valid 22x16 winged sprite for attempt #2; attempt #1 intentionally
	// returns a malformed row length so we verify the auto-repair feedback loop!
	validRows := []string{
		"......................",
		"....oo..........oo....",
		"...obbo........obbo...",
		"..obccbo..oo..obccbo..",
		"..obccboobbbboobccbo..",
		"...obbbobwbbwobbbbo...",
		"....ooobbbbbbbbooo....",
		"......obbbccbbbo......",
		"......obccccccbo......",
		".......obbbbbbo.......",
		"........obbbbo........",
		".......oob..boo.......",
		"......obbo..obbo......",
		".......oo....oo.......",
		"......................",
		"......................",
	}
	badRows := append([]string(nil), validRows...)
	badRows[3] = "SHORT"

	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&body)

		bp := llmBlueprint{
			Slug:        "volt_moth",
			DisplayName: "脉冲蛾 (VoltMoth)",
			Description: "A neon cyber-moth fluttering across terminal windows.",
			Element:     "volt",
			Locomotion:  "flier",
			Palette: map[string]string{
				".": "transparent",
				"o": "#141A29",
				"b": "#3B82F6",
				"c": "#4CE0C5",
				"w": "#F8FAFC",
			},
			Stages: []llmBlueprintStage{
				{
					Stage:  1,
					Name:   "VoltMoth",
					Title:  "脉冲蛾",
					FrameA: validRows,
					FrameB: validRows,
				},
			},
		}
		if calls == 1 {
			bp.Stages[0].FrameA = badRows
		} else {
			// Verify the repair feedback actually included exact row mismatch diagnostics!
			rawReq, _ := json.Marshal(body)
			if !strings.Contains(string(rawReq), "row 3 has length 5") {
				t.Errorf("expected repair prompt to cite exact row 3 mismatch, got: %s", string(rawReq))
			}
		}
		bpJSON, _ := json.Marshal(bp)
		resp := map[string]interface{}{
			"choices": []map[string]interface{}{
				{"message": map[string]string{"content": "```json\n" + string(bpJSON) + "\n```"}},
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	t.Setenv("TEST_FORGE_KEY", "sk-test-123")
	res, err := ForgeWithLLM(context.Background(), ForgePromptOptions{
		Prompt:      "A neon cyber-moth with wide wings",
		PixelWidth:  22,
		PixelHeight: 16,
		Stages:      1,
		Config: ForgeConfig{
			Provider:        ProviderCustom,
			BaseURL:         srv.URL,
			Model:           "mock-pixel-v1",
			APIKeyEnv:       "TEST_FORGE_KEY",
			APIKeyEnvOrigin: EndpointOriginKey(srv.URL),
			CreatorHandle:   "@tester",
			CreatorTag:      "AutoRepair",
		},
		Identity:   id,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("ForgeWithLLM failed: %v", err)
	}
	if res.Attempts != 2 || len(res.RepairHistory) != 1 {
		t.Fatalf("expected repair on attempt 2, got attempts=%d history=%v", res.Attempts, res.RepairHistory)
	}
	if res.Theme.Name != "volt_moth" || res.Theme.Locomotion != "flier" {
		t.Fatalf("unexpected forged theme: %+v", res.Theme.ThemeMetadata)
	}
	if ok, err := VerifyThemeSignature(res.Theme); err != nil || !ok {
		t.Fatalf("forged signature verify failed: ok=%v err=%v", ok, err)
	}
}

func TestPNGImportStripsCornerVignetteAndPreservesWhiteFaceEyes(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "sheet_with_vignette.png")

	// 512x256 4-frame strip on pure white background with a dark top-left corner
	// vignette triangle (mimicking generative image model border artifacts) AND
	// a bright white-stemmed character with dark eyes at ~70% vertical height.
	const w, h = 512, 256
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	white := color.NRGBA{255, 255, 255, 255}
	darkVignette := color.NRGBA{135, 138, 132, 255}
	purpleCap := color.NRGBA{96, 68, 178, 255}
	creamStem := color.NRGBA{248, 240, 250, 255}
	eyeInk := color.NRGBA{20, 18, 36, 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, white)
		}
	}
	// Inject dark vignette triangle in top-left corner (0..8, 0..8)
	for y := 0; y < 8; y++ {
		for x := 0; x < 8-y; x++ {
			img.SetNRGBA(x, y, darkVignette)
		}
	}
	// Draw 4 evenly spaced mushroom-like sprites spanning y=[110..220] (bottom half)
	for f := 0; f < 4; f++ {
		cx := 64 + f*128
		// Cap y=[110..160]
		for y := 110; y <= 160; y++ {
			for x := cx - 36; x <= cx+36; x++ {
				img.SetNRGBA(x, y, purpleCap)
			}
		}
		// Cream stem y=[161..220]
		for y := 161; y <= 220; y++ {
			for x := cx - 24; x <= cx+24; x++ {
				img.SetNRGBA(x, y, creamStem)
			}
		}
		// Dark eyes on bright cream stem around y=[182..194] (~70% of sprite height)
		for y := 182; y <= 194; y++ {
			for x := cx - 12; x <= cx-6; x++ {
				img.SetNRGBA(x, y, eyeInk)
			}
			for x := cx + 6; x <= cx+12; x++ {
				img.SetNRGBA(x, y, eyeInk)
			}
		}
	}

	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatalf("create vignette sheet: %v", err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("encode vignette sheet: %v", err)
	}
	_ = f.Close()

	th, err := ImportFromPNG(PNGImportOptions{
		Slug:        "vignette_shroom",
		DisplayName: "测试菇",
		Element:     "shadow",
		Locomotion:  "rooted",
		PixelWidth:  32,
		PixelHeight: 32,
		StripFrames: 4,
		Stages:      []PNGImportStageInput{{Stage: 1, ImagePath: imgPath}},
	})
	if err != nil {
		t.Fatalf("ImportFromPNG(vignette sheet): %v", err)
	}
	grid := th.Evolutions[0].States["idle"].Frames[0].Pixels
	// Verify corner vignette did NOT inflate globalTop and shrink sprite into bottom half:
	// Sprite height should fill at least 24 of 32 rows (not ~14 rows!).
	topRow, botRow := 32, -1
	for y, row := range grid {
		if strings.Trim(row, ".") != "" {
			if y < topRow {
				topRow = y
			}
			if y > botRow {
				botRow = y
			}
		}
	}
	if span := botRow - topRow + 1; span < 24 {
		t.Fatalf("vignette artifact shrank sprite vertical span to %d rows (top=%d bot=%d); want >= 24", span, topRow, botRow)
	}
	// Verify dark eye ink pixels survived on the bright cream stem in lower-middle rows!
	inkKey := ""
	darkestLuma := 999.0
	for k, hex := range th.Palette {
		if hex == "transparent" || len(hex) != 7 {
			continue
		}
		if rgb, perr := parseHexRGB(hex); perr == nil {
			if l := rgbLuma(rgb); l < darkestLuma {
				darkestLuma = l
				inkKey = k
			}
		}
	}
	darkEyePixels := 0
	for y := 18; y <= 27; y++ {
		for x := 8; x <= 23; x++ {
			if string(grid[y][x]) == inkKey {
				darkEyePixels++
			}
		}
	}
	if darkEyePixels < 4 {
		t.Fatalf("expected >= 4 dark eye pixels preserved on bright stem, got %d (inkKey=%q)", darkEyePixels, inkKey)
	}
}
