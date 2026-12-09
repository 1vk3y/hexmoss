package sprite

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"
)

// Hard safety bounds enforced by the Terminal Buddy rendering sandbox.
// Pixel sprites use half-block rows (2 vertical pixels per terminal row),
// so 32x16 terminal cells unlock up to 32x32 GBA-class pixel-art sprites
// while keeping legacy 22x16 packs 100% compatible.
const (
	MaxBoxWidth           = 32
	MaxBoxHeight          = 16
	MaxFramesPerState     = 24
	MaxStatesPerTheme     = 12
	MaxEvolutionsPerTheme = 6
	MaxThemeFileBytes     = 256 * 1024 // 256 KiB
	MinFPS                = 1
	MaxFPS                = 20
)

// Allowlisted semantic color tokens resolved by the host renderer against colorScheme.
const (
	ColorDefault = "default"
	ColorMuted   = "muted"
	ColorAccent  = "accent"
	ColorSuccess = "success"
	ColorWarning = "warning"
	ColorError   = "error"
)

// widthCond uses a fixed, locale-independent EastAsianWidth=false condition so
// display cell widths are deterministic across environments and goroutines.
var widthCond = &runewidth.Condition{
	EastAsianWidth:     false,
	StrictEmojiNeutral: true,
}

// AllowedColors returns a copy of the allowed semantic color tokens.
func AllowedColors() []string {
	return []string{
		ColorDefault,
		ColorMuted,
		ColorAccent,
		ColorSuccess,
		ColorWarning,
		ColorError,
	}
}

// IsAllowedColor reports whether token is an allowlisted semantic color token.
func IsAllowedColor(token string) bool {
	switch token {
	case ColorDefault, ColorMuted, ColorAccent, ColorSuccess, ColorWarning, ColorError:
		return true
	default:
		return false
	}
}

// NormalizeColor validates a frame color token, defaulting empty string to ColorDefault.
// Raw ANSI escape codes, hex strings, and unrecognized names are rejected.
func NormalizeColor(token string) (string, error) {
	if token == "" {
		return ColorDefault, nil
	}
	if !IsAllowedColor(token) {
		return "", fmt.Errorf("color token %q is not in allowlist (allowed: default, muted, accent, success, warning, error)", token)
	}
	return token, nil
}

// isBidiOrZeroWidthControl reports whether r is a bidirectional override/isolate
// or zero-width formatting control that can spoof or corrupt terminal layout.
func isBidiOrZeroWidthControl(r rune) bool {
	switch {
	case r >= 0x202A && r <= 0x202E: // LRE, RLE, PDF, LRO, RLO
		return true
	case r >= 0x2066 && r <= 0x2069: // LRI, RLI, FSI, PDI
		return true
	case r == 0x200E || r == 0x200F: // LRM, RLM
		return true
	case r == 0x061C: // Arabic Letter Mark
		return true
	case r == 0x200B || r == 0xFEFF: // ZWSP, BOM/ZWNBSP
		return true
	default:
		return false
	}
}

// isForbiddenRune reports whether r is prohibited in sandboxed Terminal Buddy content.
func isForbiddenRune(r rune) bool {
	if r <= 0x1F || r == 0x7F {
		return true
	}
	if r >= 0x80 && r <= 0x9F {
		return true
	}
	return isBidiOrZeroWidthControl(r)
}

// ValidateRawLine strictly rejects invalid UTF-8, ANSI/CSI/OSC/DCS/APC escape
// sequences, C0/DEL/C1 control characters, and bidi/zero-width override controls.
func ValidateRawLine(s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("line contains invalid UTF-8 bytes")
	}
	for i, r := range s {
		if r == 0x1B {
			return fmt.Errorf("line contains raw ESC/ANSI escape sequence at byte %d", i)
		}
		if r <= 0x1F || r == 0x7F {
			return fmt.Errorf("line contains control character U+%04X at byte %d", r, i)
		}
		if r >= 0x80 && r <= 0x9F {
			return fmt.Errorf("line contains C1 control character U+%04X at byte %d", r, i)
		}
		if isBidiOrZeroWidthControl(r) {
			return fmt.Errorf("line contains forbidden bidi/zero-width control U+%04X at byte %d", r, i)
		}
	}
	return nil
}

