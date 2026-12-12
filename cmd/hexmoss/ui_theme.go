package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"github.com/muesli/termenv"

	"github.com/1vk3y/hexmoss/pkg/sprite"
)

func init() {
	// Modern macOS/Linux terminals (iTerm2, Ghostty, WezTerm, Terminal.app) render
	// box-drawing (─│╭╮) and half-block (▀▄█) characters at 1-column width even under
	// LANG=zh_CN.UTF-8; disabling EastAsianAmbiguous width keeps all card borders razor-sharp.
	runewidth.DefaultCondition.EastAsianWidth = false
}

type elementVisual struct {
	FG     lipgloss.Color
	BG     lipgloss.Color
	Border lipgloss.Color
}

func visualForElement(element string) elementVisual {
	switch strings.ToLower(strings.TrimSpace(element)) {
	case "cosmic":
		return elementVisual{FG: "#4CE0C5", BG: "#122638", Border: "#38B6C9"}
	case "flame":
		return elementVisual{FG: "#FFAB5E", BG: "#331B12", Border: "#E87A3E"}
	case "grass":
		return elementVisual{FG: "#6CE89D", BG: "#132B1D", Border: "#3BB873"}
	case "volt":
		return elementVisual{FG: "#FFE066", BG: "#2E2710", Border: "#D9B63A"}
	case "shadow":
		return elementVisual{FG: "#C29BFF", BG: "#231738", Border: "#8E63E6"}
	case "cyber":
		return elementVisual{FG: "#5AF78E", BG: "#13281D", Border: "#38C96B"}
	case "aqua":
		return elementVisual{FG: "#64D2FF", BG: "#122738", Border: "#3EA4DB"}
	case "light":
		return elementVisual{FG: "#FFF2B2", BG: "#2E2917", Border: "#D4BE6A"}
	default:
		return elementVisual{FG: "#9FB4D6", BG: "#1B2230", Border: "#5B6E8C"}
	}
}

func colorForState(st sprite.BuddyState) lipgloss.Color {
	switch st {
	case sprite.StateThinking:
		return "#A78BFA"
	case sprite.StateWorking:
		return "#4CE0C5"
	case sprite.StateSubagentsRunning:
		return "#7BF7DE"
	case sprite.StateWaitingApproval:
		return "#FFD166"
	case sprite.StateError:
		return "#FF5A73"
	case sprite.StateSleeping:
		return "#64748B"
	case sprite.StateHatching:
		return "#FFE066"
	default:
		return "#7D95BD"
	}
}

func stateShortPill(st sprite.BuddyState) string {
	switch st {
	case sprite.StateThinking:
		return "◌ thinking"
	case sprite.StateWorking:
		return "✦ working"
	case sprite.StateSubagentsRunning:
		return "⚡ subagents"
	case sprite.StateWaitingApproval:
		return "◈ approval?"
	case sprite.StateError:
		return "✕ error"
	case sprite.StateSleeping:
		return "☽ sleeping"
	case sprite.StateHatching:
		return "🥚 hatching"
	default:
		return "· idle"
	}
}

func newUIRenderer(w io.Writer) *lipgloss.Renderer {
	r := lipgloss.NewRenderer(w)
	if os.Getenv("NO_COLOR") != "" {
		r.SetColorProfile(termenv.Ascii)
	} else {
		r.SetColorProfile(termenv.TrueColor)
	}
	return r
}

func isWriterTTY(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func padRightDisplay(s string, targetWidth int) string {
	w := lipgloss.Width(s)
	if w >= targetWidth {
		return s
	}
	return s + strings.Repeat(" ", targetWidth-w)
}

func renderColoredProgressBar(r *lipgloss.Renderer, pct, width int, accent lipgloss.Color) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	filled := (pct * width) / 100
	if filled > width {
		filled = width
	}
	fillStyle := r.NewStyle().Foreground(accent).Bold(true)
	emptyStyle := r.NewStyle().Foreground(lipgloss.Color("#3A4559"))
	return fillStyle.Render(strings.Repeat("━", filled)) + emptyStyle.Render(strings.Repeat("─", width-filled))
}

func renderElementBadge(r *lipgloss.Renderer, element string) string {
	v := visualForElement(element)
	return r.NewStyle().
		Foreground(v.FG).
		Background(v.BG).
		Bold(true).
		Padding(0, 1).
		Render(sprite.ElementLabel(element))
}

func renderBrandHeader(r *lipgloss.Renderer, subtitle string) string {
	brand := r.NewStyle().
		Foreground(lipgloss.Color("#0B101A")).
		Background(lipgloss.Color("#4CE0C5")).
		Bold(true).
		Padding(0, 1).
		Render("✦ HEXMOSS")
	ver := r.NewStyle().
		Foreground(lipgloss.Color("#7D95BD")).
		Render(" " + Version)
	sep := r.NewStyle().
		Foreground(lipgloss.Color("#3D4A61")).
		Render("  │  ")
	sub := r.NewStyle().
		Foreground(lipgloss.Color("#E5EDF8")).
		Bold(true).
		Render(subtitle)
	return brand + ver + sep + sub
}

func renderSpriteLines(th *sprite.Theme, stage int, st sprite.BuddyState, scheme sprite.ColorScheme, useColor bool) []string {
	return renderSpriteLinesChroma(th, stage, st, scheme, useColor, 0)
}

func renderSpriteLinesChroma(th *sprite.Theme, stage int, st sprite.BuddyState, scheme sprite.ColorScheme, useColor bool, chromaHueShift int) []string {
	if th == nil {
		return nil
	}
	anim, _, pal := th.ResolveAnimationForStage(stage, st)
	if len(anim.Frames) == 0 {
		return nil
	}
	if chromaHueShift%360 != 0 && len(pal) > 0 {
		pal = sprite.ChromaPalette(pal, chromaHueShift)
	}
	fr := anim.Frames[0]
	if th.IsPixel() && len(fr.Pixels) > 0 {
		if useColor {
			return sprite.CompileHalfBlockANSIForScheme(fr.Pixels, pal, th.Width, th.Height*2, scheme)
		}
		return sprite.CompileHalfBlockPlain(fr.Pixels, pal, th.Width, th.Height*2)
	}
	if useColor && len(fr.ANSILines) > 0 {
		return fr.ANSILines
	}
	return fr.Lines
}

func formatDexNum(n int) string {
	if n <= 0 {
		return "---"
	}
	return fmt.Sprintf("#%03d", n)
}
