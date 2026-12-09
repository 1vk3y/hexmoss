package sprite

import "testing"

func TestApplyChromaHueShiftPreservesOutlineHighlightAndRotatesHue(t *testing.T) {
	// Transparent stays transparent.
	if got := ApplyChromaHueShift(RGB{Transparent: true}, 150); !got.Transparent {
		t.Fatalf("expected transparent to stay transparent, got %+v", got)
	}
	// Dark ink outline preserved.
	ink := RGB{R: 15, G: 23, B: 42}
	if got := ApplyChromaHueShift(ink, 180); !got.Equal(ink) {
		t.Fatalf("expected dark outline %+v preserved, got %+v", ink, got)
	}
	// Near-white eye glint preserved.
	white := RGB{R: 250, G: 252, B: 255}
	if got := ApplyChromaHueShift(white, 180); !got.Equal(white) {
		t.Fatalf("expected near-white highlight %+v preserved, got %+v", white, got)
	}
	// Chromatic cyan shifts dramatically at +180 degrees (toward warm orange/coral).
	cyan := RGB{R: 56, G: 189, B: 248}
	shifted := ApplyChromaHueShift(cyan, 180)
	if shifted.Equal(cyan) {
		t.Fatalf("expected chromatic cyan to shift color at +180 deg")
	}
	if shifted.R <= shifted.B {
		t.Fatalf("expected +180 deg shift of cyan to turn warm (R > B), got %+v", shifted)
	}
	// Zero or 360 degree shift is identity.
	if got := ApplyChromaHueShift(cyan, 360); !got.Equal(cyan) {
		t.Fatalf("expected 360 deg shift to be identity, got %+v", got)
	}
	// ChromaPalette returns a shifted copy without mutating source.
	pal := map[rune]RGB{'C': cyan, 'O': ink}
	cp := ChromaPalette(pal, 140)
	if cp['C'].Equal(cyan) || !cp['O'].Equal(ink) {
		t.Fatalf("unexpected ChromaPalette output: %+v", cp)
	}
	if !pal['C'].Equal(cyan) {
		t.Fatalf("ChromaPalette mutated source palette")
	}
}
