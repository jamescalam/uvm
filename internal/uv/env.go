package uv

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Kind classifies where an environment came from.
type Kind int

const (
	KindProject Kind = iota // a .venv next to a pyproject (created by `uv sync` / `uv venv`)
	KindTool                // `uv tool install <pkg>` environment
	KindPython              // a uv-managed interpreter (`uv python install`)
)

func (k Kind) String() string {
	switch k {
	case KindProject:
		return "project"
	case KindTool:
		return "tool"
	case KindPython:
		return "python"
	}
	return "?"
}

// Environment is one discovered Python environment plus, once Analyze has
// run, its on-disk footprint and package inventory.
type Environment struct {
	Kind           Kind
	Name           string // display name: project dir, tool name, or interpreter key
	Path           string // environment root
	Project        string // KindProject: the directory that owns the .venv
	Python         string // "3.13.5"
	Implementation string // "CPython"
	Platform       string // KindPython: "macos-aarch64-none"
	UV             string // uv version that created it; "" for non-uv venvs
	Home           string // base interpreter's bin dir (pyvenv.cfg `home`)
	Managed        bool   // base interpreter is uv-managed
	SitePackages   string
	Entrypoints    []string // KindTool: installed console scripts

	Created  time.Time // birth time of pyvenv.cfg (mtime where the OS lacks birth times)
	Modified time.Time // last sync/install: newest of pyvenv.cfg and site-packages mtimes
	Used     time.Time // last interpreter launch (best effort, see usedTime)

	// Filled in by Analyze.
	Size       int64
	Files      int
	Packages   []Package
	Attributed int64 // unique bytes claimed by packages (≤ Size)
	Analyzed   bool
	Err        error
}

// PackagesSize sums the per-package sizes. It can exceed Attributed when
// distributions overlap (several opencv variants all shipping cv2/).
func (e Environment) PackagesSize() int64 {
	var n int64
	for _, p := range e.Packages {
		n += p.Size
	}
	return n
}

// SharedSize is how much of PackagesSize is double-counted across packages.
func (e Environment) SharedSize() int64 { return max(e.PackagesSize()-e.Attributed, 0) }

// OtherSize is the footprint no package accounts for: the interpreter link,
// activation scripts, bin/ shims, stray __pycache__.
func (e Environment) OtherSize() int64 { return max(e.Size-e.Attributed, 0) }

// IsUV reports whether uv created this environment.
func (e Environment) IsUV() bool { return e.Kind == KindPython || e.UV != "" }

// parsePyvenv reads a pyvenv.cfg into a key → value map (keys lower-cased).
func parsePyvenv(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cfg := map[string]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		cfg[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
	}
	return cfg, sc.Err()
}

var versionRe = regexp.MustCompile(`^\d+\.\d+(\.\d+)?`)

// normalizeVersion trims "3.12.3.final.0" (virtualenv) / "3.13.5" (uv, venv)
// down to major.minor.patch.
func normalizeVersion(v string) string {
	return versionRe.FindString(strings.TrimSpace(v))
}

// findSitePackages locates the environment's site-packages directory.
func findSitePackages(root string) string {
	if m, _ := filepath.Glob(filepath.Join(root, "lib", "python*", "site-packages")); len(m) > 0 {
		return m[0]
	}
	if m, _ := filepath.Glob(filepath.Join(root, "lib", "pypy*", "site-packages")); len(m) > 0 {
		return m[0]
	}
	if p := filepath.Join(root, "Lib", "site-packages"); isDir(p) {
		return p
	}
	return ""
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// usedTime estimates when the interpreter last started. On every launch
// Python's site.py lists site-packages (looking for .pth files), which bumps
// the directory's atime; a base interpreter also reads os.pyc from the stdlib
// __pycache__. We take the newest of those. Linux `relatime` mounts only
// refresh atime once a day, so treat it as a floor, not an exact time.
func usedTime(root, sitePackages string) time.Time {
	var best time.Time
	consider := func(p string) {
		if fi, err := os.Stat(p); err == nil {
			if at, _ := fileTimes(fi); at.After(best) {
				best = at
			}
		}
	}
	if sitePackages != "" {
		consider(sitePackages)
	}
	for _, pat := range []string{
		filepath.Join(root, "lib", "python*", "__pycache__", "os.*.pyc"),
		filepath.Join(root, "Lib", "__pycache__", "os.*.pyc"),
	} {
		if m, _ := filepath.Glob(pat); len(m) > 0 {
			for _, p := range m {
				consider(p)
			}
		}
	}
	return best
}

func maxTime(ts ...time.Time) time.Time {
	var best time.Time
	for _, t := range ts {
		if t.After(best) {
			best = t
		}
	}
	return best
}
