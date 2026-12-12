package forge

import (
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/1vk3y/hexmoss/pkg/sprite"
)

// PNGImportStageInput defines one evolution stage sourced from a PNG/JPEG file.
type PNGImportStageInput struct {
	Stage      int
	ImagePath  string
	Name       string
	Title      string
	MinLevel   int
	Locomotion string
}

// PNGImportOptions configures converting one or more PNG/JPEG images into a
// validated, creator-signed Hexmoss pixel species JSON pack.
type PNGImportOptions struct {
	Slug          string
	DisplayName   string
	Description   string
	Element       string
	Locomotion    string
	Kind          string // "species" (default) or "egg"
	Starter       bool
	PixelWidth    int    // e.g. 24, 32, or 22 (max 32)
	PixelHeight   int    // even integer, e.g. 24, 32, or 16 (max 32)
	MaxColors     int    // max body colors (default 24, leaving room for FX sparks <= 32)
	BGMode        string // "auto" | "transparent" | "#RRGGBB"
	BGTolerance   int    // Euclidean RGB distance for flood-fill bg removal (default 36)
	StripFrames   int    // optional horizontal sprite-sheet frame count (<= 1 means single image)
	Stages        []PNGImportStageInput
	Identity      *CreatorIdentity
	CreatorHandle string
	CreatorTag    string
}

type rgbColor struct {
	R, G, B uint8
}

// ImportFromPNG converts 1..3 stage PNG/JPEG images into a validated, signed sprite.Theme.
func ImportFromPNG(opts PNGImportOptions) (*sprite.Theme, error) {
	if len(opts.Stages) == 0 {
		return nil, fmt.Errorf("at least one stage image is required")
	}
	slug := normalizeSlug(opts.Slug)
	if err := sprite.ValidateThemeName(slug); err != nil {
		return nil, fmt.Errorf("invalid species slug %q: %w", opts.Slug, err)
	}
	pxW := opts.PixelWidth
	pxH := opts.PixelHeight
	if pxW <= 0 {
		pxW = 24
	}
	if pxH <= 0 {
		pxH = 24
	}
	if pxH%2 != 0 {
		pxH++
	}
	if pxW > sprite.MaxPixelWidth || pxH > sprite.MaxPixelHeight {
		return nil, fmt.Errorf("target pixel size %dx%d exceeds sandbox maximum %dx%d", pxW, pxH, sprite.MaxPixelWidth, sprite.MaxPixelHeight)
	}
	maxCols := opts.MaxColors
	if maxCols <= 0 || maxCols > 26 {
		maxCols = 16
	}
	tol := opts.BGTolerance
	if tol <= 0 {
		tol = 36
	}
	bgMode := strings.ToLower(strings.TrimSpace(opts.BGMode))
	if bgMode == "" {
		bgMode = "auto"
	}

	element := strings.ToLower(strings.TrimSpace(opts.Element))
	if element == "" {
		element = "cyber"
	}
	locomotion := normalizeLocomotion(opts.Locomotion)
	displayName := strings.TrimSpace(opts.DisplayName)
	if displayName == "" {
		displayName = strings.ToUpper(slug[:1]) + slug[1:]
	}
	desc := strings.TrimSpace(opts.Description)
	if desc == "" {
		desc = fmt.Sprintf("Forged pixel creature (%dx%d).", pxW, pxH)
	}

	kind := sprite.KindSpecies
	if strings.EqualFold(strings.TrimSpace(opts.Kind), sprite.KindEgg) {
		kind = sprite.KindEgg
	}

	// Build each stage independently with its own clean quantized palette.
	var evolutions []sprite.EvolutionStage
	var basePalette map[string]string

	for idx, stIn := range opts.Stages {
		stageNum := stIn.Stage
		if stageNum <= 0 {
			stageNum = idx + 1
		}
		minLv := stIn.MinLevel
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

		framesRGBA, err := loadAndSliceImage(stIn.ImagePath, opts.StripFrames, bgMode, tol)
		if err != nil {
			return nil, fmt.Errorf("stage %d (%s): %w", stageNum, stIn.ImagePath, err)
		}

		pal, baseGrids, err := quantizeFramesToGrid(framesRGBA, pxW, pxH, maxCols, bgMode, tol)
		if err != nil {
			return nil, fmt.Errorf("stage %d pixelize: %w", stageNum, err)
		}

		// Reserve 3 subtle FX spark colors if palette still has headroom (<= 32 total).
		fxCyan := reservePaletteColor(pal, "#2DD4BF")
		fxGold := reservePaletteColor(pal, "#FACC15")
		fxRed := reservePaletteColor(pal, "#FB7185")

		states := synthesizeAnimatedStates(baseGrids, pxW, pxH, fxCyan, fxGold, fxRed)
		if idx == 0 {
			basePalette = pal
		}

		stName := strings.TrimSpace(stIn.Name)
		if stName == "" {
			stName = displayName
		}
		stTitle := strings.TrimSpace(stIn.Title)
		if stTitle == "" {
			stTitle = stName
		}
		stLoc := ""
		if strings.TrimSpace(stIn.Locomotion) != "" {
			stLoc = normalizeLocomotion(stIn.Locomotion)
		}

		ev := sprite.EvolutionStage{
			Stage:      stageNum,
			Name:       stName,
			Title:      stTitle,
			MinLevel:   minLv,
			Locomotion: stLoc,
			States:     states,
		}
		if idx > 0 {
			ev.Palette = pal
		}
		evolutions = append(evolutions, ev)
	}

	theme := &sprite.Theme{
		ThemeMetadata: sprite.ThemeMetadata{
			Name:        slug,
			DisplayName: displayName,
			Description: desc,
			Kind:        kind,
			Starter:     opts.Starter,
			Element:     element,
			Locomotion:  locomotion,
			Rarity:      "forged",
			RenderMode:  sprite.RenderModePixel,
			Width:       pxW,
			Height:      pxH / 2,
			Source:      sprite.SourceCustom,
		},
		Palette:    basePalette,
		Evolutions: evolutions,
	}

	if err := StampTheme(theme, opts.Identity, opts.CreatorHandle, opts.CreatorTag, "png-import", time.Now()); err != nil {
		return nil, fmt.Errorf("stamp creator metadata: %w", err)
	}
	norm, err := sprite.NormalizeTheme(theme)
	if err != nil {
		return nil, fmt.Errorf("sandbox validation failed: %w", err)
	}
	return norm, nil
}

