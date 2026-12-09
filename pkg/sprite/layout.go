package sprite

import (
	"fmt"
	"strings"
)

// Default responsive layout thresholds for right-margin Terminal Buddy placement.
const (
	DefaultMinTerminalWidth     = 115
	DefaultMinConversationWidth = 72
	DefaultDockPadding          = 2
	DefaultHeightOverhead       = 6 // reserves room for prompt box, statusLine, and dock caption
	DockFrameExtraWidth         = 4 // "| " + content + " |" (legacy boxed mode)
	FloatingMarginExtraWidth    = 2 // 1 col subtle breathing space on each side (borderless floating mode)
)

// DockStyle selects the chrome rendered around the Terminal Buddy sprite.
type DockStyle string

const (
	// DockStyleFloating renders the sprite borderless directly in the blank
	// right-hand conversation margin with a single subtle caption line below.
	DockStyleFloating DockStyle = "floating"
	// DockStyleBoxed wraps the sprite in an ASCII frame (plain-text fallback).
	DockStyleBoxed DockStyle = "boxed"
)

// LayoutConfig controls responsive visibility and right-margin gutter sizing
// inside the conversation viewport. Terminal Buddy NEVER modifies or renders
// inside the bottom statusLine or prompt box.
type LayoutConfig struct {
	MinTerminalWidth     int       // Minimum terminal columns required to show dock (default 115)
	MinConversationWidth int       // Minimum columns preserved for conversation text (default 72)
	DockPadding          int       // Blank column gap between conversation text and dock (default 2)
	DockStyle            DockStyle // DockStyleFloating (default, borderless) or DockStyleBoxed
	OverlayActive        bool      // True while /diff, /artifact, /help, or /swarm board is open
	AltScreen            bool      // True when running in altScreenMode
	RequireAltScreen     bool      // When true, hides dock in inline mode to protect scrollback
}

// DefaultLayoutConfig returns the recommended production layout configuration
// (borderless floating right-margin dock, zero status-bar interference).
func DefaultLayoutConfig() LayoutConfig {
	return LayoutConfig{
		MinTerminalWidth:     DefaultMinTerminalWidth,
		MinConversationWidth: DefaultMinConversationWidth,
		DockPadding:          DefaultDockPadding,
		DockStyle:            DockStyleFloating,
		OverlayActive:        false,
		AltScreen:            true,
		RequireAltScreen:     false,
	}
}

// ViewportMetrics describes the computed right-margin layout decision for a
// given terminal size and configuration.
type ViewportMetrics struct {
	Visible      bool
	HideReason   string
	TermWidth    int
	TermHeight   int
	LeftWidth    int
	Padding      int
	GutterWidth  int
	DockInnerW   int
	DockInnerH   int
	DockOuterH   int
	EffectiveCfg LayoutConfig
}

func normalizeLayoutConfig(cfg LayoutConfig) LayoutConfig {
	if cfg.MinTerminalWidth <= 0 {
		cfg.MinTerminalWidth = DefaultMinTerminalWidth
	}
	if cfg.MinConversationWidth <= 0 {
		cfg.MinConversationWidth = DefaultMinConversationWidth
	}
	if cfg.DockPadding < 0 {
		cfg.DockPadding = DefaultDockPadding
	}
	if cfg.DockStyle == "" {
		cfg.DockStyle = DockStyleFloating
	}
	return cfg
}

// ShouldRender reports whether the Terminal Buddy right-margin dock should be
// rendered for a standard built-in 18x7 dock given terminal dimensions and cfg.
func ShouldRender(termWidth, termHeight int, cfg LayoutConfig, enabled bool) bool {
	return ShouldRenderForBox(termWidth, termHeight, BuiltinWidth, BuiltinHeight, cfg, enabled)
}

// ShouldRenderForBox reports whether a Terminal Buddy dock with inner dimensions
// boxWidth x boxHeight can safely render in the right-hand conversation margin.
func ShouldRenderForBox(termWidth, termHeight, boxWidth, boxHeight int, cfg LayoutConfig, enabled bool) bool {
	return ComputeViewportMetrics(termWidth, termHeight, boxWidth, boxHeight, cfg, enabled).Visible
}

