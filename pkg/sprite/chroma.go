package sprite

import "math"

// ApplyChromaHueShift deterministically shifts a palette color's hue by degrees
// (mod 360) for Chroma-variant creatures obtained via signed trades.
//
// Very dark outlines (luma < 45), near-white specular highlights (luma > 235
// with low RGB chroma spread), and neutral grays are preserved so pixel
// silhouettes and eye glints remain razor-sharp on dark and light backdrops.
func ApplyChromaHueShift(c RGB, degrees int) RGB {
	if c.Transparent {
		return c
	}
	deg := ((degrees % 360) + 360) % 360
	if deg == 0 {
		return c
	}
	luma := c.Luminance()
	if luma < 45 {
		return c
	}
	r := float64(c.R) / 255.0
	g := float64(c.G) / 255.0
	b := float64(c.B) / 255.0
	rgbChroma := math.Max(r, math.Max(g, b)) - math.Min(r, math.Min(g, b))
	if luma > 235 && rgbChroma < 0.15 {
		return c
	}
	if rgbChroma < 0.06 {
		return c
	}

	h, s, l := rgbToHSL(c)
	h = math.Mod(h+float64(deg)/360.0, 1.0)
	if h < 0 {
		h += 1.0
	}
	// Gentle cyber-prism vibrancy boost while capping extreme clipping.
	if s >= 0.12 && s < 0.90 {
		s = math.Min(0.92, s+0.08)
	}
	return hslToRGB(h, s, l)
}

// ChromaPalette returns a Chroma hue-shifted copy of palette.
func ChromaPalette(palette map[rune]RGB, degrees int) map[rune]RGB {
	if len(palette) == 0 {
		return nil
	}
	out := make(map[rune]RGB, len(palette))
	for k, v := range palette {
		out[k] = ApplyChromaHueShift(v, degrees)
	}
	return out
}