const (
	MaxImportImageBytes  = 32 * 1024 * 1024 // 32 MiB compressed image safety cap
	MaxImportImageDim    = 8192             // max width or height
	MaxImportImagePixels = 33554432         // 32M pixels (~128 MiB decoded RGBA)
)

func loadAndSliceImage(path string, stripFrames int, bgMode string, tol int) ([]*image.NRGBA, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("image path is not a regular file: %s", path)
	}
	if info.Size() > MaxImportImageBytes {
		return nil, fmt.Errorf("image file exceeds %d bytes", MaxImportImageBytes)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	cfg, _, err := image.DecodeConfig(io.LimitReader(f, MaxImportImageBytes))
	if err != nil {
		return nil, fmt.Errorf("decode image header (PNG/JPEG): %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > MaxImportImageDim || cfg.Height > MaxImportImageDim || int64(cfg.Width)*int64(cfg.Height) > MaxImportImagePixels {
		return nil, fmt.Errorf("image dimensions %dx%d exceed safety limits (max %dx%d, %d pixels)", cfg.Width, cfg.Height, MaxImportImageDim, MaxImportImageDim, MaxImportImagePixels)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("rewind image file: %w", err)
	}
	img, _, err := image.Decode(io.LimitReader(f, MaxImportImageBytes))
	if err != nil {
		return nil, fmt.Errorf("decode image (PNG/JPEG): %w", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("empty image dimensions %dx%d", w, h)
	}
	full := toNRGBA(img, b)
	removeBackground(full, bgMode, tol)

	if stripFrames <= 1 || stripFrames > 8 || w < stripFrames*4 {
		return []*image.NRGBA{full}, nil
	}

	// Smart horizontal alpha-projection island slicer: cleanly isolates uneven-spaced
	// frames in AI or hand-drawn sprite sheets without ever clipping tails/wings!
	if spans := findHorizontalSpriteSpans(full, stripFrames); len(spans) == stripFrames {
		out := make([]*image.NRGBA, 0, stripFrames)
		for _, sp := range spans {
			sub := image.Rect(sp[0], 0, sp[1]+1, h)
			out = append(out, toNRGBA(full, sub))
		}
		return out, nil
	}

	// Fallback: equal-width strip slice (for tightly packed synthetic strips).
	frameW := w / stripFrames
	out := make([]*image.NRGBA, 0, stripFrames)
	for i := 0; i < stripFrames; i++ {
		sub := image.Rect(i*frameW, 0, (i+1)*frameW, h)
		out = append(out, toNRGBA(full, sub))
	}
	return out, nil
}

func findHorizontalSpriteSpans(img *image.NRGBA, expected int) [][2]int {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	minSpanW := maxInt(4, w/(expected*8))
	var spans [][2]int
	inSpan := false
	start := 0
	for x := 0; x < w; x++ {
		has := false
		for y := 0; y < h; y++ {
			if img.NRGBAAt(x, y).A >= 128 {
				has = true
				break
			}
		}
		if has && !inSpan {
			inSpan = true
			start = x
		} else if !has && inSpan {
			if x-start >= minSpanW {
				spans = append(spans, [2]int{start, x - 1})
			}
			inSpan = false
		}
	}
	if inSpan && w-start >= minSpanW {
		spans = append(spans, [2]int{start, w - 1})
	}
	return spans
}

func toNRGBA(src image.Image, rect image.Rectangle) *image.NRGBA {
	w, h := rect.Dx(), rect.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(x, y, color.NRGBAModel.Convert(src.At(rect.Min.X+x, rect.Min.Y+y)))
		}
	}
	return dst
}

