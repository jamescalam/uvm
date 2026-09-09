package tui

import "github.com/charmbracelet/lipgloss"

// VECTOR Protocol palette — shared with cachew and stoa so the family of
// tools reads as one set.
var (
	colAccent = lipgloss.Color("#00FF9C") // brand, focus, selection fill
	colBright = lipgloss.Color("#00ffc8") // highlighted secondary text
	colLive   = lipgloss.Color("#00ff6a") // done / ok
	colBlue   = lipgloss.Color("#00b0ff") // project kind, bars
	colKeywrd = lipgloss.Color("#d57bff") // tool kind, package names
	colYellow = lipgloss.Color("#fffc58") // scanning spinner, warnings
	colErr    = lipgloss.Color("#ff1865") // errors
	colMuted  = lipgloss.Color("#6766b3") // dim text, hints, column headers
	colFrame  = lipgloss.Color("#372963") // neutral panel frames
	colFg     = lipgloss.Color("#EEFFFF") // body text
	colBtnBg  = lipgloss.Color("#00ff9d") // selected row fill
	colBtnFg  = lipgloss.Color("#00140b") // selected row ink
)

var (
	brandStyle   = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	titleStyle   = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	dimStyle     = lipgloss.NewStyle().Foreground(colMuted)
	fgStyle      = lipgloss.NewStyle().Foreground(colFg)
	brightStyle  = lipgloss.NewStyle().Foreground(colBright)
	okStyle      = lipgloss.NewStyle().Foreground(colLive)
	warnStyle    = lipgloss.NewStyle().Foreground(colYellow)
	errStyle     = lipgloss.NewStyle().Foreground(colErr)
	sepStyle     = lipgloss.NewStyle().Foreground(colMuted)
	projectStyle = lipgloss.NewStyle().Foreground(colBlue)
	toolStyle    = lipgloss.NewStyle().Foreground(colKeywrd)
	pythonStyle  = lipgloss.NewStyle().Foreground(colAccent)
	pkgStyle     = lipgloss.NewStyle().Foreground(colKeywrd)
	barStyle     = lipgloss.NewStyle().Foreground(colBlue)
	barDimStyle  = lipgloss.NewStyle().Foreground(colFrame)
	headStyle    = lipgloss.NewStyle().Foreground(colMuted).Bold(true)

	// selected row: the theme's button treatment — neon fill, near-black ink
	selRowStyle = lipgloss.NewStyle().Bold(true).Foreground(colBtnFg).Background(colBtnBg)
)

// braille spinner frames for the "scanning" indicator.
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// panelStyle returns a bordered box sized so its TOTAL footprint (border
// included) is outerW x outerH.
func panelStyle(outerW, outerH int, border lipgloss.Color) lipgloss.Style {
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		Width(max(outerW-2, 1)).
		Height(max(outerH-2, 1)).
		MaxWidth(outerW).
		MaxHeight(outerH).
		Padding(0, 1)
}

// truncate shortens s to n display cells, adding an ellipsis when clipped.
func truncate(s string, n int) string {
	r := []rune(s)
	if n <= 0 {
		return ""
	}
	if len(r) <= n {
		return s
	}
	if n == 1 {
		return "…"
	}
	return string(r[:n-1]) + "…"
}

// truncateLeft keeps the tail of s (useful for paths, where the leaf matters).
func truncateLeft(s string, n int) string {
	r := []rune(s)
	if n <= 0 {
		return ""
	}
	if len(r) <= n {
		return s
	}
	if n == 1 {
		return "…"
	}
	return "…" + string(r[len(r)-n+1:])
}
