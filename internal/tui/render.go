package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/aurelio-labs/uv-manager/internal/uv"
)

func (m Model) View() string {
	if m.quitting {
		return ""
	}
	if m.width < 60 || m.height < 12 {
		return "uvm — enlarge the terminal…"
	}

	leftW, rightW, bodyH := m.dims()

	var left string
	if m.mode == modeDetail {
		left = m.renderDetail(leftW, bodyH)
	} else {
		left = m.renderList(leftW, bodyH)
	}

	body := left
	if rightW > 0 {
		// The details panel takes exactly what it needs (up to a cap that
		// leaves the disk summary its minimum), the summary gets the rest.
		info := m.infoLines(rightW - 4)
		infoH := min(len(info)+2, bodyH-summaryMinH)
		infoH = max(infoH, 5)
		right := lipgloss.JoinVertical(lipgloss.Top,
			panelStyle(rightW, infoH, colFrame).Render(strings.Join(info, "\n")),
			m.renderSummary(rightW, bodyH-infoH),
		)
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	}

	frame := lipgloss.JoinVertical(lipgloss.Left, m.renderHeader(), body, m.renderFooter())
	if m.confirm != nil {
		frame = overlay(frame, m.renderConfirm(), m.width, m.height)
	}
	return frame
}

// renderConfirm draws the delete popup. Every line wraps to the box width
// rather than truncating: the path in particular must be fully visible,
// since it is what tells two same-named environments apart.
func (m Model) renderConfirm() string {
	c := m.confirm
	e := c.env
	now := time.Now()

	w := min(max(len(uv.Tilde(e.Path))+6, 56), m.width-4, 96)
	innerW := w - 4

	var lines []string
	// wrap word-wraps text (breaking long words if it must) and styles each
	// resulting line; hard hard-wraps at the cell boundary, for paths.
	wrap := func(text string, st lipgloss.Style) {
		for _, l := range strings.Split(ansi.Wrap(text, innerW, ""), "\n") {
			lines = append(lines, st.Render(l))
		}
	}
	hard := func(text string, st lipgloss.Style) {
		for _, l := range strings.Split(ansi.Hardwrap(text, innerW, false), "\n") {
			lines = append(lines, st.Render(l))
		}
	}

	lines = append(lines, errStyle.Bold(true).Render("DELETE ENVIRONMENT"), "")

	head := fgStyle.Bold(true).Render(e.Name) + "  " + envStyles(e)[0].Render(e.Kind.String()) +
		dimStyle.Render(" · "+e.Implementation+" "+e.Python)
	if lipgloss.Width(head) <= innerW {
		lines = append(lines, head)
	} else {
		hard(e.Name, fgStyle.Bold(true))
		wrap(e.Kind.String()+" · "+e.Implementation+" "+e.Python, dimStyle)
	}
	hard(uv.Tilde(e.Path), brightStyle)
	stats := "used " + uv.FormatAge(e.Used, now)
	if e.Analyzed {
		stats = fmt.Sprintf("%s · %d packages · %s", uv.FormatBytes(e.Size), len(e.Packages), stats)
	}
	wrap(stats, dimStyle)
	if n := m.dependents(e); n > 0 {
		wrap(fmt.Sprintf("⚠ %d environment(s) are built on this interpreter and will break", n), warnStyle)
	}
	if e.Kind == uv.KindTool && len(e.Entrypoints) > 0 {
		wrap("also removes commands: "+strings.Join(e.Entrypoints, ", "), warnStyle)
	}
	lines = append(lines, "")

	switch {
	case c.err != nil:
		wrap("failed: "+c.err.Error(), errStyle)
		lines = append(lines, "", dimStyle.Render("esc close"))
	case c.deleting:
		lines = append(lines, warnStyle.Render(spinnerFrames[m.frame%len(spinnerFrames)])+dimStyle.Render(" deleting…"))
	default:
		wrap("This permanently removes the directory.", fgStyle)
		prompt := fgStyle.Render("Type ") + fgStyle.Bold(true).Render(e.Name) + fgStyle.Render(" to confirm:")
		if lipgloss.Width(prompt) <= innerW {
			lines = append(lines, prompt)
		} else {
			lines = append(lines, fgStyle.Render("Type this name to confirm:"))
			hard(e.Name, fgStyle.Bold(true))
		}
		var input string
		switch {
		case c.matches():
			input = okStyle.Render(c.typed)
		case !strings.HasPrefix(e.Name, c.typed):
			input = errStyle.Render(c.typed)
		default:
			input = fgStyle.Render(c.typed)
		}
		// The input line scrolls rather than wraps so the cursor stays put.
		lines = append(lines, ansi.TruncateLeft(dimStyle.Render("▸ ")+input+warnStyle.Render("▏"),
			max(lipgloss.Width(c.typed)+3-innerW, 0), ""))
		lines = append(lines, "")
		enter := dimStyle.Render("enter delete")
		if c.matches() {
			enter = okStyle.Bold(true).Render("enter delete")
		}
		lines = append(lines, enter+dimStyle.Render(" · esc cancel"))
	}

	return panelStyle(w, len(lines)+2, colErr).Render(strings.Join(lines, "\n"))
}