// removeBackground clears outer solid background pixels via corner-seeded BFS
// flood fill unless the image already uses real alpha transparency.
func removeBackground(img *image.NRGBA, bgMode string, tolerance int) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if w == 0 || h == 0 || bgMode == "transparent" {
		return
	}

	var explicitBG *rgbColor
	if strings.HasPrefix(bgMode, "#") && len(bgMode) == 7 {
		if rgb, err := parseHexRGB(bgMode); err == nil {
			explicitBG = &rgb
		}
	}

	// If bgMode == "auto", check if border already has transparent pixels (native PNG alpha).
	if explicitBG == nil {
		borderTotal := 0
		borderTrans := 0
		for x := 0; x < w; x++ {
			borderTotal += 2
			if img.NRGBAAt(x, 0).A < 128 {
				borderTrans++
			}
			if img.NRGBAAt(x, h-1).A < 128 {
				borderTrans++
			}
		}
		for y := 0; y < h; y++ {
			borderTotal += 2
			if img.NRGBAAt(0, y).A < 128 {
				borderTrans++
			}
			if img.NRGBAAt(w-1, y).A < 128 {
				borderTrans++
			}
		}
		if borderTotal > 0 && float64(borderTrans)/float64(borderTotal) >= 0.15 {
			return // image already has alpha transparency!
		}
	}

	// Pick consensus corner color if auto.
	var target rgbColor
	if explicitBG != nil {
		target = *explicitBG
	} else {
		corners := []color.NRGBA{
			img.NRGBAAt(0, 0),
			img.NRGBAAt(w-1, 0),
			img.NRGBAAt(0, h-1),
			img.NRGBAAt(w-1, h-1),
		}
		// Large AI-generated sprite sheets occasionally exhibit faint vignette
		// triangles in the outermost corners; include slightly inset border
		// samples so background consensus still locks onto the true canvas color.
		if w >= 128 && h >= 128 {
			inset := 16
			corners = append(corners,
				img.NRGBAAt(inset, inset),
				img.NRGBAAt(w-1-inset, inset),
				img.NRGBAAt(inset, h-1-inset),
				img.NRGBAAt(w-1-inset, h-1-inset),
			)
		}
		bestIdx := 0
		bestMatches := -1
		for i, c := range corners {
			matches := 0
			for _, o := range corners {
				if rgbDist(rgbColor{c.R, c.G, c.B}, rgbColor{o.R, o.G, o.B}) <= float64(tolerance) {
					matches++
				}
			}
			if matches > bestMatches {
				bestMatches = matches
				bestIdx = i
			}
		}
		if bestMatches < 2 {
			return // corners disagree strongly; don't destructively strip foreground
		}
		c := corners[bestIdx]
		target = rgbColor{c.R, c.G, c.B}
	}

	// Edge-seeded BFS flood fill preserves interior pixels of similar color (e.g. white eyes!).
	visited := make([]bool, w*h)
	type pt struct{ x, y int }
	queue := make([]pt, 0, (w+h)*2)
	tryPush := func(x, y int) {
		if x < 0 || x >= w || y < 0 || y >= h {
			return
		}
		idx := y*w + x
		if visited[idx] {
			return
		}
		px := img.NRGBAAt(x, y)
		if px.A < 128 || rgbDist(rgbColor{px.R, px.G, px.B}, target) <= float64(tolerance) {
			visited[idx] = true
			queue = append(queue, pt{x, y})
		}
	}
	for x := 0; x < w; x++ {
		tryPush(x, 0)
		tryPush(x, h-1)
	}
	for y := 0; y < h; y++ {
		tryPush(0, y)
		tryPush(w-1, y)
	}
	for head := 0; head < len(queue); head++ {
		cur := queue[head]
		img.SetNRGBA(cur.x, cur.y, color.NRGBA{0, 0, 0, 0})
		tryPush(cur.x+1, cur.y)
		tryPush(cur.x-1, cur.y)
		tryPush(cur.x, cur.y+1)
		tryPush(cur.x, cur.y-1)
	}

	// On large sprite sheets (>= 128x128), strip tiny border-attached corner
	// vignette triangles or edge smudges left behind by image models so they
	// never inflate globalTop/globalBot and shrink the sliced sprites.
	if w >= 128 && h >= 128 {
		stripBorderVignetteArtifacts(img, w, h)
	}

	// Strip washed-out anti-alias halo fringes bordering removed bright solid backgrounds.
	if rgbLuma(target) >= 200 {
		for pass := 0; pass < 2; pass++ {
			var halo []pt
			for y := 1; y < h-1; y++ {
				for x := 1; x < w-1; x++ {
					p := img.NRGBAAt(x, y)
					if p.A < 128 {
						continue
					}
					if p.R > 205 && p.G > 205 && p.B > 205 {
						if img.NRGBAAt(x+1, y).A < 128 || img.NRGBAAt(x-1, y).A < 128 ||
							img.NRGBAAt(x, y+1).A < 128 || img.NRGBAAt(x, y-1).A < 128 {
							halo = append(halo, pt{x, y})
						}
					}
				}
			}
			for _, p := range halo {
				img.SetNRGBA(p.x, p.y, color.NRGBA{0, 0, 0, 0})
			}
		}
	}
}

