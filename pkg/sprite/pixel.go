package sprite

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ColorScheme selects dark or light terminal background adaptation (matching agy's colorScheme).
type ColorScheme string

const (
	ColorSchemeDark  ColorScheme = "dark"
	ColorSchemeLight ColorScheme = "light"
)

// IsValid reports whether cs is a supported ColorScheme.
func (cs ColorScheme) IsValid() bool {
	return cs == ColorSchemeDark || cs == ColorSchemeLight
}

// ParseColorScheme parses a color scheme name ("dark" or "light").
func ParseColorScheme(raw string) (ColorScheme, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "dark":
		return ColorSchemeDark, nil
	case "light":
		return ColorSchemeLight, nil
	default:
		return "", fmt.Errorf("invalid color scheme %q (expected dark or light)", raw)
	}
}

// RenderMode selects how a theme's frames are represented and rendered.
const (
	RenderModeText  = "text"
	RenderModePixel = "pixel"
)

// Pixel-sprite sandbox limits. Each pair of vertical pixels compiles into one
// terminal row using Unicode half-block glyphs (▀, ▄, █).
const (
	MaxPixelWidth    = MaxBoxWidth
	MaxPixelHeight   = MaxBoxHeight * 2
	MaxPaletteColors = 32
)

// RGB represents a validated 24-bit TrueColor palette entry or transparency.
type RGB struct {
	R           uint8
	G           uint8
	B           uint8
	Transparent bool
}

// Equal reports whether c and other represent the same color (or both transparent).
func (c RGB) Equal(other RGB) bool {
	if c.Transparent && other.Transparent {
		return true
	}
	if c.Transparent != other.Transparent {
		return false
	}
	return c.R == other.R && c.G == other.G && c.B == other.B
}

// Hex formats c as #RRGGBB, or "transparent" when c.Transparent is true.
func (c RGB) Hex() string {
	if c.Transparent {
		return "transparent"
	}
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// Luminance returns the perceptual brightness in [0, 255].
func (c RGB) Luminance() uint8 {
	if c.Transparent {
		return 0
	}
	// Rec. 709 luma approximation.
	return uint8((2126*int(c.R) + 7152*int(c.G) + 722*int(c.B)) / 10000)
}

// ParsePaletteColor validates a declarative pixel-palette color string.
// Accepted values are "", "transparent", "none", or a strict 6-digit hex color
// "#RRGGBB". Any ANSI escape sequence or non-hex string is rejected.
func ParsePaletteColor(raw string) (RGB, error) {
	if err := ValidateRawLine(raw); err != nil {
		return RGB{}, fmt.Errorf("invalid palette color: %w", err)
	}
	s := strings.TrimSpace(raw)
	switch strings.ToLower(s) {
	case "", "transparent", "none":
		return RGB{Transparent: true}, nil
	}
	if len(s) != 7 || s[0] != '#' {
		return RGB{}, fmt.Errorf("palette color %q must be \"transparent\" or #RRGGBB", raw)
	}
	rv, err := strconv.ParseUint(s[1:3], 16, 8)
	if err != nil {
		return RGB{}, fmt.Errorf("invalid red channel in palette color %q", raw)
	}
	gv, err := strconv.ParseUint(s[3:5], 16, 8)
	if err != nil {
		return RGB{}, fmt.Errorf("invalid green channel in palette color %q", raw)
	}
	bv, err := strconv.ParseUint(s[5:7], 16, 8)
	if err != nil {
		return RGB{}, fmt.Errorf("invalid blue channel in palette color %q", raw)
	}
	return RGB{R: uint8(rv), G: uint8(gv), B: uint8(bv)}, nil
}

// ValidatePalette validates a theme's declarative color palette and compiles it
// into a rune -> RGB lookup table. Keys must be single printable ASCII bytes.
// Space (' ') and dot ('.') default to transparent unless explicitly defined.
func ValidatePalette(raw map[string]string) (map[rune]RGB, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("pixel theme must define a non-empty palette")
	}
	if len(raw) > MaxPaletteColors {
		return nil, fmt.Errorf("palette defines %d entries (max %d)", len(raw), MaxPaletteColors)
	}
	out := make(map[rune]RGB, len(raw)+2)
	for k, v := range raw {
		if len(k) != 1 {
			return nil, fmt.Errorf("palette key %q must be a single ASCII character", k)
		}
		b := k[0]
		if b < 0x20 || b > 0x7E {
			return nil, fmt.Errorf("palette key 0x%02X must be printable ASCII [0x20..0x7E]", b)
		}
		c, err := ParsePaletteColor(v)
		if err != nil {
			return nil, fmt.Errorf("palette[%q]: %w", k, err)
		}
		out[rune(b)] = c
	}
	if _, ok := out['.']; !ok {
		out['.'] = RGB{Transparent: true}
	}
	if _, ok := out[' ']; !ok {
		out[' '] = RGB{Transparent: true}
	}
	return out, nil
}