// overlay centres box on top of frame, splicing it into each affected line
// so the frame keeps its exact dimensions.
func overlay(frame, box string, width, height int) string {
	baseLines := strings.Split(frame, "\n")
	boxLines := strings.Split(box, "\n")
	boxW := 0
	for _, l := range boxLines {
		boxW = max(boxW, ansi.StringWidth(l))
	}
	x := max((width-boxW)/2, 0)
	y := max((height-len(boxLines))/2, 0)
	for i, bl := range boxLines {
		row := y + i
		if row >= len(baseLines) {
			break
		}
		base := baseLines[row]
		left := ansi.Truncate(base, x, "")
		if pad := x - ansi.StringWidth(left); pad > 0 {
			left += strings.Repeat(" ", pad)
		}
		right := ansi.TruncateLeft(base, x+boxW, "")
		baseLines[row] = left + "\x1b[0m" + bl + "\x1b[0m" + right
	}
	return strings.Join(baseLines, "\n")
}

// --- header / footer -------------------------------------------------------------

func (m Model) renderHeader() string {
	sep := sepStyle.Render(" ▓ ")

	counts := map[uv.Kind]int{}
	var total int64
	for _, e := range m.envs {
		counts[e.Kind]++
		total += e.Size
	}

	var status string
	switch {
	case m.discovering:
		status = warnStyle.Render(spinnerFrames[m.frame%len(spinnerFrames)]) + " " + dimStyle.Render("discovering")
	case !m.done:
		status = warnStyle.Render(spinnerFrames[m.frame%len(spinnerFrames)]) + " " +
			dimStyle.Render(fmt.Sprintf("analyzing %d/%d", m.analyzed, len(m.envs)))
	default:
		status = okStyle.Render("●") + " " + dimStyle.Render("scanned "+m.scannedAt.Format("15:04:05"))
	}

	uvv := "uv not found"
	if m.uvVersion != "" {
		uvv = "uv " + m.uvVersion
	}

	envs := fgStyle.Render(fmt.Sprintf("%d envs", len(m.envs)))
	if m.width >= 110 {
		envs += dimStyle.Render(fmt.Sprintf(" · %d project · %d tool · %d python",
			counts[uv.KindProject], counts[uv.KindTool], counts[uv.KindPython]))
	}
	disk := fgStyle.Render(uv.FormatBytes(total))
	if m.width >= 90 {
		disk += dimStyle.Render(" on disk")
	}

	line := brandStyle.Render("◈ uvm") + sep + brightStyle.Render(uvv) + sep + envs + sep + disk + sep + status
	return panelStyle(m.width, 3, colFrame).Render(ansi.Truncate(line, m.width-4, "…"))
}