// stripBorderVignetteArtifacts removes small opaque connected components touching
// the outermost image border (such as faint corner vignette triangles or 1-pixel
// edge framing artifacts produced by generative image models) while preserving
// any real sprite body.
func stripBorderVignetteArtifacts(img *image.NRGBA, w, h int) {
	maxArea := maxInt(256, (w*h)/350)
	maxSpan := maxInt(24, minInt(w, h)/8)
	visited := make([]bool, w*h)

	type pt struct{ x, y int }
	checkSeed := func(sx, sy int) {
		idx := sy*w + sx
		if visited[idx] || img.NRGBAAt(sx, sy).A < 128 {
			return
		}
		visited[idx] = true
		comp := []pt{{sx, sy}}
		minX, maxX := sx, sx
		minY, maxY := sy, sy
		tooBig := false

		for head := 0; head < len(comp); head++ {
			cur := comp[head]
			for _, d := range [4]pt{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				nx, ny := cur.x+d.x, cur.y+d.y
				if nx < 0 || nx >= w || ny < 0 || ny >= h {
					continue
				}
				nIdx := ny*w + nx
				if visited[nIdx] || img.NRGBAAt(nx, ny).A < 128 {
					continue
				}
				visited[nIdx] = true
				comp = append(comp, pt{nx, ny})
				if nx < minX {
					minX = nx
				}
				if nx > maxX {
					maxX = nx
				}
				if ny < minY {
					minY = ny
				}
				if ny > maxY {
					maxY = ny
				}
				if len(comp) > maxArea || (maxX-minX+1) > maxSpan || (maxY-minY+1) > maxSpan {
					tooBig = true
					// Keep scanning only up to a hard cap to avoid spending time on giant sprites.
					if len(comp) > maxArea*2 {
						return
					}
				}
			}
		}
		if !tooBig {
			for _, p := range comp {
				img.SetNRGBA(p.x, p.y, color.NRGBA{0, 0, 0, 0})
			}
		}
	}

	for x := 0; x < w; x++ {
		checkSeed(x, 0)
		checkSeed(x, h-1)
	}
	for y := 0; y < h; y++ {
		checkSeed(0, y)
		checkSeed(w-1, y)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

type frameBounds struct {
	x0, x1, y0, y1 int
	headCX         float64
}

func quantizeFramesToGrid(frames []*image.NRGBA, pxW, pxH, maxColors int, bgMode string, tol int) (map[string]string, [][]string, error) {
	bounds := make([]frameBounds, len(frames))
	globalTop := math.MaxInt32
	globalBot := -1
	var rawAllOpaque []rgbColor

	for i, fr := range frames {
		removeBackground(fr, bgMode, tol)
		w, h := fr.Bounds().Dx(), fr.Bounds().Dy()
		x0, x1 := math.MaxInt32, -1
		y0, y1 := math.MaxInt32, -1
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				p := fr.NRGBAAt(x, y)
				if p.A >= 128 {
					if x < x0 {
						x0 = x
					}
					if x > x1 {
						x1 = x
					}
					if y < y0 {
						y0 = y
					}
					if y > y1 {
						y1 = y
					}
				}
			}
		}
		if x1 < x0 || y1 < y0 {
			return nil, nil, fmt.Errorf("image frame %d contains no visible opaque pixels after background removal", i)
		}
		// Compute head/upper-torso horizontal centroid (top 48%) so tail/wing swings
		// NEVER cause horizontal body jitter across animation frames!
		headEndY := y0 + int(float64(y1-y0)*0.48)
		var sumX, cntX int64
		for y := y0; y <= headEndY; y++ {
			for x := x0; x <= x1; x++ {
				if fr.NRGBAAt(x, y).A >= 128 {
					sumX += int64(x)
					cntX++
				}
			}
		}
		headCX := float64(x0+x1) * 0.5
		if cntX > 0 {
			headCX = float64(sumX) / float64(cntX)
		}
		bounds[i] = frameBounds{x0: x0, x1: x1, y0: y0, y1: y1, headCX: headCX}
		if y0 < globalTop {
			globalTop = y0
		}
		if y1 > globalBot {
			globalBot = y1
		}

		// Subsample raw opaque pixels to build saliency palette directly from true source colors.
		step := 1
		if (x1-x0+1)*(y1-y0+1) > 12000 {
			step = 2
		}
		for y := y0; y <= y1; y += step {
			for x := x0; x <= x1; x += step {
				p := fr.NRGBAAt(x, y)
				if p.A >= 128 {
					rawAllOpaque = append(rawAllOpaque, rgbColor{p.R, p.G, p.B})
				}
			}
		}
	}

	if len(rawAllOpaque) == 0 || globalBot < globalTop {
		return nil, nil, fmt.Errorf("image contains no visible opaque pixels after background removal")
	}

	// Build saliency-preserving deduplicated palette (prevents large fur areas from starving eyes/highlights!).
	paletteColors := saliencyQuantize(rawAllOpaque, maxColors)

	const keyChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	paletteMap := map[string]string{".": "transparent"}
	colorToKey := make([]byte, len(paletteColors))
	for i, c := range paletteColors {
		if i >= len(keyChars) {
			break
		}
		k := keyChars[i]
		colorToKey[i] = k
		paletteMap[string(k)] = fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}

	nearestPalIdx := func(c rgbColor) int {
		bestIdx := 0
		bestD := weightedRGBDistSq(c, paletteColors[0])
		for i := 1; i < len(paletteColors); i++ {
			if d := weightedRGBDistSq(c, paletteColors[i]); d < bestD {
				bestD = d
				bestIdx = i
			}
		}
		return bestIdx
	}

	inkIdx := 0
	whiteIdx := len(paletteColors) - 1
	hasBrightWhite := rgbLuma(paletteColors[whiteIdx]) >= 232
	var vividAccentIdxs []int
	for i, c := range paletteColors {
		if rgbChroma(c) >= 58 && rgbLuma(c) >= 95 && rgbLuma(c) <= 238 {
			vividAccentIdxs = append(vividAccentIdxs, i)
		}
	}

	// Compute shared scale & head-centered foot-baseline alignment across all frames!
	maxLeft := 0.0
	maxRight := 0.0
	for _, b := range bounds {
		if l := b.headCX - float64(b.x0); l > maxLeft {
			maxLeft = l
		}
		if r := float64(b.x1) - b.headCX; r > maxRight {
			maxRight = r
		}
	}
	sharedW := math.Max(1.0, maxLeft+maxRight)
	sharedH := math.Max(1.0, float64(globalBot-globalTop+1))

	scale := math.Min(float64(pxW)/sharedW, float64(pxH)/sharedH)
	targetHeadX := (float64(pxW)-sharedW*scale)*0.5 + maxLeft*scale
	targetBotY := float64(pxH) - 0.35

	pixelGrids := make([][]string, len(frames))
	totalOpaqueCells := 0

	for fIdx, fr := range frames {
		b := bounds[fIdx]
		iw, ih := fr.Bounds().Dx(), fr.Bounds().Dy()
		rows := make([]string, pxH)

		for gy := 0; gy < pxH; gy++ {
			sy0 := float64(globalBot) - (targetBotY-float64(gy))/scale
			sy1 := float64(globalBot) - (targetBotY-float64(gy+1))/scale
			iy0 := maxInt(0, int(math.Floor(sy0)))
			iy1 := int(math.Ceil(sy1))
			if iy1 >= ih {
				iy1 = ih - 1
			}
			buf := make([]byte, pxW)
			for gx := 0; gx < pxW; gx++ {
				sx0 := b.headCX + (float64(gx)-targetHeadX)/scale
				sx1 := b.headCX + (float64(gx+1)-targetHeadX)/scale
				ix0 := maxInt(b.x0, int(math.Floor(sx0)))
				ix1 := int(math.Ceil(sx1))
				if ix1 > b.x1 {
					ix1 = b.x1
				}
				if ix1 >= iw {
					ix1 = iw - 1
				}
				if ix0 > ix1 || iy0 > iy1 {
					buf[gx] = '.'
					continue
				}

				counts := make([]int, len(paletteColors))
				total := 0
				opaqueN := 0
				pureWhiteN := 0
				deepPupilN := 0
				for sy := iy0; sy <= iy1; sy++ {
					for sx := ix0; sx <= ix1; sx++ {
						total++
						p := fr.NRGBAAt(sx, sy)
						if p.A < 128 {
							continue
						}
						opaqueN++
						c := rgbColor{p.R, p.G, p.B}
						if c.R > 235 && c.G > 238 && c.B > 240 {
							pureWhiteN++
						}
						if rgbLuma(c) < 64 {
							deepPupilN++
						}
						counts[nearestPalIdx(c)]++
					}
				}
				if total == 0 || float64(opaqueN)/float64(total) < 0.36 {
					buf[gx] = '.'
					continue
				}

				// Non-blurring mode winner with face-zone eye catchlight, pupil, and iris preservation!
				// Cover rows [20%..78%] so both tall-hatted creatures (mushrooms, bonsai)
				// and low-slung quadrupeds/crabs preserve crisp dark pupils and eye sparkles,
				// while checking dark pupils BEFORE white catchlights so cream/white faces
				// never erase thin `^ ^` smile lines or dark eye pupils!
				isFaceZone := gy >= pxH/5 && gy <= (pxH*25)/32 && gx >= pxW/6 && gx <= (pxW*5)/6
				chosenIdx := -1
				if isFaceZone && hasBrightWhite && deepPupilN >= maxInt(3, int(float64(opaqueN)*0.45)) && pureWhiteN >= maxInt(2, int(float64(opaqueN)*0.07)) && pureWhiteN <= int(float64(opaqueN)*0.42) {
					// Compact bright specular catchlight inside a deep dark pupil (gives life to dark eyes!)
					chosenIdx = whiteIdx
				} else if isFaceZone && deepPupilN >= maxInt(2, int(float64(opaqueN)*0.26)) {
					chosenIdx = inkIdx
				} else if isFaceZone && hasBrightWhite && pureWhiteN >= maxInt(2, int(float64(opaqueN)*0.28)) && counts[inkIdx] > 0 {
					chosenIdx = whiteIdx
				} else if isFaceZone && len(vividAccentIdxs) > 0 {
					bestAccent := -1
					bestAccentCnt := 0
					for _, ai := range vividAccentIdxs {
						if counts[ai] >= maxInt(2, int(float64(opaqueN)*0.24)) && counts[ai] > bestAccentCnt {
							bestAccent = ai
							bestAccentCnt = counts[ai]
						}
					}
					if bestAccent >= 0 {
						chosenIdx = bestAccent
					}
				}
				if chosenIdx < 0 {
					if counts[inkIdx] >= int(float64(opaqueN)*0.36) && rgbLuma(paletteColors[inkIdx]) < 95 {
						chosenIdx = inkIdx
					} else {
						bestIdx := 0
						bestCnt := -1
						for i, cnt := range counts {
							if cnt > bestCnt {
								bestCnt = cnt
								bestIdx = i
							}
						}
						chosenIdx = bestIdx
					}
				}
				buf[gx] = colorToKey[chosenIdx]
				totalOpaqueCells++
			}
			rows[gy] = string(buf)
		}
		pixelGrids[fIdx] = rows
	}

	if totalOpaqueCells == 0 {
		return nil, nil, fmt.Errorf("resampled grid produced zero opaque pixels")
	}
	return paletteMap, pixelGrids, nil
}