// ValidatePixelGrid strictly validates a 2D pixel grid against declared dimensions
// and the compiled palette. Every character must be an ASCII key present in palette.
func ValidatePixelGrid(pixels []string, palette map[rune]RGB, width, pixelHeight int) error {
	if width < 1 || width > MaxPixelWidth {
		return fmt.Errorf("pixel width %d out of bounds [1, %d]", width, MaxPixelWidth)
	}
	if pixelHeight < 2 || pixelHeight > MaxPixelHeight || pixelHeight%2 != 0 {
		return fmt.Errorf("pixel height %d must be an even integer in [2, %d]", pixelHeight, MaxPixelHeight)
	}
	if len(pixels) != pixelHeight {
		return fmt.Errorf("pixel grid has %d rows (expected %d)", len(pixels), pixelHeight)
	}
	for y, row := range pixels {
		if err := ValidateRawLine(row); err != nil {
			return fmt.Errorf("pixel row %d: %w", y, err)
		}
		if len(row) != width {
			return fmt.Errorf("pixel row %d has length %d (expected %d)", y, len(row), width)
		}
		for x := 0; x < len(row); x++ {
			b := row[x]
			if b < 0x20 || b > 0x7E {
				return fmt.Errorf("pixel row %d col %d contains non-ASCII byte 0x%02X", y, x, b)
			}
			if _, ok := palette[rune(b)]; !ok {
				return fmt.Errorf("pixel row %d col %d references undefined palette key %q", y, x, string(b))
			}
		}
	}
	return nil
}

// CompilePixelGrid resolves a validated pixel grid into a [pixelHeight][width]RGB matrix.
func CompilePixelGrid(pixels []string, palette map[rune]RGB, width, pixelHeight int) [][]RGB {
	grid := make([][]RGB, pixelHeight)
	for y := 0; y < pixelHeight; y++ {
		row := make([]RGB, width)
		var src string
		if y < len(pixels) {
			src = pixels[y]
		}
		for x := 0; x < width; x++ {
			if x < len(src) {
				if c, ok := palette[rune(src[x])]; ok {
					row[x] = c
					continue
				}
			}
			row[x] = RGB{Transparent: true}
		}
		grid[y] = row
	}
	return grid
}

// AdaptColorForScheme perceptually balances saturation and contrast so pixel
// sprites remain tasteful, crisp, and legible on both Dark and Light terminals:
//   - Both modes: cap harsh neon saturation so palettes stay cohesive and easy
//     on the eyes across long CLI sessions.
//   - Light mode: preserves bright white/cream interiors (speech bubbles, eye
//     catchlights, flame cores) and soft beige/skin surfaces while deepening
//     high-chroma bright yellows/cyans/pastels just enough to hold crisp
//     contrast on light backgrounds (#F7F8FC / #FFFFFF).
func AdaptColorForScheme(c RGB, scheme ColorScheme) RGB {
	if c.Transparent {
		return c
	}
	r := float64(c.R) / 255.0
	g := float64(c.G) / 255.0
	b := float64(c.B) / 255.0
	chroma := math.Max(r, math.Max(g, b)) - math.Min(r, math.Min(g, b))
	h, s, l := rgbToHSL(c)

	// Gently rein in extreme neon saturation in both Dark and Light modes.
	if chroma > 0.25 && s > 0.80 {
		s = 0.80 + (s-0.80)*0.25
	}

	if scheme == ColorSchemeLight {
		switch {
		case l >= 0.90:
			// Preserve white / warm-white interiors (bubble fills, eye glints, flame hearts).
			return hslToRGB(h, s, l)
		case chroma >= 0.30 && l > 0.56:
			// Bright chromatic accents (yellows, cyans, mints, sky blues): deepen
			// moderately so sparks, highlights, and approval rims pop cleanly on light bg.
			l = 0.48 + (l-0.56)*0.52
		case chroma >= 0.12 && chroma < 0.30 && l > 0.68:
			// Soft warm surfaces (retro mouse beige, skin tones, blush): very light
			// deepening so they keep their warm pastel identity while staying crisp.
			l = l - 0.06
		case chroma < 0.12 && l > 0.58 && l < 0.90:
			// Neutral pale grays / smoke wisps: nudge slightly darker for visibility.
			l = l * 0.82
		}
	} else {
		// Dark mode: keep highlights crisp while slightly softening midtone glare.
		if chroma > 0.35 && l > 0.40 && l < 0.80 && s > 0.78 {
			s = 0.78 + (s-0.78)*0.30
		}
	}

	return hslToRGB(h, s, l)
}

