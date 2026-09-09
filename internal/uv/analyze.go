package uv

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Package is one installed distribution, sized from its RECORD manifest.
type Package struct {
	Name      string
	Version   string
	Summary   string
	Installer string // contents of INSTALLER: "uv", "pip", …
	Editable  bool   // installed with -e / as a workspace member
	Size      int64  // bytes across RECORD-listed files plus their __pycache__ .pyc
	Files     int
}

// Analyze fills in the environment's total footprint and package inventory.
// It is the slow part of a scan (a full directory walk), so callers run it
// off the UI thread.
func Analyze(ctx context.Context, e *Environment) error {
	size, files, err := DirSize(ctx, e.Path)
	if err != nil {
		e.Err = err
		return err
	}
	e.Size, e.Files = size, files
	if e.SitePackages != "" {
		pkgs, attributed, err := ScanPackages(ctx, e.SitePackages)
		if err != nil {
			e.Err = err
			return err
		}
		e.Packages, e.Attributed = pkgs, attributed
	}
	e.Analyzed = true
	return nil
}

// DirSize walks root summing logical file sizes. Symlinks are not followed
// (a venv's bin/python is a link to the base interpreter and must not count).
func DirSize(ctx context.Context, root string) (size int64, files int, err error) {
	n := 0
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			if d != nil && d.IsDir() && path != root {
				return fs.SkipDir
			}
			if path == root {
				return werr
			}
			return nil
		}
		n++
		if n%2048 == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		size += info.Size()
		files++
		return nil
	})
	return size, files, err
}

// ScanPackages reads every *.dist-info in site-packages and sizes each
// distribution from its RECORD manifest. Results are sorted by size, largest
// first. attributed is the number of unique bytes the packages account for:
// distributions can claim the same files (opencv-python and
// opencv-python-headless both ship cv2/), so the per-package sizes can sum
// to more than what is on disk.
func ScanPackages(ctx context.Context, sitePackages string) (pkgs []Package, attributed int64, err error) {
	entries, err := os.ReadDir(sitePackages)
	if err != nil {
		return nil, 0, err
	}
	pyc := newPycIndex()
	seen := map[string]struct{}{}
	for _, ent := range entries {
		if ctx.Err() != nil {
			return pkgs, attributed, ctx.Err()
		}
		if !ent.IsDir() || !strings.HasSuffix(ent.Name(), ".dist-info") {
			continue
		}
		p, unique := readDistInfo(sitePackages, filepath.Join(sitePackages, ent.Name()), pyc, seen)
		pkgs = append(pkgs, p)
		attributed += unique
	}
	sort.Slice(pkgs, func(i, j int) bool {
		if pkgs[i].Size != pkgs[j].Size {
			return pkgs[i].Size > pkgs[j].Size
		}
		return strings.ToLower(pkgs[i].Name) < strings.ToLower(pkgs[j].Name)
	})
	return pkgs, attributed, nil
}

// readDistInfo parses one dist-info directory. unique is the portion of the
// package's size made of files no earlier package already claimed.
func readDistInfo(sitePackages, dir string, pyc *pycIndex, seen map[string]struct{}) (p Package, unique int64) {
	// Fallback name/version from the directory: "requests-2.32.3.dist-info".
	base := strings.TrimSuffix(filepath.Base(dir), ".dist-info")
	if i := strings.LastIndexByte(base, '-'); i > 0 {
		p.Name, p.Version = base[:i], base[i+1:]
	} else {
		p.Name = base
	}

	if f, err := os.Open(filepath.Join(dir, "METADATA")); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if line == "" {
				break // end of headers; the description body follows
			}
			k, v, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			v = strings.TrimSpace(v)
			switch strings.ToLower(k) {
			case "name":
				p.Name = v
			case "version":
				p.Version = v
			case "summary":
				p.Summary = v
			}
		}
		f.Close()
	}

	if b, err := os.ReadFile(filepath.Join(dir, "INSTALLER")); err == nil {
		p.Installer = strings.TrimSpace(string(b))
	}

	if b, err := os.ReadFile(filepath.Join(dir, "direct_url.json")); err == nil {
		var du struct {
			DirInfo struct {
				Editable bool `json:"editable"`
			} `json:"dir_info"`
		}
		if json.Unmarshal(b, &du) == nil && du.DirInfo.Editable {
			p.Editable = true
		}
	}

	p.Size, p.Files, unique = recordSize(sitePackages, filepath.Join(dir, "RECORD"), pyc, seen)
	return p, unique
}

// recordSize sums the on-disk size of every path listed in a RECORD file.
// RECORD rows are `path,sha256=…,size`; we stat each path (so the number
// matches disk, including files modified post-install) and fall back to the
// declared size when a file is missing. Compiled .pyc siblings are added on
// top since they aren't in RECORD but are very much on disk.
func recordSize(sitePackages, recordPath string, pyc *pycIndex, seen map[string]struct{}) (size int64, files int, unique int64) {
	f, err := os.Open(recordPath)
	if err != nil {
		return 0, 0, 0
	}
	// claim records a file against this package, once across all packages.
	claim := func(path string, n int64) {
		size += n
		files++
		if _, dup := seen[path]; !dup {
			seen[path] = struct{}{}
			unique += n
		}
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil || len(rec) == 0 || rec[0] == "" {
			continue
		}
		rel := filepath.FromSlash(rec[0])
		abs := rel
		if !filepath.IsAbs(rel) {
			abs = filepath.Join(sitePackages, rel)
		}
		if info, err := os.Lstat(abs); err == nil {
			if info.IsDir() {
				continue
			}
			claim(abs, info.Size())
		} else if len(rec) >= 3 {
			if n, err := strconv.ParseInt(strings.TrimSpace(rec[2]), 10, 64); err == nil {
				claim(abs, n)
			}
		}
		if strings.HasSuffix(rel, ".py") {
			for _, c := range pyc.lookup(abs) {
				claim(c.path, c.size)
			}
		}
	}
	return size, files, unique
}

// pycIndex caches the contents of __pycache__ directories so sizing a
// package's compiled bytecode costs one ReadDir per source directory rather
// than a glob per .py file.
type pycIndex struct {
	dirs map[string]map[string][]pycFile // __pycache__ dir → module stem → compiled files
}

type pycFile struct {
	path string
	size int64
}

func newPycIndex() *pycIndex { return &pycIndex{dirs: map[string]map[string][]pycFile{}} }

// lookup returns the .pyc files compiled from pyPath.
func (x *pycIndex) lookup(pyPath string) []pycFile {
	cacheDir := filepath.Join(filepath.Dir(pyPath), "__pycache__")
	idx, ok := x.dirs[cacheDir]
	if !ok {
		idx = map[string][]pycFile{}
		if entries, err := os.ReadDir(cacheDir); err == nil {
			for _, ent := range entries {
				if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".pyc") {
					continue
				}
				// "os.cpython-313.pyc" / "os.cpython-313.opt-1.pyc" → "os"
				stem := ent.Name()
				if i := strings.IndexByte(stem, '.'); i >= 0 {
					stem = stem[:i]
				}
				if info, err := ent.Info(); err == nil {
					idx[stem] = append(idx[stem], pycFile{path: filepath.Join(cacheDir, ent.Name()), size: info.Size()})
				}
			}
		}
		x.dirs[cacheDir] = idx
	}
	return idx[strings.TrimSuffix(filepath.Base(pyPath), ".py")]
}