// saliencyQuantize builds a crisp, non-redundant palette by clustering into 48
// initial buckets and selecting perceptually spaced colors boosted for facial
// contrast (deep outline/pupil, bright eye catchlight, and saturated accents).
func saliencyQuantize(pixels []rgbColor, maxColors int) []rgbColor {
	uniqMap := make(map[rgbColor]int)
	for _, p := range pixels {
		uniqMap[p]++
	}
	if len(uniqMap) <= maxColors {
		out := make([]rgbColor, 0, len(uniqMap))
		for c := range uniqMap {
			out = append(out, c)
		}
		sortRGBColors(out)
		return out
	}

	// First split into up to 48 fine buckets so small eye/gem details stay distinct!
	fineClusters := medianCutQuantize(pixels, 48)
	counts := make([]int, len(fineClusters))
	hasPureWhite := false
	for _, p := range pixels {
		if p.R > 232 && p.G > 234 && p.B > 234 {
			hasPureWhite = true
		}
		bestI := 0
		bestD := weightedRGBDistSq(p, fineClusters[0])
		for i := 1; i < len(fineClusters); i++ {
			if d := weightedRGBDistSq(p, fineClusters[i]); d < bestD {
				bestD = d
				bestI = i
			}
		}
		counts[bestI]++
	}

	type scored struct {
		col   rgbColor
		count int
		score float64
	}
	cands := make([]scored, 0, len(fineClusters))
	for i, c := range fineClusters {
		if counts[i] == 0 {
			continue
		}
		ch := float64(rgbChroma(c))
		lum := rgbLuma(c)
		satBonus := 1.0 + ch/75.0
		extBonus := 1.0
		if lum < 75 || lum > 232 {
			extBonus = 2.6
		}
		cands = append(cands, scored{
			col:   c,
			count: counts[i],
			score: math.Sqrt(float64(counts[i])) * satBonus * extBonus,
		})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].score > cands[j].score })

	selected := make([]rgbColor, 0, maxColors)

	// Anchor 1: Deepened crisp pupil/outline ink so eyes & linework pop cleanly.
	darkest := cands[0].col
	for _, sc := range cands[1:] {
		if rgbLuma(sc.col) < rgbLuma(darkest) {
			darkest = sc.col
		}
	}
	if rgbLuma(darkest) < 120 {
		ink := rgbColor{
			R: uint8(maxInt(14, int(float64(darkest.R)*0.68))),
			G: uint8(maxInt(16, int(float64(darkest.G)*0.68))),
			B: uint8(maxInt(28, int(float64(darkest.B)*0.78))),
		}
		selected = append(selected, ink)
	} else {
		selected = append(selected, darkest)
	}

	// Anchor 2: Pure white eye catchlight if source has bright highlights.
	if hasPureWhite && len(selected) < maxColors {
		selected = append(selected, rgbColor{248, 253, 255})
	}

	// Anchor 3: Most vivid high-chroma accent (iris / flame / blossom / gem).
	var bestAccent *scored
	for i := range cands {
		sc := &cands[i]
		if rgbChroma(sc.col) >= 55 && rgbLuma(sc.col) >= 85 && rgbLuma(sc.col) <= 235 {
			if bestAccent == nil || float64(rgbChroma(sc.col))+sc.score*0.15 > float64(rgbChroma(bestAccent.col))+bestAccent.score*0.15 {
				bestAccent = sc
			}
		}
	}
	if bestAccent != nil && len(selected) < maxColors {
		c := bestAccent.col
		if allFarEnough(c, selected, 30) {
			selected = append(selected, c)
		}
	}

	// Fill remaining slots with perceptually spaced colors (eliminates redundant fur duplicates!).
	for _, minGap := range []float64{46, 34, 24, 14, 0} {
		for _, sc := range cands {
			if len(selected) >= maxColors {
				break
			}
			if allFarEnough(sc.col, selected, minGap) {
				selected = append(selected, sc.col)
			}
		}
	}

	sortRGBColors(selected)
	return selected
}

