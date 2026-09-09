// Package tui renders the environment inventory as a dashboard: the
// environment table on the left (which swaps to the selected environment's
// package table on enter), with the selected environment's details and a
// disk summary on the right.
package tui

import (
	"cmp"
	"context"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aurelio-labs/uv-manager/internal/uv"
)

type mode int

const (
	modeList mode = iota
	modeDetail
)

type sortKey int

const (
	sortName sortKey = iota
	sortSize
	sortUsed
	sortModified
	sortPython
	sortPackages
	sortKeyCount
)

func (k sortKey) String() string {
	return [...]string{"name", "size", "used", "modified", "python", "packages"}[k]
}

// descByDefault: sizes and times read best largest/newest first.
func (k sortKey) descByDefault() bool { return k != sortName }

type pkgSortKey int

const (
	pkgSortSize pkgSortKey = iota
	pkgSortName
)

func (k pkgSortKey) String() string { return [...]string{"size", "name"}[k] }

const animInterval = 120 * time.Millisecond

type animMsg time.Time

// Model is the root Bubble Tea model.
type Model struct {
	opts        uv.Options
	concurrency int
	uvVersion   string

	ch     chan tea.Msg
	gen    int
	ctx    context.Context
	cancel context.CancelFunc

	envs        []uv.Environment
	rows        []int // indices into envs after filter + sort
	discovering bool
	analyzed    int
	done        bool
	scanErr     error
	scannedAt   time.Time
	cacheSize   int64
	cacheFiles  int
	cacheDone   bool

	mode     mode
	sortKey  sortKey
	sortDesc bool
	filter   string
	typing   bool // filter input is capturing keys

	selected   int // index into rows
	selPath    string
	listOffset int

	pkgRows   []int // indices into the selected env's Packages
	pkgSort   pkgSortKey
	pkgDesc   bool
	pkgSel    int
	pkgOffset int
	pkgFilter string

	confirm     *confirmState // delete confirmation popup, nil when closed
	notice      string        // transient footer message (e.g. "deleted …")
	noticeUntil time.Time

	frame         int
	width, height int
	quitting      bool
}

// confirmState is the delete popup: the environment on the block, what the
// user has typed so far, and the in-flight / failed removal.
type confirmState struct {
	env      uv.Environment
	typed    string
	deleting bool
	err      error
}

// matches reports whether the typed text equals the environment's name.
func (c confirmState) matches() bool { return c.typed == c.env.Name }

type deletedMsg struct {
	env uv.Environment
	err error
}

func deleteCmd(e uv.Environment, dirs uv.Dirs) tea.Cmd {
	return func() tea.Msg {
		return deletedMsg{env: e, err: uv.Delete(context.Background(), e, dirs)}
	}
}

// New builds the root model. uvVersion is shown in the header ("" if uv
// isn't installed).
func New(opts uv.Options, concurrency int, uvVersion string) Model {
	m := Model{
		opts:        opts,
		concurrency: concurrency,
		uvVersion:   uvVersion,
		sortKey:     sortName,
		pkgSort:     pkgSortSize,
		pkgDesc:     true,
	}
	m.prepareScan()
	return m
}

func animTick() tea.Cmd {
	return tea.Tick(animInterval, func(t time.Time) tea.Msg { return animMsg(t) })
}

// prepareScan resets scan state for a fresh generation: a new channel and
// context, nothing discovered yet. It mutates, so it runs from New (before
// the program copies the model) and from Update (whose result is kept) —
// never from Init, whose receiver copy is discarded.
func (m *Model) prepareScan() {
	if m.cancel != nil {
		m.cancel()
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.gen++
	m.ch = make(chan tea.Msg, 64)
	m.envs, m.rows = nil, nil
	m.discovering, m.done, m.analyzed = true, false, 0
	m.scanErr = nil
	m.cacheDone, m.cacheSize, m.cacheFiles = false, 0, 0
}

// launchScan starts the background pipeline for the prepared generation.
func (m Model) launchScan() tea.Cmd {
	startScan(m.ctx, m.gen, m.opts, m.concurrency, m.ch)
	return waitMsg(m.ch)
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.launchScan(), animTick())
}