func (m Model) renderFooter() string {
	var hints string
	switch {
	case m.notice != "":
		return okStyle.Render("  ✓ " + m.notice)
	case m.confirm != nil:
		hints = "type the name · enter delete · esc cancel"
	case m.typing:
		target := "environments"
		f := m.filter
		if m.mode == modeDetail {
			target, f = "packages", m.pkgFilter
		}
		return "  " + brightStyle.Render("filter "+target+": ") + fgStyle.Render(f) +
			warnStyle.Render("▏") + dimStyle.Render("  enter apply · esc clear")
	case m.mode == modeDetail:
		hints = fmt.Sprintf("↑/↓ scroll · esc back · s sort:%s · S reverse · / filter · D delete · q quit", m.pkgSort)
	default:
		hints = fmt.Sprintf("↑/↓ select · enter packages · s sort:%s · S reverse · / filter · D delete · r rescan · q quit", m.sortKey)
	}
	if f := m.activeFilter(); f != "" {
		hints = "filter=" + f + " · " + hints
	}
	return ansi.Truncate(dimStyle.Render("  "+hints), m.width, "…")
}

func (m Model) activeFilter() string {
	if m.mode == modeDetail {
		return m.pkgFilter
	}
	return m.filter
}

// --- environment list -------------------------------------------------------------

var envColumns = []column{
	{title: "KIND", width: 7},
	{title: "NAME"}, // flexible
	{title: "PYTHON", width: 7, prio: 4},
	{title: "PKGS", width: 4, right: true, prio: 3},
	{title: "SIZE", width: 8, right: true},
	{title: "USED", width: 10, right: true, prio: 1},
}

func (m Model) renderList(w, h int) string {
	innerW := w - 4
	now := time.Now()

	title := titleStyle.Render("ENVIRONMENTS ") + dimStyle.Render(fmt.Sprintf("(%d)", len(m.rows)))
	if m.filter != "" {
		title += dimStyle.Render(fmt.Sprintf(" of %d", len(m.envs)))
	}

	var b strings.Builder
	b.WriteString(title + "\n")
	if m.scanErr != nil {
		b.WriteString(errStyle.Render(truncate("scan error: "+m.scanErr.Error(), innerW)) + "\n")
	}

	cols := fitColumns(envColumns, innerW, 14)
	b.WriteString(headerRow(cols) + "\n")

	if len(m.rows) == 0 {
		switch {
		case m.discovering:
			b.WriteString(dimStyle.Render("  searching for environments…"))
		case m.filter != "":
			b.WriteString(dimStyle.Render("  no environments match"))
		default:
			b.WriteString(dimStyle.Render("  no uv environments found under " + strings.Join(tildeAll(m.opts.Roots), ", ")))
		}
		return panelStyle(w, h, colFrame).Render(b.String())
	}

	rows := m.listRows()
	end := min(m.listOffset+rows, len(m.rows))
	for i := m.listOffset; i < end; i++ {
		e := m.envs[m.rows[i]]
		cells := envCells(e, now)
		if i == m.selected {
			b.WriteString(selRowStyle.Width(innerW).Render(row(cols, cells, nil)))
		} else {
			b.WriteString(row(cols, cells, envStyles(e)))
		}
		if i < end-1 {
			b.WriteString("\n")
		}
	}
	return panelStyle(w, h, colFrame).Render(b.String())
}

func envCells(e uv.Environment, now time.Time) []string {
	pkgs, size := "…", "…"
	if e.Analyzed {
		pkgs = fmt.Sprintf("%d", len(e.Packages))
		size = uv.FormatBytes(e.Size)
	} else if e.Err != nil {
		pkgs, size = "!", "err"
	}
	return []string{
		e.Kind.String(),
		e.Name,
		e.Python,
		pkgs,
		size,
		uv.FormatAge(e.Used, now),
	}
}

func envStyles(e uv.Environment) []lipgloss.Style {
	kind := projectStyle
	switch e.Kind {
	case uv.KindTool:
		kind = toolStyle
	case uv.KindPython:
		kind = pythonStyle
	}
	name := fgStyle
	if !e.IsUV() {
		name = dimStyle // a foreign venv shown via --all
	}
	sizeStyle := fgStyle
	if e.Err != nil {
		sizeStyle = errStyle
	}
	return []lipgloss.Style{kind, name, dimStyle, dimStyle, sizeStyle, dimStyle}
}