func allFarEnough(c rgbColor, list []rgbColor, minDist float64) bool {
	minSq := minDist * minDist
	for _, s := range list {
		if weightedRGBDistSq(c, s) < minSq {
			return false
		}
	}
	return true
}

func rgbLuma(c rgbColor) float64 {
	return (2126.0*float64(c.R) + 7152.0*float64(c.G) + 722.0*float64(c.B)) / 10000.0
}

func rgbChroma(c rgbColor) int {
	maxV := int(c.R)
	if int(c.G) > maxV {
		maxV = int(c.G)
	}
	if int(c.B) > maxV {
		maxV = int(c.B)
	}
	minV := int(c.R)
	if int(c.G) < minV {
		minV = int(c.G)
	}
	if int(c.B) < minV {
		minV = int(c.B)
	}
	return maxV - minV
}

func weightedRGBDistSq(a, b rgbColor) float64 {
	dr := float64(a.R) - float64(b.R)
	dg := float64(a.G) - float64(b.G)
	db := float64(a.B) - float64(b.B)
	return dr*dr*2.0 + dg*dg*4.0 + db*db*3.0
}

func medianCutQuantize(pixels []rgbColor, maxColors int) []rgbColor {
	// Deduplicate first; if unique colors already fit, return exact colors!
	uniqMap := make(map[rgbColor]int)
	for _, p := range pixels {
		uniqMap[p]++
	}
	if len(uniqMap) <= maxColors {
		out := make([]rgbColor, 0, len(uniqMap))
		for c := range uniqMap {
			out = append(out, c)
		}
		sortRGBColors(out)
		return out
	}

	type bucket struct {
		items []rgbColor
	}
	buckets := []bucket{{items: append([]rgbColor(nil), pixels...)}}

	channelRange := func(items []rgbColor) (int, int) {
		minR, maxR := 255, 0
		minG, maxG := 255, 0
		minB, maxB := 255, 0
		for _, c := range items {
			if int(c.R) < minR {
				minR = int(c.R)
			}
			if int(c.R) > maxR {
				maxR = int(c.R)
			}
			if int(c.G) < minG {
				minG = int(c.G)
			}
			if int(c.G) > maxG {
				maxG = int(c.G)
			}
			if int(c.B) < minB {
				minB = int(c.B)
			}
			if int(c.B) > maxB {
				maxB = int(c.B)
			}
		}
		rR, rG, rB := maxR-minR, maxG-minG, maxB-minB
		if rG >= rR && rG >= rB {
			return 1, rG
		}
		if rR >= rB {
			return 0, rR
		}
		return 2, rB
	}

	for len(buckets) < maxColors {
		bestIdx := -1
		bestSpan := 0
		bestChan := 0
		for i, b := range buckets {
			if len(b.items) < 2 {
				continue
			}
			ch, span := channelRange(b.items)
			if span > bestSpan {
				bestSpan = span
				bestIdx = i
				bestChan = ch
			}
		}
		if bestIdx < 0 || bestSpan == 0 {
			break
		}
		items := buckets[bestIdx].items
		sort.Slice(items, func(i, j int) bool {
			switch bestChan {
			case 0:
				return items[i].R < items[j].R
			case 1:
				return items[i].G < items[j].G
			default:
				return items[i].B < items[j].B
			}
		})
		mid := len(items) / 2
		b1 := bucket{items: items[:mid]}
		b2 := bucket{items: items[mid:]}
		buckets[bestIdx] = b1
		buckets = append(buckets, b2)
	}

	out := make([]rgbColor, 0, len(buckets))
	for _, b := range buckets {
		if len(b.items) == 0 {
			continue
		}
		var sR, sG, sB int
		for _, c := range b.items {
			sR += int(c.R)
			sG += int(c.G)
			sB += int(c.B)
		}
		n := len(b.items)
		out = append(out, rgbColor{
			R: uint8(sR / n),
			G: uint8(sG / n),
			B: uint8(sB / n),
		})
	}
	sortRGBColors(out)
	return out
}

func sortRGBColors(colors []rgbColor) {
	sort.Slice(colors, func(i, j int) bool {
		li := 2126*int(colors[i].R) + 7152*int(colors[i].G) + 722*int(colors[i].B)
		lj := 2126*int(colors[j].R) + 7152*int(colors[j].G) + 722*int(colors[j].B)
		if li != lj {
			return li < lj
		}
		if colors[i].R != colors[j].R {
			return colors[i].R < colors[j].R
		}
		return colors[i].G < colors[j].G
	})
}