// AdaptPaletteForScheme returns a scheme-adapted copy of palette.
func AdaptPaletteForScheme(palette map[rune]RGB, scheme ColorScheme) map[rune]RGB {
	if len(palette) == 0 {
		return nil
	}
	out := make(map[rune]RGB, len(palette))
	for k, v := range palette {
		out[k] = AdaptColorForScheme(v, scheme)
	}
	return out
}

func rgbToHSL(c RGB) (h, s, l float64) {
	r := float64(c.R) / 255.0
	g := float64(c.G) / 255.0
	b := float64(c.B) / 255.0

	maxV := math.Max(r, math.Max(g, b))
	minV := math.Min(r, math.Min(g, b))
	l = (maxV + minV) / 2.0

	if maxV == minV {
		return 0, 0, l
	}
	d := maxV - minV
	if l > 0.5 {
		s = d / (2.0 - maxV - minV)
	} else {
		s = d / (maxV + minV)
	}
	switch maxV {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6.0
		}
	case g:
		h = (b-r)/d + 2.0
	case b:
		h = (r-g)/d + 4.0
	}
	h /= 6.0
	return h, s, l
}

func hslToRGB(h, s, l float64) RGB {
	clamp01 := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}
	s = clamp01(s)
	l = clamp01(l)

	if s == 0 {
		v := uint8(math.Round(l * 255.0))
		return RGB{R: v, G: v, B: v}
	}
	var q float64
	if l < 0.5 {
		q = l * (1.0 + s)
	} else {
		q = l + s - l*s
	}
	p := 2.0*l - q
	hue2rgb := func(t float64) float64 {
		if t < 0 {
			t += 1.0
		}
		if t > 1 {
			t -= 1.0
		}
		switch {
		case t < 1.0/6.0:
			return p + (q-p)*6.0*t
		case t < 1.0/2.0:
			return q
		case t < 2.0/3.0:
			return p + (q-p)*(2.0/3.0-t)*6.0
		default:
			return p
		}
	}
	r := uint8(math.Round(clamp01(hue2rgb(h+1.0/3.0)) * 255.0))
	g := uint8(math.Round(clamp01(hue2rgb(h)) * 255.0))
	b := uint8(math.Round(clamp01(hue2rgb(h-1.0/3.0)) * 255.0))
	return RGB{R: r, G: g, B: b}
}

// CompileHalfBlockANSIForScheme compiles a validated pixel grid into 24-bit
// TrueColor half-block rows perceptually adapted for scheme (dark or light).
func CompileHalfBlockANSIForScheme(pixels []string, palette map[rune]RGB, width, pixelHeight int, scheme ColorScheme) []string {
	if !scheme.IsValid() {
		scheme = ColorSchemeDark
	}
	adapted := AdaptPaletteForScheme(palette, scheme)
	return CompileHalfBlockANSI(pixels, adapted, width, pixelHeight)
}

