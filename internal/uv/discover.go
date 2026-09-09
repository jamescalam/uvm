package uv

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Options controls discovery.
type Options struct {
	Dirs           Dirs
	Roots          []string // directories to search for project .venvs
	MaxDepth       int      // how deep below each root to look (0 = root only)
	IncludeForeign bool     // also list virtualenvs that uv did not create
}

// skipDirs are never descended into while looking for project venvs: version
// control, package caches, and OS trees that are huge and never hold a .venv.
var skipDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true,
	"node_modules": true, "__pycache__": true, "site-packages": true,
	"Library": true, "Applications": true, ".Trash": true,
	".cache": true, ".npm": true, ".nvm": true, ".pnpm": true, ".yarn": true,
	".cargo": true, ".rustup": true, ".gradle": true, ".m2": true,
	".docker": true, ".vscode": true, ".cursor": true, ".ollama": true,
	".pyenv": true, ".conda": true, "miniconda3": true, "anaconda3": true,
	"go": true,
}

// venvDirNames are conventional venv folder names; when the venv lives in one
// of these its display name comes from the parent (the project).
var venvDirNames = map[string]bool{".venv": true, "venv": true, ".env": true, "env": true, ".virtualenv": true}

// Discover lists tool environments, managed interpreters, and project venvs
// under the configured roots. Environments come back sorted by kind then
// name; sizes and packages are not populated (see Analyze).
func Discover(ctx context.Context, opts Options) ([]Environment, error) {
	var envs []Environment
	seen := map[string]bool{}
	add := func(e Environment) {
		key := e.Path
		if rp, err := filepath.EvalSymlinks(e.Path); err == nil {
			key = rp
		}
		if seen[key] {
			return
		}
		seen[key] = true
		envs = append(envs, e)
	}

	if entries, err := os.ReadDir(opts.Dirs.Tools); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			if e, ok := loadVenv(filepath.Join(opts.Dirs.Tools, ent.Name()), KindTool, opts.Dirs); ok {
				add(e)
			}
		}
	}

	if entries, err := os.ReadDir(opts.Dirs.Python); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() || strings.HasPrefix(ent.Name(), ".") {
				continue
			}
			if e, ok := loadInterpreter(filepath.Join(opts.Dirs.Python, ent.Name())); ok {
				add(e)
			}
		}
	}

	for _, root := range opts.Roots {
		if err := walkProjects(ctx, root, opts, add); err != nil {
			return envs, err
		}
	}

	// A managed interpreter is "used" whenever any environment built on it
	// runs — venvs exec the base binary directly, and that's a far stronger
	// signal than the interpreter directory's own atimes.
	for i := range envs {
		if envs[i].Kind != KindPython {
			continue
		}
		prefix := envs[i].Path + string(filepath.Separator)
		for _, other := range envs {
			if other.Kind != KindPython && strings.HasPrefix(other.Home, prefix) && other.Used.After(envs[i].Used) {
				envs[i].Used = other.Used
			}
		}
	}

	sort.Slice(envs, func(i, j int) bool {
		if envs[i].Kind != envs[j].Kind {
			return envs[i].Kind < envs[j].Kind
		}
		if a, b := strings.ToLower(envs[i].Name), strings.ToLower(envs[j].Name); a != b {
			return a < b
		}
		return envs[i].Path < envs[j].Path
	})
	return envs, nil
}

// walkProjects searches root for directories containing a pyvenv.cfg.
func walkProjects(ctx context.Context, root string, opts Options, add func(Environment)) error {
	root = filepath.Clean(root)
	uvOwned := []string{opts.Dirs.Python, opts.Dirs.Tools, opts.Dirs.Cache}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir // permission denied etc: skip the subtree
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if path != root {
			rel, _ := filepath.Rel(root, path)
			// depth 1 = a direct child of root; anything deeper than
			// MaxDepth is neither checked nor descended into.
			if strings.Count(rel, string(filepath.Separator))+1 > opts.MaxDepth {
				return fs.SkipDir
			}
			if skipDirs[d.Name()] {
				return fs.SkipDir
			}
			for _, owned := range uvOwned {
				if owned != "" && (path == owned || strings.HasPrefix(path, owned+string(filepath.Separator))) {
					return fs.SkipDir
				}
			}
		}
		if _, statErr := os.Stat(filepath.Join(path, "pyvenv.cfg")); statErr == nil {
			if e, ok := loadVenv(path, KindProject, opts.Dirs); ok && (e.IsUV() || opts.IncludeForeign) {
				add(e)
			}
			return fs.SkipDir // never descend into an environment
		}
		return nil
	})
}