// --- update -------------------------------------------------------------------

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampScroll()
		m.clampPkgScroll()

	case tea.KeyMsg:
		return m.onKey(msg)

	case animMsg:
		m.frame++
		if m.notice != "" && time.Now().After(m.noticeUntil) {
			m.notice = ""
		}
		return m, animTick()

	case deletedMsg:
		if m.confirm == nil {
			return m, nil
		}
		if msg.err != nil {
			m.confirm.deleting = false
			m.confirm.err = msg.err
			return m, nil
		}
		m.confirm = nil
		m.removeEnv(msg.env.Path)
		m.mode = modeList
		m.notice = "deleted " + msg.env.Name
		if msg.env.Analyzed {
			m.notice += " · freed " + uv.FormatBytes(msg.env.Size)
		}
		m.noticeUntil = time.Now().Add(6 * time.Second)
		return m, nil

	case discoveredMsg:
		if msg.gen != m.gen {
			return m, waitMsg(m.ch)
		}
		m.discovering = false
		m.scanErr = msg.err
		m.envs = msg.envs
		m.rebuildRows()
		return m, waitMsg(m.ch)

	case analyzedMsg:
		if msg.gen != m.gen {
			return m, waitMsg(m.ch)
		}
		for i := range m.envs {
			if m.envs[i].Path == msg.env.Path {
				m.envs[i] = msg.env
				break
			}
		}
		m.analyzed++
		m.rebuildRows()
		if m.mode == modeDetail {
			m.rebuildPkgRows()
		}
		return m, waitMsg(m.ch)

	case cacheSizedMsg:
		if msg.gen == m.gen {
			m.cacheSize, m.cacheFiles, m.cacheDone = msg.size, msg.files, true
		}
		return m, waitMsg(m.ch)

	case scanDoneMsg:
		if msg.gen == m.gen {
			m.done = true
			m.scannedAt = time.Now()
		}
		return m, nil
	}
	return m, nil
}

func (m Model) onKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		m.quitting = true
		return m, tea.Quit
	}

	if m.confirm != nil {
		return m.onConfirmKey(msg)
	}
	if m.typing {
		return m.onFilterKey(msg), nil
	}

	switch msg.String() {
	case "q":
		m.quitting = true
		return m, tea.Quit
	case "r":
		if m.done || m.scanErr != nil {
			m.mode = modeList
			m.prepareScan()
			return m, m.launchScan()
		}
		return m, nil
	case "/":
		m.typing = true
		return m, nil
	case "D":
		if e := m.current(); e != nil {
			m.confirm = &confirmState{env: *e}
		}
		return m, nil
	}

	if m.mode == modeDetail {
		return m.onDetailKey(msg), nil
	}
	return m.onListKey(msg), nil
}

// onConfirmKey drives the delete popup. Nothing is removed until the typed
// text equals the environment's name and enter is pressed.
func (m Model) onConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	c := m.confirm
	if c.deleting {
		return m, nil
	}
	if c.err != nil {
		switch msg.Type {
		case tea.KeyEsc, tea.KeyEnter:
			m.confirm = nil
		}
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEsc:
		m.confirm = nil
	case tea.KeyEnter:
		if c.matches() {
			c.deleting = true
			return m, deleteCmd(c.env, m.opts.Dirs)
		}
	case tea.KeyBackspace:
		if r := []rune(c.typed); len(r) > 0 {
			c.typed = string(r[:len(r)-1])
		}
	case tea.KeyRunes:
		if !msg.Alt { // alt+x is never part of a name (and is what esc+x looks like when typed fast)
			c.typed += string(msg.Runes)
		}
	case tea.KeySpace:
		c.typed += " "
	}
	return m, nil
}

// removeEnv drops an environment from the model after it is gone from disk.
func (m *Model) removeEnv(path string) {
	for i := range m.envs {
		if m.envs[i].Path == path {
			m.envs = append(m.envs[:i], m.envs[i+1:]...)
			break
		}
	}
	m.rebuildRows()
}

// dependents counts environments whose base interpreter lives inside e.
func (m Model) dependents(e uv.Environment) int {
	if e.Kind != uv.KindPython {
		return 0
	}
	n := 0
	prefix := e.Path + "/"
	for _, o := range m.envs {
		if o.Kind != uv.KindPython && strings.HasPrefix(o.Home, prefix) {
			n++
		}
	}
	return n
}

