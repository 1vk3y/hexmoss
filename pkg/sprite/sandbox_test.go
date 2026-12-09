package sprite

import "testing"

func TestValidateRawLineRejectsInjections(t *testing.T) {
	malicious := []struct {
		name  string
		input string
	}{
		{"CSI color", "\x1b[31mred\x1b[0m"},
		{"CSI clear screen", "\x1b[2Jhello"},
		{"OSC title BEL", "\x1b]0;pwned\x07ok"},
		{"OSC clipboard ST", "\x1b]52;c;SGVsbG8=\x1b\\ok"},
		{"DCS sequence", "\x1bP1$r\x1b\\ok"},
		{"APC sequence", "\x1b_Gi=1\x1b\\ok"},
		{"raw ESC", "abc\x1bdef"},
		{"NUL C0", "abc\x00def"},
		{"CR C0", "abc\rdef"},
		{"LF C0", "abc\ndef"},
		{"TAB C0", "abc\tdef"},
		{"BEL C0", "abc\x07def"},
		{"DEL", "abc\x7fdef"},
		{"8-bit CSI C1", "abc\u009b31mdef"},
		{"8-bit OSC C1", "abc\u009d0;title\u009cdef"},
		{"Bidi RLO", "abc\u202edef"},
		{"Bidi LRE", "abc\u202adef"},
		{"Bidi isolate LRI", "abc\u2066def"},
		{"Bidi isolate PDI", "abc\u2069def"},
		{"LRM", "abc\u200edef"},
		{"RLM", "abc\u200fdef"},
		{"ZWSP", "abc\u200bdef"},
		{"BOM", "\ufeffhello"},
		{"invalid UTF-8", string([]byte{0xff, 0xfe, 'a'})},
	}

	for _, tc := range malicious {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateRawLine(tc.input); err == nil {
				t.Fatalf("ValidateRawLine(%q) unexpectedly succeeded", tc.input)
			}
		})
	}

	safe := []string{
		"hello world 123!",
		`  /|  --  |\  `,
		"中文字符",
		"cafe\u0301",
	}
	for _, s := range safe {
		if err := ValidateRawLine(s); err != nil {
			t.Fatalf("ValidateRawLine(%q) failed on safe string: %v", s, err)
		}
	}
}

func TestSanitizeLineStripsEscapeAndControls(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"CSI color", "\x1b[31;1mhello\x1b[0m", "hello"},
		{"CSI cursor move", "ab\x1b[10;20Hcd", "abcd"},
		{"OSC BEL", "\x1b]0;evil-title\x07clean", "clean"},
		{"OSC ST", "\x1b]52;c;AAAA\x1b\\clean", "clean"},
		{"DCS ST", "pre\x1bP+q544e\x1b\\post", "prepost"},
		{"APC ST", "pre\x1b_abc\x1b\\post", "prepost"},
		{"8-bit CSI", "hi\u009b31mthere\u009b0m", "hithere"},
		{"8-bit OSC", "\u009d0;title\u009cok", "ok"},
		{"C0 and DEL", "a\x00b\rc\nd\te\x7ff", "abcdef"},
		{"Bidi controls", "a\u202eb\u2066c\u200ed\u200fe", "abcde"},
		{"Short ESC sequence", "x\x1b(By\x1b7z", "xyz"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := SanitizeLine(tc.input)
			if got != tc.want {
				t.Fatalf("SanitizeLine(%q) = %q, want %q", tc.input, got, tc.want)
			}
			if err := ValidateRawLine(got); err != nil {
				t.Fatalf("SanitizeLine output failed ValidateRawLine: %v", err)
			}
		})
	}
}

func TestDisplayWidthAndClampAndPad(t *testing.T) {
	if w := DisplayWidth("hello"); w != 5 {
		t.Fatalf("DisplayWidth(hello) = %d, want 5", w)
	}
	if w := DisplayWidth("中文"); w != 4 {
		t.Fatalf("DisplayWidth(中文) = %d, want 4", w)
	}
	if w := DisplayWidth("A中B"); w != 4 {
		t.Fatalf("DisplayWidth(A中B) = %d, want 4", w)
	}
	if w := DisplayWidth("e\u0301"); w != 1 {
		t.Fatalf("DisplayWidth(combining e+acute) = %d, want 1", w)
	}
	if w := DisplayWidth("🔥"); w != 2 {
		t.Fatalf("DisplayWidth(fire emoji) = %d, want 2", w)
	}

	// Clamping a wide CJK string to odd width 5 must take "中文" (4 cells) + 1 pad space = 5 cells!
	clamped := ClampAndPadLine("中文测试", 5)
	if gotW := DisplayWidth(clamped); gotW != 5 {
		t.Fatalf("ClampAndPadLine(中文测试, 5) width = %d, want 5 (val=%q)", gotW, clamped)
	}
	if clamped != "中文 " {
		t.Fatalf("ClampAndPadLine(中文测试, 5) = %q, want %q", clamped, "中文 ")
	}

	// Sanitizes ANSI before clamping and padding.
	ansiClamped := ClampAndPadLine("\x1b[32mhi\x1b[0m", 6)
	if ansiClamped != "hi    " || DisplayWidth(ansiClamped) != 6 {
		t.Fatalf("ClampAndPadLine ANSI = %q (w=%d), want %q", ansiClamped, DisplayWidth(ansiClamped), "hi    ")
	}

	// Width 0 returns empty string.
	if got := ClampAndPadLine("abc", 0); got != "" {
		t.Fatalf("ClampAndPadLine width 0 = %q, want empty", got)
	}
}

func TestColorAllowlistAndValidateFrameLine(t *testing.T) {
	for _, tok := range AllowedColors() {
		if !IsAllowedColor(tok) {
			t.Fatalf("token %q should be allowed", tok)
		}
		norm, err := NormalizeColor(tok)
		if err != nil || norm != tok {
			t.Fatalf("NormalizeColor(%q) = (%q, %v)", tok, norm, err)
		}
	}
	if norm, err := NormalizeColor(""); err != nil || norm != ColorDefault {
		t.Fatalf("empty color should normalize to default, got (%q, %v)", norm, err)
	}

	badColors := []string{"red", "#ff0000", "\x1b[31m", "ACCENT", "rgb(1,2,3)"}
	for _, bad := range badColors {
		if IsAllowedColor(bad) {
			t.Fatalf("color %q must NOT be allowed", bad)
		}
		if _, err := NormalizeColor(bad); err == nil {
			t.Fatalf("NormalizeColor(%q) should fail", bad)
		}
	}

	// Frame line width bounds: 6 CJK chars = 12 display cells > declared width 10.
	if err := ValidateFrameLine("中文测试超出", 10); err == nil {
		t.Fatalf("expected wide-char overflow error")
	}
	if err := ValidateFrameLine("中文测试", 10); err != nil {
		t.Fatalf("expected 4 CJK chars (8 cells) to fit width 10, got %v", err)
	}
	if err := ValidateFrameLine("ok", MaxBoxWidth+1); err == nil {
		t.Fatalf("expected error for declaredWidth > MaxBoxWidth")
	}
}
