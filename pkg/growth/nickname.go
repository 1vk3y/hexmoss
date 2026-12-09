package growth

import (
	"fmt"
	"strings"
)

const (
	// MaxNicknameDisplayWidth limits nickname visual width to 12 narrow columns
	// (up to 6 CJK ideographs or 12 ASCII letters/digits), preventing pill overflow.
	MaxNicknameDisplayWidth = 12
)

// ValidateNickname sanitizes and validates a user-chosen creature nickname.
// An empty string (after trimming outer ASCII spaces) is allowed and means
// "clear custom nickname and restore the default species name".
//
// Allowed characters (strictly bounded against rare glyphs, Zalgo combining
// marks, zero-width/bidi spoofing, emojis, and terminal/pill visual overflow):
//   - ASCII letters: A-Z, a-z (width 1)
//   - ASCII digits: 0-9 (width 1)
//   - Common CJK Unified Ideographs: U+4E00..U+9FFF (width 2)
//   - Safe separators: '-', '_', '·' (U+00B7), single ASCII space ' ' (width 1)
func ValidateNickname(raw string) (string, error) {
	// Reject non-ASCII whitespace or control chars before trimming so sneaky
	// full-width spaces (U+3000), NBSP (U+00A0), newlines, or tabs fail loudly.
	for _, r := range raw {
		if r == '\n' || r == '\r' || r == '\t' {
			return "", fmt.Errorf("昵称不能包含换行或制表符 / nickname cannot contain newlines or tabs")
		}
	}
	trimmed := strings.Trim(raw, " ")
	if trimmed == "" {
		return "", nil
	}

	width := 0
	hasContent := false
	prevSpace := false
	for _, r := range trimmed {
		switch {
		case (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			width += 1
			hasContent = true
			prevSpace = false
		case r >= 0x4E00 && r <= 0x9FFF:
			width += 2
			hasContent = true
			prevSpace = false
		case r == '-' || r == '_' || r == '\u00B7':
			width += 1
			prevSpace = false
		case r == ' ':
			if prevSpace {
				return "", fmt.Errorf("昵称不能包含连续空格 / nickname cannot contain consecutive spaces")
			}
			width += 1
			prevSpace = true
		default:
			return "", fmt.Errorf("包含不支持的字符 %q（仅支持常用汉字、英文字母、数字及 - _ · 空格）/ unsupported character %q (only CJK, A-Z, 0-9, and - _ · space are allowed)", string(r), string(r))
		}
		if width > MaxNicknameDisplayWidth {
			return "", fmt.Errorf("昵称过长（当前视觉宽度超出上限 %d：最多 6 个汉字或 12 个英文/数字）/ nickname too long (max visual width %d: up to 6 CJK chars or 12 ASCII chars)", MaxNicknameDisplayWidth, MaxNicknameDisplayWidth)
		}
	}

	if !hasContent {
		return "", fmt.Errorf("昵称至少需要包含 1 个汉字、字母或数字 / nickname must include at least one letter, digit, or CJK character")
	}
	return trimmed, nil
}