// StripEscapeSequences removes 7-bit and 8-bit ANSI/VT terminal escape sequences
// (CSI, OSC, DCS, SOS, PM, APC, and short ESC sequences) from s.
func StripEscapeSequences(s string) string {
	var b strings.Builder
	b.Grow(len(s))

	n := len(s)
	i := 0
	for i < n {
		if s[i] == 0x1B {
			i = consume7BitEscape(s, i)
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			i++
			continue
		}
		switch r {
		case 0x9B: // 8-bit CSI
			i = consumeCSIBody(s, i+size)
			continue
		case 0x9D: // 8-bit OSC
			i = consumeStringTerminated(s, i+size, true)
			continue
		case 0x90, 0x98, 0x9E, 0x9F: // 8-bit DCS, SOS, PM, APC
			i = consumeStringTerminated(s, i+size, true)
			continue
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	return b.String()
}

func consume7BitEscape(s string, start int) int {
	n := len(s)
	i := start + 1 // skip ESC
	if i >= n {
		return n
	}
	switch s[i] {
	case '[': // CSI
		return consumeCSIBody(s, i+1)
	case ']': // OSC
		return consumeStringTerminated(s, i+1, true)
	case 'P', 'X', '^', '_': // DCS, SOS, PM, APC
		return consumeStringTerminated(s, i+1, true)
	default:
		// nF sequences: intermediate bytes 0x20-0x2F followed by final 0x30-0x7E
		if s[i] >= 0x20 && s[i] <= 0x2F {
			for i < n && s[i] >= 0x20 && s[i] <= 0x2F {
				i++
			}
			if i < n && s[i] >= 0x30 && s[i] <= 0x7E {
				i++
			}
			return i
		}
		// Standard 2-byte ESC sequence (Fp/Fe/Fs: 0x30-0x7E)
		if s[i] >= 0x30 && s[i] <= 0x7E {
			return i + 1
		}
		return i
	}
}

func consumeCSIBody(s string, i int) int {
	n := len(s)
	for i < n && s[i] >= 0x30 && s[i] <= 0x3F {
		i++
	}
	for i < n && s[i] >= 0x20 && s[i] <= 0x2F {
		i++
	}
	if i < n && s[i] >= 0x40 && s[i] <= 0x7E {
		i++
	}
	return i
}

func consumeStringTerminated(s string, i int, allowBEL bool) int {
	n := len(s)
	for i < n {
		if allowBEL && s[i] == 0x07 {
			return i + 1
		}
		if s[i] == 0x1B && i+1 < n && s[i+1] == '\\' {
			return i + 2
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == 0x9C { // 8-bit ST
			return i + size
		}
		if size == 0 {
			break
		}
		i += size
	}
	return n
}

// SanitizeLine strips all ANSI/VT escape sequences, C0/DEL/C1 control characters,
// invalid UTF-8 bytes, and bidi/zero-width override controls from s.
func SanitizeLine(s string) string {
	stripped := StripEscapeSequences(s)
	var b strings.Builder
	b.Grow(len(stripped))

	for i := 0; i < len(stripped); {
		r, size := utf8.DecodeRuneInString(stripped[i:])
		if r == utf8.RuneError && size == 1 {
			i++
			continue
		}
		if !isForbiddenRune(r) {
			b.WriteRune(r)
		}
		i += size
	}
	return b.String()
}

// DisplayWidth measures the terminal display cell width of s, accounting for
// ASCII (1 cell), East Asian wide CJK characters (2 cells), emojis, and
// zero-width combining marks.
func DisplayWidth(s string) int {
	if s == "" {
		return 0
	}
	total := 0
	gr := uniseg.NewGraphemes(s)
	for gr.Next() {
		total += graphemeDisplayWidth(gr.Str())
	}
	return total
}

func graphemeDisplayWidth(cluster string) int {
	if cluster == "" {
		return 0
	}
	// If the cluster contains an Emoji Presentation selector (U+FE0F) or
	// skin tone / ZWJ sequence with emoji, treat as 2 cells; otherwise
	// delegate to go-runewidth's width calculation.
	w := widthCond.StringWidth(cluster)
	if w > 2 {
		// Multi-rune emoji ZWJ sequences (e.g., family or technologist emoji)
		// render as a single 2-cell glyph in modern terminals.
		if strings.ContainsRune(cluster, 0x200D) {
			return 2
		}
	}
	if w == 1 && strings.ContainsRune(cluster, 0xFE0F) {
		return 2
	}
	return w
}

// TruncateToWidth trims s by whole grapheme clusters so that the returned string
// has DisplayWidth <= maxWidth without splitting wide runes or combining clusters.
func TruncateToWidth(s string, maxWidth int) string {
	if maxWidth <= 0 || s == "" {
		return ""
	}
	var b strings.Builder
	width := 0
	gr := uniseg.NewGraphemes(s)
	for gr.Next() {
		cluster := gr.Str()
		cw := graphemeDisplayWidth(cluster)
		if width+cw > maxWidth {
			break
		}
		b.WriteString(cluster)
		width += cw
	}
	return b.String()
}

// ClampAndPadLine sanitizes s, truncates safely to at most width display cells,
// and pads on the right with ASCII spaces so the returned string has exact
// DisplayWidth == width (or "" when width <= 0).
func ClampAndPadLine(s string, width int) string {
	if width <= 0 {
		return ""
	}
	clean := SanitizeLine(s)
	clamped := TruncateToWidth(clean, width)
	w := DisplayWidth(clamped)
	if w < width {
		return clamped + strings.Repeat(" ", width-w)
	}
	return clamped
}

// ValidateFrameLine validates a single animation frame line in strict mode:
// it rejects any control/escape sequences and rejects lines whose display width
// exceeds declaredWidth (or MaxBoxWidth).
func ValidateFrameLine(s string, declaredWidth int) error {
	if declaredWidth < 1 || declaredWidth > MaxBoxWidth {
		return fmt.Errorf("declared width %d out of bounds [1, %d]", declaredWidth, MaxBoxWidth)
	}
	if err := ValidateRawLine(s); err != nil {
		return err
	}
	w := DisplayWidth(s)
	if w > declaredWidth {
		return fmt.Errorf("line display width %d exceeds declared box width %d", w, declaredWidth)
	}
	return nil
}
