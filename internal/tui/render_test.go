package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/aurelio-labs/uv-manager/internal/uv"
)

func fixtureModel(w, h int) Model {
	now := time.Now()
	m := New(uv.Options{
		Dirs:     uv.Dirs{Cache: "/home/u/.cache/uv"},
		Roots:    []string{"/home/u"},
		MaxDepth: 6,
	}, 4, "0.7.19")
	m.width, m.height = w, h
	m.envs = []uv.Environment{
		{Kind: uv.KindProject, Name: "semantic-router", Path: "/home/u/code/semantic-router/.venv", Project: "/home/u/code/semantic-router",
			Python: "3.13.5", Implementation: "CPython", UV: "0.7.19", Home: "/home/u/.local/share/uv/python/cpython-3.13.5/bin", Managed: true,
			Created: now.Add(-400 * 24 * time.Hour), Modified: now.Add(-3 * 24 * time.Hour), Used: now.Add(-8 * time.Minute),
			Size: 413 << 20, Files: 12000, Attributed: 365 << 20, Analyzed: true,
			Packages: []uv.Package{
				{Name: "torch", Version: "2.4.1", Size: 300 << 20, Files: 3000, Installer: "uv"},
				{Name: "numpy", Version: "2.1.0", Size: 60 << 20, Files: 800, Installer: "uv"},
				{Name: "semantic-router", Version: "0.1.0", Size: 4 << 10, Files: 2, Installer: "uv", Editable: true},
				{Name: "pydantic-core", Version: "2.23.4", Size: 5 << 20, Files: 40, Installer: "uv"},
			}},
		{Kind: uv.KindProject, Name: "ComfyUI", Path: "/home/u/Documents/ComfyUI/.venv", Project: "/home/u/Documents/ComfyUI",
			Python: "3.12.7", Implementation: "CPython", UV: "0.6.1", Modified: now.Add(-90 * 24 * time.Hour), Used: now.Add(-90 * 24 * time.Hour)},
		{Kind: uv.KindTool, Name: "mistral-vibe", Path: "/home/u/.local/share/uv/tools/mistral-vibe", Python: "3.13.5", Implementation: "CPython",
			UV: "0.7.19", Entrypoints: []string{"vibe", "vibe-acp"}, Size: 62 << 20, Analyzed: true, Modified: now.Add(-200 * 24 * time.Hour)},
		{Kind: uv.KindPython, Name: "cpython-3.13.5", Path: "/home/u/.local/share/uv/python/cpython-3.13.5-macos-aarch64-none", Python: "3.13.5",
			Implementation: "CPython", Platform: "macos-aarch64-none", Managed: true, Size: 50 << 20, Analyzed: true,
			Packages: []uv.Package{{Name: "pip", Version: "24.3.1", Size: 10 << 20, Files: 500, Installer: "pip"}}},
	}
	m.analyzed, m.done, m.scannedAt = 3, false, now
	m.cacheDone, m.cacheSize = true, 16<<30
	m.rebuildRows()
	return m
}

// checkFrame asserts the rendered frame is exactly the terminal size — any
// overflow would scroll the alt screen and corrupt the layout.
func checkFrame(t *testing.T, name, frame string, w, h int) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	if len(lines) != h {
		t.Errorf("%s: %d lines, want %d", name, len(lines), h)
	}
	for i, l := range lines {
		if lw := lipgloss.Width(l); lw > w {
			t.Errorf("%s: line %d is %d wide, want <= %d: %q", name, i, lw, w, l)
		}
	}
}

func TestRenderFrames(t *testing.T) {
	lipgloss.SetColorProfile(termenv.Ascii)
	dump := os.Getenv("UVM_DUMP") != ""

	for _, size := range [][2]int{{140, 40}, {100, 30}, {80, 24}} {
		w, h := size[0], size[1]
		m := fixtureModel(w, h)

		frame := m.View()
		checkFrame(t, fmt.Sprintf("list %dx%d", w, h), frame, w, h)
		if dump {
			fmt.Printf("=== list %dx%d\n%s\n", w, h, frame)
		}

		// Sort by size, descending, and confirm the largest analyzed env leads.
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
		m = mm.(Model)
		if m.sortKey != sortSize || m.envs[m.rows[0]].Name != "semantic-router" {
			t.Errorf("sort by size: key=%v first=%s", m.sortKey, m.envs[m.rows[0]].Name)
		}

		mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
		m = mm.(Model)
		mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = mm.(Model)
		if m.mode != modeDetail || len(m.pkgRows) != 4 {
			t.Fatalf("enter: mode=%v pkgRows=%d", m.mode, len(m.pkgRows))
		}
		frame = m.View()
		checkFrame(t, fmt.Sprintf("detail %dx%d", w, h), frame, w, h)
		if dump {
			fmt.Printf("=== detail %dx%d\n%s\n", w, h, frame)
		}

		// Filter packages down to numpy.
		for _, k := range []tea.KeyMsg{
			{Type: tea.KeyRunes, Runes: []rune("/")},
			{Type: tea.KeyRunes, Runes: []rune("num")},
			{Type: tea.KeyEnter},
		} {
			mm, _ = m.Update(k)
			m = mm.(Model)
		}
		if len(m.pkgRows) != 1 || m.envs[m.rows[0]].Packages[m.pkgRows[0]].Name != "numpy" {
			t.Errorf("package filter: %d rows", len(m.pkgRows))
		}
		mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		m = mm.(Model)
		if m.mode != modeList || m.pkgFilter != "" {
			t.Errorf("esc did not return to the list")
		}
	}
}