func reservePaletteColor(pal map[string]string, hexCol string) byte {
	// Reuse existing key if color already present.
	for k, v := range pal {
		if len(k) == 1 && strings.EqualFold(v, hexCol) {
			return k[0]
		}
	}
	if len(pal) >= sprite.MaxPaletteColors {
		// Fall back to brightest existing non-transparent key.
		for k, v := range pal {
			if len(k) == 1 && v != "transparent" {
				return k[0]
			}
		}
		return '.'
	}
	const candidates = "XYZQWKJHGabcdef0123456789"
	for i := 0; i < len(candidates); i++ {
		k := string(candidates[i])
		if _, exists := pal[k]; !exists {
			pal[k] = hexCol
			return candidates[i]
		}
	}
	return '.'
}

func synthesizeAnimatedStates(baseGrids [][]string, pxW, pxH int, fxCyan, fxGold, fxRed byte) map[sprite.BuddyState]sprite.StateAnimation {
	makeAnim := func(fps int, col string, grids ...[]string) sprite.StateAnimation {
		frames := make([]sprite.Frame, 0, len(grids))
		for _, g := range grids {
			frames = append(frames, sprite.Frame{Color: col, Pixels: g})
		}
		return sprite.StateAnimation{FPS: fps, Frames: frames}
	}

	// Calm, tasteful 4-frame sprite-sheet choreography (f0=idle, f1=blink/swish, f2=hop/flap, f3=wave/cheer):
	// Long peaceful idle holds (~8s full cycle) so the companion stays soothing rather than hyper-distracting!
	if len(baseGrids) >= 4 {
		f0, f1, f2, f3 := baseGrids[0], baseGrids[1], baseGrids[2], baseGrids[3]
		return map[sprite.BuddyState]sprite.StateAnimation{
			sprite.StateIdle: makeAnim(2, sprite.ColorAccent,
				f0, f0, f0, f0, f0, f0, f0, f0,
				f1, f0, f0, f0, f0, f0, f3, f0,
			),
			sprite.StateThinking: makeAnim(2, sprite.ColorAccent,
				overlayDots(f0, fxCyan, [][2]int{{pxW - 5, 4}, {pxW - 4, 4}}),
				overlayDots(f0, fxCyan, [][2]int{{pxW - 5, 4}, {pxW - 3, 2}}),
				overlayDots(f1, fxGold, [][2]int{{pxW - 5, 4}, {pxW - 3, 2}, {pxW - 2, 1}}),
				overlayDots(f0, fxCyan, [][2]int{{pxW - 4, 3}}),
			),
			sprite.StateWorking: makeAnim(4, sprite.ColorSuccess,
				overlayDots(f0, fxCyan, [][2]int{{2, 6}, {pxW - 3, 5}}),
				overlayDots(f2, fxGold, [][2]int{{3, 3}, {pxW - 4, 6}}),
				overlayDots(f3, fxCyan, [][2]int{{2, 8}, {pxW - 3, 3}}),
				overlayDots(f0, fxGold, [][2]int{{4, 5}, {pxW - 3, 8}}),
			),
			sprite.StateSubagentsRunning: makeAnim(5, sprite.ColorSuccess,
				overlayDots(f2, fxCyan, [][2]int{{1, 5}, {2, 5}, {pxW - 2, pxH - 8}, {pxW - 3, pxH - 8}}),
				overlayDots(f3, fxGold, [][2]int{{pxW - 3, 3}, {pxW - 2, 3}, {1, pxH - 8}, {2, pxH - 8}}),
				overlayDots(f2, fxCyan, [][2]int{{2, 2}, {3, 2}, {pxW - 3, pxH - 6}, {pxW - 2, pxH - 6}}),
				overlayDots(f0, fxGold, [][2]int{{pxW - 4, 5}, {pxW - 3, 5}, {2, pxH - 10}, {3, pxH - 10}}),
			),
			sprite.StateWaitingApproval: makeAnim(3, sprite.ColorWarning,
				overlayDots(f3, fxGold, [][2]int{{pxW - 5, 1}, {pxW - 5, 2}, {pxW - 5, 3}, {pxW - 5, 5}}),
				overlayDots(f0, fxGold, [][2]int{{pxW - 5, 2}, {pxW - 5, 3}, {pxW - 5, 4}, {pxW - 5, 6}}),
				overlayDots(f3, fxGold, [][2]int{{pxW - 5, 1}, {pxW - 5, 2}, {pxW - 5, 3}, {pxW - 5, 5}}),
				f0,
			),
			sprite.StateError: makeAnim(4, sprite.ColorError,
				overlayDots(shiftGrid(f2, -1, 0), fxRed, [][2]int{{2, 4}, {3, 3}, {pxW - 3, 4}}),
				overlayDots(shiftGrid(f2, 1, 0), fxRed, [][2]int{{1, 6}, {pxW - 3, 2}, {pxW - 2, 3}}),
				overlayDots(shiftGrid(f0, -1, 0), fxRed, [][2]int{{2, 4}, {pxW - 3, 4}}),
				overlayDots(f0, fxRed, [][2]int{{3, 3}, {pxW - 4, 3}}),
			),
			sprite.StateSleeping: makeAnim(1, sprite.ColorMuted,
				overlayDots(f1, fxCyan, [][2]int{{pxW - 6, 6}, {pxW - 5, 6}, {pxW - 5, 7}, {pxW - 4, 7}}),
				overlayDots(f1, fxCyan, [][2]int{{pxW - 4, 3}, {pxW - 3, 3}, {pxW - 4, 4}, {pxW - 6, 7}}),
				overlayDots(f1, fxCyan, [][2]int{{pxW - 3, 1}, {pxW - 2, 1}, {pxW - 3, 2}, {pxW - 5, 4}}),
				f1,
			),
		}
	}

	f0 := baseGrids[0]
	f1 := shiftGrid(f0, 0, -1)
	if len(baseGrids) >= 2 {
		f1 = baseGrids[1]
	}
	fLeft := shiftGrid(f0, -1, 0)
	fRight := shiftGrid(f0, 1, 0)

	return map[sprite.BuddyState]sprite.StateAnimation{
		sprite.StateIdle: makeAnim(2, sprite.ColorAccent,
			f0,
			f0,
			f1,
			f0,
		),
		sprite.StateThinking: makeAnim(3, sprite.ColorAccent,
			overlayDots(f0, fxCyan, [][2]int{{pxW - 4, 2}}),
			overlayDots(f0, fxCyan, [][2]int{{pxW - 4, 2}, {pxW - 2, 1}}),
			overlayDots(f1, fxCyan, [][2]int{{pxW - 3, 1}, {pxW - 1, 0}}),
			overlayDots(f0, fxCyan, [][2]int{{pxW - 5, 2}}),
		),
		sprite.StateWorking: makeAnim(5, sprite.ColorSuccess,
			overlayDots(f0, fxCyan, [][2]int{{1, 2}, {pxW - 2, 3}}),
			overlayDots(f1, fxGold, [][2]int{{2, 1}, {pxW - 3, 2}}),
			overlayDots(f0, fxCyan, [][2]int{{pxW - 2, 1}, {1, 4}}),
			overlayDots(f1, fxGold, [][2]int{{3, 2}, {pxW - 2, 4}}),
		),
		sprite.StateSubagentsRunning: makeAnim(6, sprite.ColorSuccess,
			overlayDots(f1, fxCyan, [][2]int{{1, 2}, {2, 2}, {pxW - 2, pxH - 4}, {pxW - 3, pxH - 4}}),
			overlayDots(f0, fxGold, [][2]int{{pxW - 3, 2}, {pxW - 2, 2}, {1, pxH - 4}, {2, pxH - 4}}),
			overlayDots(f1, fxCyan, [][2]int{{2, 1}, {3, 1}, {pxW - 3, pxH - 3}, {pxW - 2, pxH - 3}}),
			overlayDots(f0, fxGold, [][2]int{{pxW - 4, 1}, {pxW - 3, 1}, {2, pxH - 3}, {3, pxH - 3}}),
		),
		sprite.StateWaitingApproval: makeAnim(4, sprite.ColorWarning,
			overlayDots(f0, fxGold, [][2]int{{pxW / 2, 0}, {pxW / 2, 1}, {pxW / 2, 3}}),
			overlayDots(f1, fxGold, [][2]int{{pxW / 2, 0}, {pxW / 2, 1}, {pxW / 2, 2}, {pxW / 2, 4}}),
			overlayDots(f0, fxGold, [][2]int{{pxW / 2, 0}, {pxW / 2, 1}, {pxW / 2, 3}}),
			f0,
		),
		sprite.StateError: makeAnim(5, sprite.ColorError,
			overlayDots(fLeft, fxRed, [][2]int{{1, 1}, {pxW - 2, 1}}),
			overlayDots(fRight, fxRed, [][2]int{{2, 2}, {pxW - 3, 2}}),
			overlayDots(fLeft, fxRed, [][2]int{{1, 2}, {pxW - 2, 3}}),
			overlayDots(f0, fxRed, [][2]int{{pxW/2 - 1, 1}, {pxW/2 + 1, 1}}),
		),
		sprite.StateSleeping: makeAnim(2, sprite.ColorMuted,
			f0,
			overlayDots(f0, fxCyan, [][2]int{{pxW - 4, 2}, {pxW - 3, 2}, {pxW - 3, 3}, {pxW - 2, 3}}),
			overlayDots(f0, fxCyan, [][2]int{{pxW - 3, 0}, {pxW - 2, 0}, {pxW - 2, 1}, {pxW - 1, 1}}),
			f0,
		),
	}
}

