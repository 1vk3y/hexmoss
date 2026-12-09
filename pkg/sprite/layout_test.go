package sprite

import (
	"strings"
	"testing"
)

func TestShouldRenderBoundariesAndSuppression(t *testing.T) {
	cfg := DefaultLayoutConfig() // MinTerminalWidth=115, MinConversationWidth=72, DockPadding=2

	// Disabled always hides.
	if ShouldRender(140, 30, cfg, false) {
		t.Fatalf("ShouldRender must return false when disabled")
	}

	// Exact width boundary: 114 hidden, 115 visible.
	if ShouldRender(114, 30, cfg, true) {
		t.Fatalf("ShouldRender(114, 30) must return false (< MinTerminalWidth 115)")
	}
	if !ShouldRender(115, 30, cfg, true) {
		t.Fatalf("ShouldRender(115, 30) must return true (== MinTerminalWidth 115)")
	}

	// Exact height boundary: boxHeight(8) + 6 = 14 -> 13 hidden, 14 visible.
	if ShouldRender(120, 13, cfg, true) {
		t.Fatalf("ShouldRender(120, 13) must return false (< boxHeight+6)")
	}
	if !ShouldRender(120, 14, cfg, true) {
		t.Fatalf("ShouldRender(120, 14) must return true (== boxHeight+6)")
	}

	// Overlay suppression (/diff, /artifact, /help, /swarm board).
	overlayCfg := cfg
	overlayCfg.OverlayActive = true
	if ShouldRender(160, 40, overlayCfg, true) {
		t.Fatalf("ShouldRender must hide when OverlayActive is true")
	}

	// Inline scrollback protection when RequireAltScreen is enabled.
	inlineCfg := cfg
	inlineCfg.RequireAltScreen = true
	inlineCfg.AltScreen = false
	if ShouldRender(160, 40, inlineCfg, true) {
		t.Fatalf("ShouldRender must hide in inline mode when RequireAltScreen is true")
	}

	// Conversation width guard: termWidth=115, floating gutter=24 (22+2), padding=2 -> leftWidth=89.
	// If MinConversationWidth is raised to 95, dock must hide rather than squeeze conversation.
	tightConvCfg := cfg
	tightConvCfg.MinConversationWidth = 95
	if ShouldRender(115, 30, tightConvCfg, true) {
		t.Fatalf("ShouldRender must hide when leftWidth < MinConversationWidth")
	}
	if !ShouldRender(121, 30, tightConvCfg, true) {
		t.Fatalf("ShouldRender(121, 30) should render when leftWidth==95")
	}
}