// --- package detail -------------------------------------------------------------

var pkgColumns = []column{
	{title: "PACKAGE"}, // flexible
	{title: "VERSION", width: 12, prio: 3},
	{title: "SIZE", width: 8, right: true},
	{title: "SHARE", width: 5, right: true, prio: 4},
	{title: "", width: 10, prio: 2, raw: true}, // proportional bar
	{title: "FILES", width: 5, right: true, prio: 1},
	{title: "VIA", width: 4, prio: 5},
}

func (m Model) renderDetail(w, h int) string {
	innerW := w - 4
	e := m.current()
	if e == nil {
		return panelStyle(w, h, colFrame).Render(dimStyle.Render("nothing selected"))
	}

	kindStyle := envStyles(*e)[0]
	title := titleStyle.Render("◆ "+e.Name) + "  " + kindStyle.Render(e.Kind.String()) +
		dimStyle.Render(fmt.Sprintf(" · %s %s", e.Implementation, e.Python))
	if e.Analyzed {
		title += dimStyle.Render(fmt.Sprintf(" · %d packages · %s", len(e.Packages), uv.FormatBytes(e.Size)))
	}
	subtitle := dimStyle.Render(truncateLeft(uv.Tilde(e.Path), innerW))

	var b strings.Builder
	b.WriteString(ansi.Truncate(title, innerW, "…") + "\n" + subtitle + "\n")

	if !e.Analyzed {
		if e.Err != nil {
			b.WriteString(errStyle.Render(truncate("analysis failed: "+e.Err.Error(), innerW)))
		} else {
			b.WriteString(warnStyle.Render(spinnerFrames[m.frame%len(spinnerFrames)]) + dimStyle.Render(" analyzing…"))
		}
		return panelStyle(w, h, colFrame).Render(b.String())
	}

	cols := fitColumns(pkgColumns, innerW, 14)
	b.WriteString(headerRow(cols) + "\n")

	if len(m.pkgRows) == 0 {
		if m.pkgFilter != "" {
			b.WriteString(dimStyle.Render("  no packages match"))
		} else {
			b.WriteString(dimStyle.Render("  no packages installed"))
		}
		return panelStyle(w, h, colFrame).Render(b.String())
	}

	total := e.PackagesSize()
	rows := m.pkgListRows()
	end := min(m.pkgOffset+rows, len(m.pkgRows))
	for i := m.pkgOffset; i < end; i++ {
		p := e.Packages[m.pkgRows[i]]
		frac := 0.0
		if total > 0 {
			frac = float64(p.Size) / float64(total)
		}
		via := p.Installer
		if p.Editable {
			via = "edit"
		}
		cells := []string{
			p.Name, p.Version, uv.FormatBytes(p.Size),
			fmt.Sprintf("%.0f%%", frac*100), bar(frac, pkgColumns[4].width), fmt.Sprintf("%d", p.Files), via,
		}
		if i == m.pkgSel {
			b.WriteString(selRowStyle.Width(innerW).Render(row(cols, cells, nil)))
		} else {
			b.WriteString(row(cols, cells, []lipgloss.Style{pkgStyle, dimStyle, fgStyle, dimStyle, dimStyle, dimStyle, dimStyle}))
		}
		if i < end-1 {
			b.WriteString("\n")
		}
	}
	return panelStyle(w, h, colFrame).Render(b.String())
}

// --- right rail -----------------------------------------------------------------

// summaryMinH is the disk summary's footprint: border + title + 3 kinds +
// cache + cache path + blank + roots title + 1 root.
const summaryMinH = 11