// CompileHalfBlockANSI compiles a validated pixel grid into terminal rows using
// 24-bit TrueColor ANSI SGR sequences and Unicode half-blocks (▀, ▄, █) with
// true per-pixel alpha transparency:
//   - (transparent, transparent) -> " " (no background color; floats seamlessly)
//   - (color, transparent)       -> fg=top "▀" (no background color)
//   - (transparent, color)       -> fg=bottom "▄" (no background color)
//   - (colorA, colorA)           -> fg=colorA "█" (solid block; zero subpixel seam)
//   - (colorA, colorB)           -> fg=colorA, bg=colorB "▀"
//
// Every emitted line has exact visible width == width and always resets SGR
// state with \x1b[0m before transparent gaps or end-of-line so color never leaks.
func CompileHalfBlockANSI(pixels []string, palette map[rune]RGB, width, pixelHeight int) []string {
	grid := CompilePixelGrid(pixels, palette, width, pixelHeight)
	termRows := pixelHeight / 2
	out := make([]string, termRows)

	for r := 0; r < termRows; r++ {
		topRow := grid[2*r]
		botRow := grid[2*r+1]

		var b strings.Builder
		b.Grow(width * 20)

		hasFG := false
		hasBG := false
		var curFG, curBG RGB

		resetStyle := func() {
			if hasFG || hasBG {
				b.WriteString("\x1b[0m")
				hasFG = false
				hasBG = false
			}
		}

		for x := 0; x < width; x++ {
			top := topRow[x]
			bot := botRow[x]

			switch {
			case top.Transparent && bot.Transparent:
				resetStyle()
				b.WriteByte(' ')

			case !top.Transparent && bot.Transparent:
				if hasBG {
					resetStyle()
				}
				if !hasFG || !curFG.Equal(top) {
					fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm", top.R, top.G, top.B)
					curFG = top
					hasFG = true
				}
				b.WriteString("▀")

			case top.Transparent && !bot.Transparent:
				if hasBG {
					resetStyle()
				}
				if !hasFG || !curFG.Equal(bot) {
					fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm", bot.R, bot.G, bot.B)
					curFG = bot
					hasFG = true
				}
				b.WriteString("▄")

			case top.Equal(bot):
				if hasBG {
					resetStyle()
				}
				if !hasFG || !curFG.Equal(top) {
					fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm", top.R, top.G, top.B)
					curFG = top
					hasFG = true
				}
				b.WriteString("█")

			default:
				if !hasFG || !curFG.Equal(top) {
					fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm", top.R, top.G, top.B)
					curFG = top
					hasFG = true
				}
				if !hasBG || !curBG.Equal(bot) {
					fmt.Fprintf(&b, "\x1b[48;2;%d;%d;%dm", bot.R, bot.G, bot.B)
					curBG = bot
					hasBG = true
				}
				b.WriteString("▀")
			}
		}
		resetStyle()
		out[r] = b.String()
	}
	return out
}

// CompileHalfBlockPlain compiles a pixel grid into unstyled Unicode half-blocks
// (▀, ▄, █, ▓, ▒, ░, ' ') for NO_COLOR environments and plain-text diagnostics.
func CompileHalfBlockPlain(pixels []string, palette map[rune]RGB, width, pixelHeight int) []string {
	grid := CompilePixelGrid(pixels, palette, width, pixelHeight)
	termRows := pixelHeight / 2
	out := make([]string, termRows)

	for r := 0; r < termRows; r++ {
		topRow := grid[2*r]
		botRow := grid[2*r+1]
		var b strings.Builder
		b.Grow(width * 3)
		for x := 0; x < width; x++ {
			top := topRow[x]
			bot := botRow[x]
			switch {
			case top.Transparent && bot.Transparent:
				b.WriteByte(' ')
			case !top.Transparent && bot.Transparent:
				b.WriteString("▀")
			case top.Transparent && !bot.Transparent:
				b.WriteString("▄")
			default:
				avg := (int(top.Luminance()) + int(bot.Luminance())) / 2
				switch {
				case avg >= 175:
					b.WriteString("█")
				case avg >= 110:
					b.WriteString("▓")
				case avg >= 60:
					b.WriteString("▒")
				default:
					b.WriteString("░")
				}
			}
		}
		out[r] = b.String()
	}
	return out
}