func (m Model) onFilterKey(msg tea.KeyMsg) Model {
	cur := &m.filter
	if m.mode == modeDetail {
		cur = &m.pkgFilter
	}
	switch msg.Type {
	case tea.KeyEsc:
		*cur = ""
		m.typing = false
	case tea.KeyEnter:
		m.typing = false
	case tea.KeyBackspace:
		if r := []rune(*cur); len(r) > 0 {
			*cur = string(r[:len(r)-1])
		}
	case tea.KeyRunes, tea.KeySpace:
		*cur += string(msg.Runes)
		if msg.Type == tea.KeySpace {
			*cur += " "
		}
	default:
		return m
	}
	if m.mode == modeDetail {
		m.pkgSel, m.pkgOffset = 0, 0
		m.rebuildPkgRows()
	} else {
		m.rebuildRows()
	}
	return m
}

func (m Model) onListKey(msg tea.KeyMsg) Model {
	switch msg.String() {
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "pgup", "ctrl+u":
		m.move(-m.listRows())
	case "pgdown", "ctrl+d":
		m.move(m.listRows())
	case "g", "home":
		m.move(-len(m.rows))
	case "G", "end":
		m.move(len(m.rows))
	case "enter", "l", "right":
		if len(m.rows) > 0 {
			m.mode = modeDetail
			m.pkgSel, m.pkgOffset, m.pkgFilter = 0, 0, ""
			m.rebuildPkgRows()
		}
	case "s":
		m.sortKey = (m.sortKey + 1) % sortKeyCount
		m.sortDesc = m.sortKey.descByDefault()
		m.resort()
	case "S":
		m.sortDesc = !m.sortDesc
		m.resort()
	}
	return m
}

// resort applies a user-requested ordering and jumps to the top. Background
// updates keep the cursor on the same environment (rebuildRows), but after
// an explicit sort people expect to be looking at the first row.
func (m *Model) resort() {
	m.selPath = ""
	m.listOffset = 0
	m.rebuildRows()
}

func (m Model) onDetailKey(msg tea.KeyMsg) Model {
	switch msg.String() {
	case "esc", "backspace", "h", "left":
		m.mode = modeList
		m.pkgFilter = ""
	case "up", "k":
		m.movePkg(-1)
	case "down", "j":
		m.movePkg(1)
	case "pgup", "ctrl+u":
		m.movePkg(-m.pkgListRows())
	case "pgdown", "ctrl+d":
		m.movePkg(m.pkgListRows())
	case "g", "home":
		m.movePkg(-len(m.pkgRows))
	case "G", "end":
		m.movePkg(len(m.pkgRows))
	case "s":
		if m.pkgSort == pkgSortSize {
			m.pkgSort, m.pkgDesc = pkgSortName, false
		} else {
			m.pkgSort, m.pkgDesc = pkgSortSize, true
		}
		m.rebuildPkgRows()
	case "S":
		m.pkgDesc = !m.pkgDesc
		m.rebuildPkgRows()
	}
	return m
}

func (m *Model) move(delta int) {
	if len(m.rows) == 0 {
		return
	}
	m.selected = min(max(m.selected+delta, 0), len(m.rows)-1)
	m.selPath = m.envs[m.rows[m.selected]].Path
	m.clampScroll()
}

func (m *Model) movePkg(delta int) {
	if len(m.pkgRows) == 0 {
		return
	}
	m.pkgSel = min(max(m.pkgSel+delta, 0), len(m.pkgRows)-1)
	m.clampPkgScroll()
}

// --- derived rows ---------------------------------------------------------------

// rebuildRows recomputes the visible, ordered environment list and keeps the
// selection on the same environment across re-sorts (sizes arriving from the
// analyzer reorder a size-sorted table constantly).
func (m *Model) rebuildRows() {
	f := strings.ToLower(m.filter)
	m.rows = m.rows[:0]
	for i, e := range m.envs {
		if f == "" || matchesEnv(e, f) {
			m.rows = append(m.rows, i)
		}
	}
	sort.SliceStable(m.rows, func(a, b int) bool {
		return m.less(m.envs[m.rows[a]], m.envs[m.rows[b]])
	})
	m.selected = 0
	for i, idx := range m.rows {
		if m.envs[idx].Path == m.selPath {
			m.selected = i
			break
		}
	}
	if len(m.rows) > 0 {
		m.selPath = m.envs[m.rows[m.selected]].Path
	}
	m.clampScroll()
}

