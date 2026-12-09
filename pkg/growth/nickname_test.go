package growth

import "testing"

func TestValidateNickname(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"小火", "小火"},
		{"星电小龙宝贝", "星电小龙宝贝"},           // 6 CJK = width 12
		{"CyberFox_01", "CyberFox_01"}, // 11 ASCII = width 11
		{"Nova-1234567", "Nova-1234567"},
		{"  火苗·01  ", "火苗·01"}, // trimmed outer ASCII space, 2+2+1+1+1 = 7
		{"Neo Cat", "Neo Cat"},
	}
	for _, tc := range valid {
		got, err := ValidateNickname(tc.in)
		if err != nil {
			t.Errorf("ValidateNickname(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("ValidateNickname(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"星电小龙宝贝啊",        // 7 CJK = width 14 > 12
		"TooLongNick13",  // 13 ASCII > 12
		"火苗123456789",    // 4 + 9 = 13 > 12
		"🔥火苗",            // emoji rejected
		"a\u0308b",       // combining mark / Zalgo rejected
		"zero\u200Bwid",  // zero-width space rejected
		"rtl\u202Eabc",   // bidi override rejected
		"rare\U00020000", // CJK Extension B rejected
		"full\u3000sp",   // full-width ideographic space rejected
		"two  spaces",    // consecutive spaces rejected
		"---",            // punctuation only rejected
		"line\nbreak",    // newline rejected
		"\x1b[31mred",    // ANSI escape rejected
	}
	for _, raw := range invalid {
		if got, err := ValidateNickname(raw); err == nil {
			t.Errorf("ValidateNickname(%q) succeeded with %q, expected error", raw, got)
		}
	}
}
