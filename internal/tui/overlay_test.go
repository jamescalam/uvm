package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestOverlaySplice(t *testing.T) {
	const w, h = 60, 5
	box := "[" + strings.Repeat("#", 18) + "]" // 20 wide, one line
	cases := map[string]string{
		"plain":   strings.Repeat("abcdefghij", 6),
		"boxes":   "│ ▓ … · " + strings.Repeat("─", 50) + "│ ",
		"styled":  lipgloss.NewStyle().Foreground(lipgloss.Color("#00FF9C")).Render(strings.Repeat("x", 30)) + lipgloss.NewStyle().Bold(true).Render(strings.Repeat("y", 30)),
		"unicode": "│ …u/code/semantic-router/.venv ▓ " + strings.Repeat("z", 26),
	}
	for name, line := range cases {
		if got := ansi.StringWidth(line); got != w {
			t.Fatalf("%s: fixture is %d wide, want %d", name, got, w)
		}
		frame := strings.Repeat(line+"\n", h-1) + line
		out := overlay(frame, box, w, h)
		lines := strings.Split(out, "\n")
		if len(lines) != h {
			t.Fatalf("%s: %d lines", name, len(lines))
		}
		row := lines[h/2]
		if ansi.StringWidth(row) != w {
			t.Errorf("%s: spliced row is %d wide, want %d: %q", name, ansi.StringWidth(row), w, ansi.Strip(row))
		}
		plain := []rune(ansi.Strip(row))
		base := []rune(ansi.Strip(line))
		x := (w - 20) / 2
		if string(plain[x:x+20]) != box {
			t.Errorf("%s: box not at x=%d: %q", name, x, string(plain))
		}
		if string(plain[:x]) != string(base[:x]) || string(plain[x+20:]) != string(base[x+20:]) {
			t.Errorf("%s: base damaged around the box:\n got %q\nwant %q", name, string(plain), string(base))
		}
	}
}