func shiftGrid(grid []string, dx, dy int) []string {
	h := len(grid)
	if h == 0 {
		return nil
	}
	w := len(grid[0])
	out := make([]string, h)
	for y := 0; y < h; y++ {
		buf := make([]byte, w)
		srcY := y - dy
		for x := 0; x < w; x++ {
			srcX := x - dx
			if srcY >= 0 && srcY < h && srcX >= 0 && srcX < w {
				buf[x] = grid[srcY][srcX]
			} else {
				buf[x] = '.'
			}
		}
		out[y] = string(buf)
	}
	return out
}

func overlayDots(grid []string, key byte, pts [][2]int) []string {
	if key == '.' || len(grid) == 0 {
		return grid
	}
	h := len(grid)
	w := len(grid[0])
	out := make([]string, h)
	copy(out, grid)
	for _, p := range pts {
		x, y := p[0], p[1]
		if x >= 0 && x < w && y >= 0 && y < h && out[y][x] == '.' {
			b := []byte(out[y])
			b[x] = key
			out[y] = string(b)
		}
	}
	return out
}

func parseHexRGB(hex string) (rgbColor, error) {
	if len(hex) != 7 || hex[0] != '#' {
		return rgbColor{}, fmt.Errorf("invalid hex color %q", hex)
	}
	r, err1 := strconv.ParseUint(hex[1:3], 16, 8)
	g, err2 := strconv.ParseUint(hex[3:5], 16, 8)
	b, err3 := strconv.ParseUint(hex[5:7], 16, 8)
	if err1 != nil || err2 != nil || err3 != nil {
		return rgbColor{}, fmt.Errorf("invalid hex color %q", hex)
	}
	return rgbColor{uint8(r), uint8(g), uint8(b)}, nil
}

func rgbDist(a, b rgbColor) float64 {
	dr := float64(a.R) - float64(b.R)
	dg := float64(a.G) - float64(b.G)
	db := float64(a.B) - float64(b.B)
	return math.Sqrt(dr*dr + dg*dg + db*db)
}

func normalizeSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteByte('_')
		}
		if b.Len() >= 32 {
			break
		}
	}
	res := strings.Trim(b.String(), "_-")
	if res == "" {
		return "forged_creature"
	}
	return res
}

func normalizeLocomotion(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "walker", "flier", "swimmer", "phaser", "rooted":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "walker"
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