func matchesEnv(e uv.Environment, f string) bool {
	return strings.Contains(strings.ToLower(e.Name), f) ||
		strings.Contains(strings.ToLower(uv.Tilde(e.Path)), f) ||
		strings.Contains(e.Python, f) ||
		strings.Contains(e.Kind.String(), f)
}

func (m Model) less(a, b uv.Environment) bool {
	var c int
	switch m.sortKey {
	case sortSize:
		c = cmp.Compare(a.Size, b.Size)
	case sortUsed:
		c = a.Used.Compare(b.Used)
	case sortModified:
		c = a.Modified.Compare(b.Modified)
	case sortPython:
		c = compareVersions(a.Python, b.Python)
	case sortPackages:
		c = cmp.Compare(len(a.Packages), len(b.Packages))
	default:
		c = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	}
	if c != 0 {
		if m.sortDesc {
			return c > 0
		}
		return c < 0
	}
	// Ties always fall back to name, ascending, so the order is stable.
	if c = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
		return c < 0
	}
	return a.Path < b.Path
}

// compareVersions orders dotted numeric versions ("3.9.6" < "3.13.5").
func compareVersions(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(as), len(bs)); i++ {
		var x, y int
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return cmp.Compare(x, y)
		}
	}
	return 0
}

// current returns the selected environment, or nil.
func (m Model) current() *uv.Environment {
	if m.selected < 0 || m.selected >= len(m.rows) {
		return nil
	}
	return &m.envs[m.rows[m.selected]]
}

func (m *Model) rebuildPkgRows() {
	m.pkgRows = m.pkgRows[:0]
	e := m.current()
	if e == nil {
		return
	}
	f := strings.ToLower(m.pkgFilter)
	for i, p := range e.Packages {
		if f == "" || strings.Contains(strings.ToLower(p.Name), f) || strings.Contains(strings.ToLower(p.Summary), f) {
			m.pkgRows = append(m.pkgRows, i)
		}
	}
	pk := e.Packages
	sort.SliceStable(m.pkgRows, func(a, b int) bool {
		x, y := pk[m.pkgRows[a]], pk[m.pkgRows[b]]
		var c int
		if m.pkgSort == pkgSortSize {
			c = cmp.Compare(x.Size, y.Size)
		} else {
			c = strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
		}
		if c != 0 {
			if m.pkgDesc {
				return c > 0
			}
			return c < 0
		}
		return strings.ToLower(x.Name) < strings.ToLower(y.Name)
	})
	if m.pkgSel >= len(m.pkgRows) {
		m.pkgSel = max(0, len(m.pkgRows)-1)
	}
	m.clampPkgScroll()
}

// --- scrolling ------------------------------------------------------------------

func (m *Model) clampScroll() {
	rows := m.listRows()
	if m.selected < m.listOffset {
		m.listOffset = m.selected
	}
	if m.selected >= m.listOffset+rows {
		m.listOffset = m.selected - rows + 1
	}
	m.listOffset = max(m.listOffset, 0)
}

func (m *Model) clampPkgScroll() {
	rows := m.pkgListRows()
	if m.pkgSel < m.pkgOffset {
		m.pkgOffset = m.pkgSel
	}
	if m.pkgSel >= m.pkgOffset+rows {
		m.pkgOffset = m.pkgSel - rows + 1
	}
	m.pkgOffset = max(m.pkgOffset, 0)
}

// listRows is how many environment rows fit: border(2) + title + header.
func (m Model) listRows() int {
	_, _, bodyH := m.dims()
	n := bodyH - 4
	if m.scanErr != nil {
		n--
	}
	return max(n, 1)
}

// pkgListRows is how many package rows fit: border(2) + title + path + header.
func (m Model) pkgListRows() int {
	_, _, bodyH := m.dims()
	return max(bodyH-5, 1)
}

// dims computes the column footprints for the current terminal size. The
// right rail (details + summary) is hidden on narrow terminals.
func (m Model) dims() (leftW, rightW, bodyH int) {
	headerH, footerH := 3, 1
	bodyH = m.height - headerH - footerH
	if m.width >= 100 {
		rightW = min(max(m.width*30/100, 38), 52)
	}
	leftW = m.width - rightW
	return
}
