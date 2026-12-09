package forge

import (
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/1vk3y/nyxo/pkg/sprite"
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
// validated, creator-signed Nyxo pixel species JSON pack.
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
		maxCols = 24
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

		framesRGBA, err := loadAndSliceImage(stIn.ImagePath, opts.StripFrames)
		if err != nil {
			return nil, fmt.Errorf("stage %d (%s): %w", stageNum, stIn.ImagePath, err)
		}

		pal, baseGrids, err := quantizeFramesToGrid(framesRGBA, pxW, pxH, maxCols, bgMode, tol)
		if err != nil {
			return nil, fmt.Errorf("stage %d pixelize: %w", stageNum, err)
		}

		// Reserve 3 subtle FX spark colors if palette still has headroom (<= 32 total).
		fxCyan := reservePaletteColor(pal, "#4CE0C5")
		fxGold := reservePaletteColor(pal, "#FFD166")
		fxRed := reservePaletteColor(pal, "#FF5A73")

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

func loadAndSliceImage(path string, stripFrames int) ([]*image.NRGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode image (PNG/JPEG): %w", err)
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("empty image dimensions %dx%d", w, h)
	}
	if stripFrames <= 1 || stripFrames > 8 || w < stripFrames*4 {
		return []*image.NRGBA{toNRGBA(img, b)}, nil
	}
	frameW := w / stripFrames
	var out []*image.NRGBA
	for i := 0; i < stripFrames; i++ {
		sub := image.Rect(b.Min.X+i*frameW, b.Min.Y, b.Min.X+(i+1)*frameW, b.Max.Y)
		out = append(out, toNRGBA(img, sub))
	}
	return out, nil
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
}