// ComputeViewportMetrics evaluates visibility rules and calculates column widths
// for the conversation column and right-margin Terminal Buddy gutter.
func ComputeViewportMetrics(termWidth, termHeight, boxWidth, boxHeight int, cfg LayoutConfig, enabled bool) ViewportMetrics {
	ncfg := normalizeLayoutConfig(cfg)
	if boxWidth <= 0 {
		boxWidth = BuiltinWidth
	}
	if boxWidth > MaxBoxWidth {
		boxWidth = MaxBoxWidth
	}
	if boxHeight <= 0 {
		boxHeight = BuiltinHeight
	}
	if boxHeight > MaxBoxHeight {
		boxHeight = MaxBoxHeight
	}

	gutterWidth := boxWidth + FloatingMarginExtraWidth
	outerHeight := boxHeight + 2 // sprite rows + 1 blank breathing row + 1 subtle caption row
	if ncfg.DockStyle == DockStyleBoxed {
		gutterWidth = boxWidth + DockFrameExtraWidth
		outerHeight = boxHeight + 2
	}

	m := ViewportMetrics{
		TermWidth:    termWidth,
		TermHeight:   termHeight,
		LeftWidth:    termWidth,
		Padding:      ncfg.DockPadding,
		GutterWidth:  gutterWidth,
		DockInnerW:   boxWidth,
		DockInnerH:   boxHeight,
		DockOuterH:   outerHeight,
		EffectiveCfg: ncfg,
	}

	if !enabled {
		m.HideReason = "disabled"
		return m
	}
	if ncfg.OverlayActive {
		m.HideReason = "overlay active"
		return m
	}
	if ncfg.RequireAltScreen && !ncfg.AltScreen {
		m.HideReason = "inline mode (scrollback protection)"
		return m
	}
	if termWidth < ncfg.MinTerminalWidth {
		m.HideReason = fmt.Sprintf("terminal width %d < min %d", termWidth, ncfg.MinTerminalWidth)
		return m
	}
	minHeight := boxHeight + DefaultHeightOverhead
	if termHeight < minHeight {
		m.HideReason = fmt.Sprintf("terminal height %d < min %d", termHeight, minHeight)
		return m
	}

	leftWidth := termWidth - gutterWidth - ncfg.DockPadding
	if leftWidth < ncfg.MinConversationWidth {
		m.HideReason = fmt.Sprintf("conversation width %d < min %d", leftWidth, ncfg.MinConversationWidth)
		return m
	}

	m.Visible = true
	m.LeftWidth = leftWidth
	return m
}

// RenderFloatingDock renders a borderless floating Terminal Buddy sprite with
// 1 column of clean breathing margin on each side and a single subtle centered
// state caption below — zero heavy borders or box clutter.
// Returned lines have exact visible display width (frame.Width + FloatingMarginExtraWidth)
// and height (frame.Height + 2).
func RenderFloatingDock(frame RenderedFrame, useANSI bool) []string {
	innerW := frame.Width
	if innerW <= 0 {
		innerW = BuiltinWidth
	}
	if innerW > MaxBoxWidth {
		innerW = MaxBoxWidth
	}
	innerH := frame.Height
	if innerH <= 0 {
		innerH = BuiltinHeight
	}
	if innerH > MaxBoxHeight {
		innerH = MaxBoxHeight
	}

	outerW := innerW + FloatingMarginExtraWidth
	out := make([]string, 0, innerH+2)

	usePixelANSI := useANSI && frame.RenderMode == RenderModePixel && len(frame.ANSILines) > 0
	for i := 0; i < innerH; i++ {
		if usePixelANSI && i < len(frame.ANSILines) {
			out = append(out, " "+frame.ANSILines[i]+" ")
			continue
		}
		raw := ""
		if i < len(frame.Lines) {
			raw = frame.Lines[i]
		}
		out = append(out, " "+ClampAndPadLine(raw, innerW)+" ")
	}

	// One quiet breathing row between sprite and micro-caption.
	out = append(out, strings.Repeat(" ", outerW))
	out = append(out, renderFloatingCaption(frame, outerW, useANSI))
	return out
}

// FloatingCaptionText builds the compact, clean micro-caption displayed beneath
// a borderless floating Terminal Buddy sprite.
func FloatingCaptionText(frame RenderedFrame) string {
	var glyph, label string
	switch frame.State {
	case StateWorking:
		glyph = "✦"
		label = "working"
	case StateSubagentsRunning:
		glyph = "⚡"
		if frame.SubagentCount > 0 {
			label = fmt.Sprintf("sub · %d", frame.SubagentCount)
		} else {
			label = "subagents"
		}
	case StateWaitingApproval:
		glyph = "◈"
		label = "approve?"
	case StateError:
		glyph = "✕"
		label = "error"
	default:
		glyph = "·"
		label = "idle"
	}

	text := glyph + " " + label
	if frame.DemoMode && frame.ThemeName != "" {
		text = frame.ThemeName + " · " + label
	}
	if frame.ReducedMotion {
		text += " · static"
	}
	return text
}