func TestComposeConversationViewportRightMarginAndZeroCollision(t *testing.T) {
	eng := NewEngine(NewRegistry())
	eng.SetEnabled(true)
	frame := eng.CurrentFrame()
	dockLines := RenderFloatingDock(frame, false)

	cfg := DefaultLayoutConfig() // DockStyleFloating (borderless)
	termWidth := 120
	viewportHeight := 12

	// Include long ASCII, East Asian wide CJK text, emojis, and raw ANSI attempts
	// to verify zero collision and strict <= termWidth guarantees.
	conv := []string{
		"> Refactor auth middleware and inspect very long lines that exceed the left conversation width threshold cleanly",
		"这是一段包含中文宽字符的长对话内容用于验证右侧 Terminal Buddy 区域绝对不会与左侧文本发生碰撞或溢出终端宽度",
		"🔥🚀 Emoji stress test: 🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥🔥",
		"\x1b[31mInjected ANSI line\x1b[0m followed by normal conversation output",
		"Short reply.",
	}

	// 1. Visible in upper-right margin at termWidth=120.
	out := ComposeConversationViewport(conv, termWidth, viewportHeight, dockLines, frame.Width, cfg, true)
	if len(out) != viewportHeight {
		t.Fatalf("ComposeConversationViewport returned %d rows, want %d", len(out), viewportHeight)
	}

	gutterW := frame.Width + FloatingMarginExtraWidth // 24
	leftW := termWidth - gutterW - cfg.DockPadding

	for i, row := range out {
		if err := ValidateRawLine(row); err != nil {
			t.Fatalf("row %d contains raw control/escape sequence: %v", i, err)
		}
		dw := DisplayWidth(row)
		if dw > termWidth {
			t.Fatalf("row %d DisplayWidth=%d exceeds termWidth=%d: %q", i, dw, termWidth, row)
		}
		if i < len(dockLines) {
			if dw != termWidth {
				t.Fatalf("dock row %d DisplayWidth=%d, want exact %d", i, dw, termWidth)
			}
			// Verify dock art appears strictly on the right side without truncation or corruption.
			if !strings.HasSuffix(row, dockLines[i]) {
				t.Fatalf("row %d missing exact right-side dock content %q\ngot: %q", i, dockLines[i], row)
			}
			// Verify clean padding gap separating left conversation from right dock.
			prefix := strings.TrimSuffix(row, dockLines[i])
			if !strings.HasSuffix(prefix, strings.Repeat(" ", cfg.DockPadding)) {
				t.Fatalf("row %d missing %d-space padding before dock: %q", i, cfg.DockPadding, row)
			}
			leftPart := strings.TrimSuffix(prefix, strings.Repeat(" ", cfg.DockPadding))
			if lw := DisplayWidth(leftPart); lw != leftW {
				t.Fatalf("row %d leftPart DisplayWidth=%d, want %d", i, lw, leftW)
			}
		}
	}

	// 2. Hidden below MinTerminalWidth (114): full-width conversation with ZERO dock residue.
	narrowOut := ComposeConversationViewport(conv, 114, viewportHeight, dockLines, frame.Width, cfg, true)
	for i, row := range narrowOut {
		if dw := DisplayWidth(row); dw > 114 {
			t.Fatalf("narrow row %d DisplayWidth=%d exceeds 114", i, dw)
		}
		if strings.Contains(row, "· idle") {
			t.Fatalf("narrow row %d leaked dock residue when hidden: %q", i, row)
		}
	}

	// 3. Hidden when OverlayActive=true: zero dock residue.
	overlayCfg := cfg
	overlayCfg.OverlayActive = true
	overlayOut := ComposeConversationViewport(conv, termWidth, viewportHeight, dockLines, frame.Width, overlayCfg, true)
	for i, row := range overlayOut {
		if strings.Contains(row, "· idle") {
			t.Fatalf("overlay row %d leaked dock residue when OverlayActive=true: %q", i, row)
		}
	}

	// 4. Hidden when disabled: zero dock residue.
	disabledOut := ComposeConversationViewport(conv, termWidth, viewportHeight, dockLines, frame.Width, cfg, false)
	for i, row := range disabledOut {
		if strings.Contains(row, "· idle") {
			t.Fatalf("disabled row %d leaked dock residue when disabled: %q", i, row)
		}
	}
}

func TestRenderDockBoxExactDimensions(t *testing.T) {
	eng := NewEngine(NewRegistry())
	eng.SetEnabled(true)
	eng.ApplySnapshot(SessionSnapshot{
		AgentState: "working",
		Subagents: []SubagentInfo{
			{Name: "a", Status: "running"},
			{Name: "b", Status: "running"},
		},
	})
	frame := eng.CurrentFrame()
	box := RenderDockBox(frame)

	wantW := frame.Width + DockFrameExtraWidth
	wantH := frame.Height + 2
	if len(box) != wantH {
		t.Fatalf("RenderDockBox height = %d, want %d", len(box), wantH)
	}
	for i, line := range box {
		if err := ValidateRawLine(line); err != nil {
			t.Fatalf("dock box line %d invalid: %v", i, err)
		}
		if dw := DisplayWidth(line); dw != wantW {
			t.Fatalf("dock box line %d DisplayWidth=%d, want %d: %q", i, dw, wantW, line)
		}
	}
	if !strings.Contains(box[len(box)-1], "sub:2") {
		t.Fatalf("dock footer should indicate sub:2, got %q", box[len(box)-1])
	}

	// Also verify ComposeConversationViewport with raw unframed dock lines.
	unframed := []string{"  (o..o)  ", " /| -- |\\ "}
	out := ComposeConversationViewport([]string{"hello"}, 120, 8, unframed, 10, DefaultLayoutConfig(), true)
	if len(out) != 8 {
		t.Fatalf("expected 8 rows, got %d", len(out))
	}
	for i, row := range out {
		if dw := DisplayWidth(row); dw > 120 {
			t.Fatalf("unframed row %d exceeds 120 cols: %d", i, dw)
		}
	}
}