func quantizeFramesToGrid(frames []*image.NRGBA, pxW, pxH, maxColors int, bgMode string, tol int) (map[string]string, [][]string, error) {
	// Clean backgrounds and compute shared tight bounding box across frames for steady registration.
	minX, minY := math.MaxInt32, math.MaxInt32
	maxX, maxY := -1, -1
	for _, fr := range frames {
		removeBackground(fr, bgMode, tol)
		w, h := fr.Bounds().Dx(), fr.Bounds().Dy()
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if fr.NRGBAAt(x, y).A >= 128 {
					if x < minX {
						minX = x
					}
					if x > maxX {
						maxX = x
					}
					if y < minY {
						minY = y
					}
					if y > maxY {
						maxY = y
					}
				}
			}
		}
	}
	if maxX < minX || maxY < minY {
		return nil, nil, fmt.Errorf("image contains no visible opaque pixels after background removal")
	}

	cropW := maxX - minX + 1
	cropH := maxY - minY + 1

	// Fit inside (pxW - 2) x (pxH - 2) preserving aspect ratio so sprites never clip or stretch.
	availW := float64(maxInt(4, pxW-2))
	availH := float64(maxInt(4, pxH-2))
	scale := math.Min(availW/float64(cropW), availH/float64(cropH))
	dstW := maxInt(1, int(math.Round(float64(cropW)*scale)))
	dstH := maxInt(1, int(math.Round(float64(cropH)*scale)))
	if dstW > pxW {
		dstW = pxW
	}
	if dstH > pxH {
		dstH = pxH
	}
	offX := (pxW - dstW) / 2
	offY := pxH - dstH - 1 // anchor neatly 1px above bottom edge for clean ground/ledge stance!
	if offY < 0 {
		offY = 0
	}

	// Resample each frame to an RGB + opaque mask grid using crisp real-color cell sampling.
	type cell struct {
		opaque bool
		col    rgbColor
	}
	sampledFrames := make([][][]cell, len(frames))
	var allOpaque []rgbColor

	for fIdx, fr := range frames {
		grid := make([][]cell, pxH)
		for y := 0; y < pxH; y++ {
			grid[y] = make([]cell, pxW)
		}
		for dy := 0; dy < dstH; dy++ {
			sy0 := minY + int(math.Floor(float64(dy)*float64(cropH)/float64(dstH)))
			sy1 := minY + int(math.Ceil(float64(dy+1)*float64(cropH)/float64(dstH)))
			if sy1 <= sy0 {
				sy1 = sy0 + 1
			}
			if sy1 > maxY+1 {
				sy1 = maxY + 1
			}
			for dx := 0; dx < dstW; dx++ {
				sx0 := minX + int(math.Floor(float64(dx)*float64(cropW)/float64(dstW)))
				sx1 := minX + int(math.Ceil(float64(dx+1)*float64(cropW)/float64(dstW)))
				if sx1 <= sx0 {
					sx1 = sx0 + 1
				}
				if sx1 > maxX+1 {
					sx1 = maxX + 1
				}

				total := 0
				var samples []rgbColor
				var sumR, sumG, sumB int
				for sy := sy0; sy < sy1; sy++ {
					for sx := sx0; sx < sx1; sx++ {
						total++
						p := fr.NRGBAAt(sx, sy)
						if p.A >= 128 {
							c := rgbColor{p.R, p.G, p.B}
							samples = append(samples, c)
							sumR += int(c.R)
							sumG += int(c.G)
							sumB += int(c.B)
						}
					}
				}
				if total == 0 || float64(len(samples))/float64(total) < 0.35 {
					continue
				}
				avg := rgbColor{
					R: uint8(sumR / len(samples)),
					G: uint8(sumG / len(samples)),
					B: uint8(sumB / len(samples)),
				}
				// Snap to closest actual pixel in cell to avoid washed-out edge blending.
				best := samples[0]
				bestD := rgbDist(best, avg)
				for _, s := range samples[1:] {
					if d := rgbDist(s, avg); d < bestD {
						bestD = d
						best = s
					}
				}
				grid[offY+dy][offX+dx] = cell{opaque: true, col: best}
				allOpaque = append(allOpaque, best)
			}
		}
		sampledFrames[fIdx] = grid
	}

	if len(allOpaque) == 0 {
		return nil, nil, fmt.Errorf("resampled grid produced zero opaque pixels")
	}

	// Quantize opaque colors into <= maxColors palette entries via median cut.
	paletteColors := medianCutQuantize(allOpaque, maxColors)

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

	pixelGrids := make([][]string, len(sampledFrames))
	for fIdx, grid := range sampledFrames {
		rows := make([]string, pxH)
		for y := 0; y < pxH; y++ {
			buf := make([]byte, pxW)
			for x := 0; x < pxW; x++ {
				if !grid[y][x].opaque {
					buf[x] = '.'
					continue
				}
				bestIdx := 0
				bestD := rgbDist(grid[y][x].col, paletteColors[0])
				for i := 1; i < len(paletteColors); i++ {
					if d := rgbDist(grid[y][x].col, paletteColors[i]); d < bestD {
						bestD = d
						bestIdx = i
					}
				}
				buf[x] = colorToKey[bestIdx]
			}
			rows[y] = string(buf)
		}
		pixelGrids[fIdx] = rows
	}

	return paletteMap, pixelGrids, nil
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
	f0 := baseGrids[0]
	f1 := shiftGrid(f0, 0, -1)
	if len(baseGrids) >= 2 {
		f1 = baseGrids[1]
	}
	fLeft := shiftGrid(f0, -1, 0)
	fRight := shiftGrid(f0, 1, 0)
	if len(baseGrids) >= 4 {
		fLeft = baseGrids[2]
		fRight = baseGrids[3]
	}

	makeAnim := func(fps int, col string, grids ...[]string) sprite.StateAnimation {
		frames := make([]sprite.Frame, 0, len(grids))
		for _, g := range grids {
			frames = append(frames, sprite.Frame{Color: col, Pixels: g})
		}
		return sprite.StateAnimation{FPS: fps, Frames: frames}
	}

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