func renderFloatingCaption(frame RenderedFrame, outerW int, useANSI bool) string {
	clean := TruncateToWidth(SanitizeLine(FloatingCaptionText(frame)), outerW)
	w := DisplayWidth(clean)
	leftPad := (outerW - w) / 2
	rightPad := outerW - w - leftPad

	if !useANSI {
		return strings.Repeat(" ", leftPad) + clean + strings.Repeat(" ", rightPad)
	}

	var colorCode string
	if frame.ColorScheme == ColorSchemeLight {
		// High-contrast accessible accents tuned for Light terminal backgrounds.
		switch frame.State {
		case StateWorking:
			colorCode = "\x1b[38;2;2;132;199m" // deep sky blue
		case StateSubagentsRunning:
			colorCode = "\x1b[38;2;217;119;6m" // rich warm amber
		case StateWaitingApproval:
			colorCode = "\x1b[1;38;2;180;83;9m" // bold ochre gold
		case StateError:
			colorCode = "\x1b[38;2;225;29;72m" // crisp crimson rose
		default:
			colorCode = "\x1b[38;2;100;116;139m" // balanced slate
		}
	} else {
		// Soft cohesive accents tuned for Dark terminal backgrounds.
		switch frame.State {
		case StateWorking:
			colorCode = "\x1b[38;2;96;210;235m" // calm sky cyan
		case StateSubagentsRunning:
			colorCode = "\x1b[38;2;240;180;56m" // warm amber gold
		case StateWaitingApproval:
			colorCode = "\x1b[1;38;2;245;215;82m" // crisp warm gold
		case StateError:
			colorCode = "\x1b[38;2;240;110;130m" // soft coral
		default:
			colorCode = "\x1b[38;2;120;134;156m" // muted slate
		}
	}
	return strings.Repeat(" ", leftPad) + colorCode + clean + "\x1b[0m" + strings.Repeat(" ", rightPad)
}

// RenderDockBox wraps a RenderedFrame in a clean fixed-width ASCII border of
// exact width (frame.Width + 4) and exact height (frame.Height + 2).
// Every returned line is strictly sanitized and exact-width padded.
func RenderDockBox(frame RenderedFrame) []string {
	innerW := frame.Width
	if innerW <= 0 {
		innerW = BuiltinWidth
	}
	if innerW > MaxBoxWidth {
		innerW = MaxBoxWidth
	}
	innerH := frame.Height
	if innerH <= 0 {
		innerH = BuiltinHeight
	}
	if innerH > MaxBoxHeight {
		innerH = MaxBoxHeight
	}

	title := frame.ThemeName
	if frame.DemoMode {
		title = "demo:" + title
	}
	footer := frame.State.Label()
	if frame.State == StateSubagentsRunning && frame.SubagentCount > 0 {
		footer = fmt.Sprintf("sub:%d", frame.SubagentCount)
	}
	if frame.ReducedMotion {
		footer += "|static"
	}

	return FrameDockLines(frame.Lines, innerW, innerH, title, footer)
}

// FrameDockLines builds a bordered ASCII dock box of width (innerW + 4) and
// height (innerH + 2) around arbitrary art lines, enforcing full sandbox clamping.
func FrameDockLines(lines []string, innerW, innerH int, header, footer string) []string {
	if innerW <= 0 {
		innerW = BuiltinWidth
	}
	if innerW > MaxBoxWidth {
		innerW = MaxBoxWidth
	}
	if innerH <= 0 {
		innerH = len(lines)
	}
	if innerH <= 0 {
		innerH = BuiltinHeight
	}
	if innerH > MaxBoxHeight {
		innerH = MaxBoxHeight
	}

	outerW := innerW + DockFrameExtraWidth
	out := make([]string, 0, innerH+2)

	out = append(out, formatBorderLine(".", ".", "-", header, outerW))
	for i := 0; i < innerH; i++ {
		raw := ""
		if i < len(lines) {
			raw = lines[i]
		}
		out = append(out, "| "+ClampAndPadLine(raw, innerW)+" |")
	}
	out = append(out, formatBorderLine("'", "'", "-", footer, outerW))
	return out
}

func formatBorderLine(leftCorner, rightCorner, fill, label string, outerW int) string {
	innerSpan := outerW - 2
	if innerSpan <= 0 {
		return strings.Repeat(fill, outerW)
	}
	cleanLabel := strings.TrimSpace(SanitizeLine(label))
	if cleanLabel == "" {
		return leftCorner + strings.Repeat(fill, innerSpan) + rightCorner
	}

	maxLabelW := innerSpan - 4 // leave room for "- " and " -"
	if maxLabelW <= 0 {
		return leftCorner + strings.Repeat(fill, innerSpan) + rightCorner
	}
	cleanLabel = TruncateToWidth(cleanLabel, maxLabelW)
	lw := DisplayWidth(cleanLabel)
	rem := innerSpan - (lw + 2) // 2 spaces around label
	leftFill := rem / 2
	rightFill := rem - leftFill
	return leftCorner + strings.Repeat(fill, leftFill) + " " + cleanLabel + " " + strings.Repeat(fill, rightFill) + rightCorner
}