// infoLines renders the SELECTED panel's content, one entry per line.
func (m Model) infoLines(innerW int) []string {
	lines := []string{titleStyle.Render("SELECTED")}
	e := m.current()
	if e == nil {
		return append(lines, dimStyle.Render("—"))
	}

	now := time.Now()
	const labelW = 9
	kv := func(k, v string, st lipgloss.Style) {
		lines = append(lines, dimStyle.Render(fit(k, labelW, false))+st.Render(truncateLeft(v, innerW-labelW)))
	}

	kv("name", e.Name, fgStyle)
	kv("kind", e.Kind.String(), envStyles(*e)[0])
	kv("path", uv.Tilde(e.Path), fgStyle)
	if e.Kind == uv.KindProject && e.Project != e.Path {
		kv("project", uv.Tilde(e.Project), fgStyle)
	}
	kv("python", e.Implementation+" "+e.Python, fgStyle)
	if e.Kind == uv.KindPython {
		if e.Platform != "" {
			kv("platform", e.Platform, dimStyle)
		}
	} else {
		base := "system"
		if e.Managed {
			base = "uv-managed"
		}
		if e.Home != "" {
			base += " · " + uv.Tilde(e.Home)
		}
		kv("base", base, fgStyle)
		if e.UV != "" {
			kv("uv", e.UV, fgStyle)
		} else {
			kv("uv", "not created by uv", warnStyle)
		}
	}
	if len(e.Entrypoints) > 0 {
		kv("commands", strings.Join(e.Entrypoints, ", "), brightStyle)
	}
	kv("created", uv.FormatAge(e.Created, now), fgStyle)
	kv("modified", uv.FormatAge(e.Modified, now), fgStyle)
	kv("used", uv.FormatAge(e.Used, now), fgStyle)
	switch {
	case e.Analyzed:
		kv("size", fmt.Sprintf("%s · %d files", uv.FormatBytes(e.Size), e.Files), fgStyle)
		kv("packages", fmt.Sprintf("%d · %s", len(e.Packages), uv.FormatBytes(e.PackagesSize())), fgStyle)
		if e.SharedSize() > 0 {
			kv("shared", uv.FormatBytes(e.SharedSize())+" counted in several packages", warnStyle)
		}
		kv("other", uv.FormatBytes(e.OtherSize()), dimStyle)
	case e.Err != nil:
		kv("error", e.Err.Error(), errStyle)
	default:
		kv("size", "analyzing…", dimStyle)
	}
	return lines
}

func (m Model) renderSummary(w, h int) string {
	innerW := w - 4

	type agg struct {
		n    int
		size int64
	}
	byKind := map[uv.Kind]agg{}
	for _, e := range m.envs {
		a := byKind[e.Kind]
		a.n++
		a.size += e.Size
		byKind[e.Kind] = a
	}

	var b strings.Builder
	b.WriteString(titleStyle.Render("DISK") + "\n")
	line := func(label string, st lipgloss.Style, n int, size string) {
		b.WriteString(st.Render(fit(label, 9, false)) +
			fgStyle.Render(fit(fmt.Sprintf("%d", n), 4, true)) + "  " +
			fgStyle.Render(fit(size, 9, true)) + "\n")
	}
	line("project", projectStyle, byKind[uv.KindProject].n, uv.FormatBytes(byKind[uv.KindProject].size))
	line("tool", toolStyle, byKind[uv.KindTool].n, uv.FormatBytes(byKind[uv.KindTool].size))
	line("python", pythonStyle, byKind[uv.KindPython].n, uv.FormatBytes(byKind[uv.KindPython].size))

	cache := "sizing…"
	if m.cacheDone {
		cache = uv.FormatBytes(m.cacheSize)
	}
	b.WriteString(dimStyle.Render(fit("cache", 9, false)) + fit("", 4, true) + "  " + fgStyle.Render(fit(cache, 9, true)) + "\n")
	b.WriteString(dimStyle.Render(truncateLeft(uv.Tilde(m.opts.Dirs.Cache), innerW)) + "\n")

	b.WriteString("\n" + dimStyle.Render("roots · depth "+fmt.Sprint(m.opts.MaxDepth)) + "\n")
	for _, r := range m.opts.Roots {
		b.WriteString(fgStyle.Render(truncateLeft(uv.Tilde(r), innerW)) + "\n")
	}

	out := strings.TrimRight(b.String(), "\n")
	return panelStyle(w, h, colFrame).Render(out)
}

func tildeAll(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = uv.Tilde(p)
	}
	return out
}