// loadVenv builds an Environment from a directory holding a pyvenv.cfg.
func loadVenv(root string, kind Kind, dirs Dirs) (Environment, bool) {
	cfgPath := filepath.Join(root, "pyvenv.cfg")
	cfg, err := parsePyvenv(cfgPath)
	if err != nil {
		return Environment{}, false
	}
	e := Environment{Kind: kind, Path: root}
	e.Python = normalizeVersion(cfg["version_info"])
	if e.Python == "" {
		e.Python = normalizeVersion(cfg["version"])
	}
	e.Implementation = cfg["implementation"]
	if e.Implementation == "" {
		e.Implementation = "CPython"
	}
	e.UV = cfg["uv"]
	e.Home = cfg["home"]
	e.Managed = dirs.Python != "" && strings.HasPrefix(e.Home, dirs.Python+string(filepath.Separator))

	switch kind {
	case KindTool:
		e.Name = filepath.Base(root)
		e.Entrypoints = readReceiptEntrypoints(filepath.Join(root, "uv-receipt.toml"))
	default:
		if venvDirNames[filepath.Base(root)] {
			e.Project = filepath.Dir(root)
		} else {
			e.Project = root
		}
		e.Name = filepath.Base(e.Project)
	}

	e.SitePackages = findSitePackages(root)
	if fi, err := os.Stat(cfgPath); err == nil {
		_, born := fileTimes(fi)
		e.Created = born
		if e.Created.IsZero() {
			e.Created = fi.ModTime()
		}
		e.Modified = fi.ModTime()
	}
	if e.SitePackages != "" {
		if fi, err := os.Stat(e.SitePackages); err == nil {
			e.Modified = maxTime(e.Modified, fi.ModTime())
		}
	}
	e.Used = usedTime(root, e.SitePackages)
	return e, true
}

// loadInterpreter builds an Environment for a uv-managed interpreter directory
// such as cpython-3.13.5-macos-aarch64-none.
func loadInterpreter(root string) (Environment, bool) {
	name := filepath.Base(root)
	parts := strings.SplitN(name, "-", 3)
	if len(parts) < 2 || normalizeVersion(parts[1]) == "" {
		return Environment{}, false
	}
	if !isDir(filepath.Join(root, "bin")) && !isDir(filepath.Join(root, "Lib")) {
		return Environment{}, false
	}
	e := Environment{
		Kind:           KindPython,
		Name:           parts[0] + "-" + parts[1],
		Path:           root,
		Python:         normalizeVersion(parts[1]),
		Implementation: implementationName(parts[0]),
		Managed:        true,
		Home:           filepath.Join(root, "bin"),
	}
	if len(parts) == 3 {
		e.Platform = parts[2]
	}
	e.SitePackages = findSitePackages(root)
	if fi, err := os.Stat(root); err == nil {
		_, born := fileTimes(fi)
		e.Created = born
		if e.Created.IsZero() {
			e.Created = fi.ModTime()
		}
		e.Modified = fi.ModTime()
	}
	if e.SitePackages != "" {
		if fi, err := os.Stat(e.SitePackages); err == nil {
			e.Modified = maxTime(e.Modified, fi.ModTime())
		}
	}
	e.Used = usedTime(root, e.SitePackages)
	return e, true
}

func implementationName(key string) string {
	switch strings.ToLower(key) {
	case "cpython":
		return "CPython"
	case "pypy":
		return "PyPy"
	case "graalpy":
		return "GraalPy"
	}
	return key
}

var receiptNameRe = regexp.MustCompile(`name\s*=\s*"([^"]+)"`)

// readReceiptEntrypoints pulls the console-script names out of a tool's
// uv-receipt.toml. The file is tiny and regular, so a regex over the
// `entrypoints = [...]` block beats pulling in a TOML dependency.
func readReceiptEntrypoints(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	s := string(data)
	i := strings.Index(s, "entrypoints")
	if i < 0 {
		return nil
	}
	s = s[i:]
	if j := strings.Index(s, "]"); j >= 0 {
		s = s[:j]
	}
	var names []string
	for _, m := range receiptNameRe.FindAllStringSubmatch(s, -1) {
		names = append(names, m[1])
	}
	return names
}