// ComposeConversationViewport composes left-hand conversation lines with the
// right-side Terminal Buddy dock inside the conversation viewport ONLY.
//
// Invariants:
//   - NEVER modifies or touches the bottom status bar or prompt box.
//   - When hidden (disabled, overlay active, narrow terminal, short viewport,
//     or insufficient conversation width), returns conversation lines cleanly
//     formatted to termWidth with zero residue.
//   - When visible, reserves a right-side gutter of width (dockWidth + 4),
//     clamps/pads conversation lines safely to leftWidth, and guarantees EVERY
//     output line has DisplayWidth <= termWidth with zero overlap or collision.
func ComposeConversationViewport(
	conversationLines []string,
	termWidth, viewportHeight int,
	dockLines []string,
	dockWidth int,
	cfg LayoutConfig,
	enabled bool,
) []string {
	if termWidth <= 0 || viewportHeight <= 0 {
		return []string{}
	}

	ncfg := normalizeLayoutConfig(cfg)
	if dockWidth <= 0 {
		for _, dl := range dockLines {
			if w := DisplayWidth(SanitizeLine(dl)); w > dockWidth {
				dockWidth = w
			}
		}
		if dockWidth <= 0 {
			dockWidth = BuiltinWidth
		}
	}
	if dockWidth > MaxBoxWidth {
		dockWidth = MaxBoxWidth
	}

	gutterExtra := FloatingMarginExtraWidth
	if ncfg.DockStyle == DockStyleBoxed {
		gutterExtra = DockFrameExtraWidth
	}
	gutterWidth := dockWidth + gutterExtra
	renderedDock := prepareDockLines(dockLines, dockWidth, gutterWidth, viewportHeight, ncfg.DockStyle)

	// Evaluate visibility using viewportHeight + chrome overhead equivalent or
	// direct viewport fit so callers passing viewport height directly behave intuitively.
	canShow := enabled &&
		!ncfg.OverlayActive &&
		(!ncfg.RequireAltScreen || ncfg.AltScreen) &&
		termWidth >= ncfg.MinTerminalWidth &&
		len(renderedDock) > 0 &&
		viewportHeight >= len(renderedDock)

	leftWidth := termWidth - gutterWidth - ncfg.DockPadding
	if leftWidth < ncfg.MinConversationWidth {
		canShow = false
	}

	out := make([]string, viewportHeight)
	if !canShow {
		for i := 0; i < viewportHeight; i++ {
			if i < len(conversationLines) {
				out[i] = TruncateToWidth(SanitizeLine(conversationLines[i]), termWidth)
			} else {
				out[i] = ""
			}
		}
		return out
	}

	padStr := strings.Repeat(" ", ncfg.DockPadding)
	blankGutter := strings.Repeat(" ", gutterWidth)

	for i := 0; i < viewportHeight; i++ {
		convRaw := ""
		if i < len(conversationLines) {
			convRaw = conversationLines[i]
		}
		leftPart := ClampAndPadLine(convRaw, leftWidth)
		if i < len(renderedDock) {
			out[i] = leftPart + padStr + renderedDock[i]
		} else {
			out[i] = leftPart + padStr + blankGutter
		}
	}
	return out
}

func prepareDockLines(dockLines []string, dockWidth, gutterWidth, viewportHeight int, style DockStyle) []string {
	if len(dockLines) == 0 {
		return nil
	}

	if style == DockStyleFloating {
		out := make([]string, len(dockLines))
		for i, dl := range dockLines {
			clean := SanitizeLine(dl)
			if DisplayWidth(clean) > dockWidth {
				out[i] = ClampAndPadLine(clean, gutterWidth)
			} else {
				out[i] = " " + ClampAndPadLine(clean, dockWidth) + " "
			}
		}
		return out
	}

	// Detect whether caller already supplied pre-framed dock lines (width > dockWidth).
	preFramed := false
	for _, dl := range dockLines {
		if DisplayWidth(SanitizeLine(dl)) > dockWidth {
			preFramed = true
			break
		}
	}

	if preFramed {
		out := make([]string, len(dockLines))
		for i, dl := range dockLines {
			out[i] = ClampAndPadLine(dl, gutterWidth)
		}
		return out
	}

	// If unframed art lines fit with a 2-row border inside viewportHeight, frame them.
	if len(dockLines)+2 <= viewportHeight {
		return FrameDockLines(dockLines, dockWidth, len(dockLines), "buddy", "")
	}

	// Otherwise pad cleanly into the reserved gutter width without clipping art.
	out := make([]string, len(dockLines))
	for i, dl := range dockLines {
		out[i] = "  " + ClampAndPadLine(dl, dockWidth) + "  "
	}
	return out
}