func TestSelectionFollowsEnvOnBackgroundUpdate(t *testing.T) {
	m := fixtureModel(120, 40)
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")}) // size desc
	m = mm.(Model)
	if m.selected != 0 || m.listOffset != 0 {
		t.Fatalf("explicit sort should jump to the top: selected=%d offset=%d", m.selected, m.listOffset)
	}
	m.move(2) // third largest
	want := m.envs[m.rows[m.selected]].Path
	// An analysis result lands for the unanalyzed ComfyUI env and makes it the largest.
	big := m.envs[1]
	big.Analyzed, big.Size = true, 5<<30
	mm, _ = m.Update(analyzedMsg{gen: m.gen, env: big})
	m = mm.(Model)
	if got := m.envs[m.rows[m.selected]].Path; got != want {
		t.Errorf("selection moved on background re-sort: %s → %s", want, got)
	}
	if m.envs[m.rows[0]].Name != "ComfyUI" {
		t.Errorf("re-sort did not apply: first row is %s", m.envs[m.rows[0]].Name)
	}
}

func TestConfirmOverlayKeepsFrame(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor) // real escape codes, like a terminal
	defer lipgloss.SetColorProfile(termenv.Ascii)
	for _, size := range [][2]int{{140, 40}, {100, 30}} {
		w, h := size[0], size[1]
		m := fixtureModel(w, h)
		base := strings.Split(m.View(), "\n")
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("D")})
		m = mm.(Model)
		if m.confirm == nil {
			t.Fatal("D did not open the popup")
		}
		frame := m.View()
		checkFrame(t, fmt.Sprintf("confirm %dx%d", w, h), frame, w, h)
		lines := strings.Split(frame, "\n")
		box := strings.Split(m.renderConfirm(), "\n")
		boxW := lipgloss.Width(box[0])
		x := (w - boxW) / 2
		y := (h - len(box)) / 2
		for i := range box {
			got := []rune(ansi.Strip(lines[y+i]))
			want := []rune(ansi.Strip(base[y+i]))
			if string(got[:x]) != string(want[:x]) || string(got[x+boxW:]) != string(want[x+boxW:]) {
				t.Errorf("%dx%d row %d: base damaged around box\n got %q\nwant %q", w, h, y+i, string(got), string(want))
			}
			if string(got[x:x+boxW]) != ansi.Strip(box[i]) {
				t.Errorf("%dx%d row %d: box misplaced: %q", w, h, y+i, string(got[x:x+boxW]))
			}
		}
		if !strings.Contains(ansi.Strip(frame), "DELETE ENVIRONMENT") || !strings.Contains(ansi.Strip(frame), "ComfyUI/.venv") {
			t.Error("popup content missing")
		}
	}
}

// TestConfirmWrapsLongContent: a long path and name must wrap inside the
// popup rather than be cut off — the path is what disambiguates same-named
// environments, and the prompt names what must be typed.
func TestConfirmWrapsLongContent(t *testing.T) {
	m := fixtureModel(100, 40)
	long := uv.Environment{
		Kind: uv.KindProject, Name: "a-rather-long-project-name-that-goes-on-and-on-and-on-forever",
		Path:   "/very/deeply/nested/directory/structure/with/many/segments/that/exceeds/any/reasonable/popup/width/.venv",
		Python: "3.13.5", Implementation: "CPython", Analyzed: true, Size: 1 << 20,
	}
	m.envs = append(m.envs, long)
	m.rebuildRows()
	m.confirm = &confirmState{env: long}
	frame := m.View()
	checkFrame(t, "wrapped confirm", frame, 100, 40)

	// Rebuild the popup's plain text from the box lines and check nothing was lost.
	var text strings.Builder
	for _, l := range strings.Split(m.renderConfirm(), "\n") {
		text.WriteString(strings.TrimSpace(strings.Trim(ansi.Strip(l), "│╭╮╰╯─ ")))
	}
	joined := text.String()
	for _, want := range []string{
		strings.ReplaceAll(long.Path, " ", ""), long.Name, "to confirm:", "esc cancel",
	} {
		if !strings.Contains(strings.ReplaceAll(joined, " ", ""), strings.ReplaceAll(want, " ", "")) {
			t.Errorf("popup lost %q:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "…") {
		t.Errorf("popup still truncates: %s", joined)
	}
}

func TestFitColumnsDropsLowPriorityFirst(t *testing.T) {
	cols := fitColumns(envColumns, 40, 14)
	titles := make([]string, 0, len(cols))
	for _, c := range cols {
		titles = append(titles, c.title)
	}
	got := strings.Join(titles, ",")
	if strings.Contains(got, "USED") || !strings.Contains(got, "SIZE") || !strings.Contains(got, "NAME") {
		t.Errorf("narrow layout kept the wrong columns: %s", got)
	}
	total := colGap * (len(cols) - 1)
	for _, c := range cols {
		total += c.width
	}
	if total != 40 {
		t.Errorf("columns span %d, want 40", total)
	}
}
