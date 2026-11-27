// Package theme is the light palette of the B2 design. Every style sets its
// background explicitly: a style without one would show the terminal's dark
// background through the popup after each ANSI reset.
package theme

import "github.com/charmbracelet/lipgloss"

var (
	Paper  = lipgloss.Color("#f7f8fb")
	Card   = lipgloss.Color("#ffffff")
	Bar    = lipgloss.Color("#e6e7ed")
	Code   = lipgloss.Color("#eef0f6")
	Ink    = lipgloss.Color("#343b58")
	Muted  = lipgloss.Color("#565a6e")
	Line   = lipgloss.Color("#c0c3d0")
	Blue   = lipgloss.Color("#2959aa")
	Green  = lipgloss.Color("#33635c")
	Orange = lipgloss.Color("#965027")
	Purple = lipgloss.Color("#5a3e8e")
	White  = lipgloss.Color("#ffffff")
)

// On returns a text style with a foreground and background.
func On(fg, bg lipgloss.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(fg).Background(bg)
}

// Box is a bordered card of a given inner width.
func Box(border lipgloss.Color, width int) lipgloss.Style {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		BorderBackground(Paper).
		Background(Card).
		Foreground(Ink).
		Padding(0, 1).
		Width(width)
}

// Fill paints a whole screen with the paper background.
func Fill(s string, w, h int) string {
	return lipgloss.NewStyle().Background(Paper).Foreground(Ink).Width(w).Height(h).MaxHeight(h).Render(s)
}
