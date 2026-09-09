package uv

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// makeVenv lays down a minimal venv: pyvenv.cfg, site-packages, and one
// distribution with a RECORD manifest plus compiled bytecode.
func makeVenv(t *testing.T, root string, uvCreated bool) {
	t.Helper()
	sp := filepath.Join(root, "lib", "python3.13", "site-packages")
	mustMkdir(t, sp)
	cfg := "home = /opt/python/bin\nimplementation = CPython\nversion_info = 3.13.5\ninclude-system-site-packages = false\n"
	if uvCreated {
		cfg += "uv = 0.7.19\n"
	}
	mustWrite(t, filepath.Join(root, "pyvenv.cfg"), cfg)

	pkg := filepath.Join(sp, "demo")
	mustMkdir(t, filepath.Join(pkg, "__pycache__"))
	mustWrite(t, filepath.Join(pkg, "__init__.py"), strings.Repeat("x", 100))
	mustWrite(t, filepath.Join(pkg, "core.py"), strings.Repeat("y", 250))
	mustWrite(t, filepath.Join(pkg, "__pycache__", "__init__.cpython-313.pyc"), strings.Repeat("b", 40))
	mustWrite(t, filepath.Join(pkg, "__pycache__", "core.cpython-313.pyc"), strings.Repeat("b", 60))
	mustWrite(t, filepath.Join(pkg, "__pycache__", "core.cpython-313.opt-1.pyc"), strings.Repeat("b", 10))

	di := filepath.Join(sp, "demo-1.2.3.dist-info")
	mustMkdir(t, di)
	mustWrite(t, filepath.Join(di, "METADATA"), "Metadata-Version: 2.4\nName: Demo-Pkg\nVersion: 1.2.3\nSummary: a demo\n\nlong description\n")
	mustWrite(t, filepath.Join(di, "INSTALLER"), "uv\n")
	mustWrite(t, filepath.Join(di, "RECORD"),
		"demo/__init__.py,sha256=abc,100\n"+
			"demo/core.py,sha256=def,250\n"+
			"demo-1.2.3.dist-info/METADATA,sha256=ghi,999\n"+ // stat wins over the declared size
			"demo/missing.py,,77\n"+ // missing file: declared size is used
			"demo-1.2.3.dist-info/RECORD,,\n")

	// An editable install: only a .pth and dist-info on disk.
	ed := filepath.Join(sp, "mine-0.1.0.dist-info")
	mustMkdir(t, ed)
	mustWrite(t, filepath.Join(ed, "METADATA"), "Name: mine\nVersion: 0.1.0\n")
	mustWrite(t, filepath.Join(ed, "direct_url.json"), `{"url":"file:///x","dir_info":{"editable":true}}`)
	mustWrite(t, filepath.Join(ed, "RECORD"), "_mine.pth,,\nmine-0.1.0.dist-info/METADATA,,\n")
	mustWrite(t, filepath.Join(sp, "_mine.pth"), "/x/src\n")
}

func mustMkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWrite(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanPackages(t *testing.T) {
	root := t.TempDir()
	makeVenv(t, root, true)
	sp := filepath.Join(root, "lib", "python3.13", "site-packages")

	pkgs, attributed, err := ScanPackages(context.Background(), sp)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 2 {
		t.Fatalf("got %d packages, want 2", len(pkgs))
	}
	demo := pkgs[0] // largest first
	if demo.Name != "Demo-Pkg" || demo.Version != "1.2.3" || demo.Summary != "a demo" || demo.Installer != "uv" {
		t.Errorf("metadata not parsed: %+v", demo)
	}
	metaSize := int64(len("Metadata-Version: 2.4\nName: Demo-Pkg\nVersion: 1.2.3\nSummary: a demo\n\nlong description\n"))
	recordSize := int64(len("demo/__init__.py,sha256=abc,100\ndemo/core.py,sha256=def,250\ndemo-1.2.3.dist-info/METADATA,sha256=ghi,999\ndemo/missing.py,,77\ndemo-1.2.3.dist-info/RECORD,,\n"))
	// 100 + 250 source, 40 + 60 + 10 pyc, METADATA (stat), missing.py declared 77, RECORD (stat).
	want := 100 + 250 + 40 + 60 + 10 + metaSize + 77 + recordSize
	if demo.Size != want {
		t.Errorf("demo size = %d, want %d", demo.Size, want)
	}
	if demo.Files != 8 { // 2 py + 3 pyc + METADATA + missing + RECORD
		t.Errorf("demo files = %d, want 8", demo.Files)
	}
	mine := pkgs[1]
	if !mine.Editable || mine.Name != "mine" {
		t.Errorf("editable install not detected: %+v", mine)
	}
	if attributed != demo.Size+mine.Size {
		t.Errorf("attributed = %d, want %d (no overlap between fixtures)", attributed, demo.Size+mine.Size)
	}

	// A second distribution claiming demo's files must not inflate the
	// unique total.
	dup := filepath.Join(sp, "demo_fork-9.9.dist-info")
	mustMkdir(t, dup)
	mustWrite(t, filepath.Join(dup, "METADATA"), "Name: demo-fork\nVersion: 9.9\n")
	mustWrite(t, filepath.Join(dup, "RECORD"), "demo/__init__.py,,\ndemo/core.py,,\n")
	pkgs, attributed2, err := ScanPackages(context.Background(), sp)
	if err != nil {
		t.Fatal(err)
	}
	var sum int64
	for _, p := range pkgs {
		sum += p.Size
	}
	if attributed2 >= sum {
		t.Errorf("overlap not detected: attributed=%d sum=%d", attributed2, sum)
	}
	if attributed2 != attributed {
		t.Errorf("attributed grew by %d although the fork only re-claims existing files", attributed2-attributed)
	}
}

func TestDiscoverAndAnalyze(t *testing.T) {
	home := t.TempDir()
	dirs := Dirs{
		Python: filepath.Join(home, ".local", "share", "uv", "python"),
		Tools:  filepath.Join(home, ".local", "share", "uv", "tools"),
		Cache:  filepath.Join(home, ".cache", "uv"),
	}
	// project venv (uv), a foreign venv, a tool env, a managed interpreter,
	// and an ephemeral venv inside the cache that must be ignored.
	makeVenv(t, filepath.Join(home, "code", "app", ".venv"), true)
	makeVenv(t, filepath.Join(home, "code", "legacy", "venv"), false)
	makeVenv(t, filepath.Join(dirs.Tools, "ruff"), true)
	mustWrite(t, filepath.Join(dirs.Tools, "ruff", "uv-receipt.toml"),
		"[tool]\nrequirements = [{ name = \"ruff\" }]\nentrypoints = [\n    { name = \"ruff\", install-path = \"/x/ruff\" },\n]\n")
	makeVenv(t, filepath.Join(dirs.Cache, "environments-v2", "abc", ".venv"), true)
	interp := filepath.Join(dirs.Python, "cpython-3.13.5-macos-aarch64-none")
	mustMkdir(t, filepath.Join(interp, "bin"))
	mustMkdir(t, filepath.Join(interp, "lib", "python3.13", "site-packages"))
	// too deep to be found at depth 2
	makeVenv(t, filepath.Join(home, "a", "b", "c", ".venv"), true)

	opts := Options{Dirs: dirs, Roots: []string{home}, MaxDepth: 3}
	envs, err := Discover(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Environment{}
	for _, e := range envs {
		got[e.Kind.String()+":"+e.Name] = e
	}
	for _, key := range []string{"project:app", "tool:ruff", "python:cpython-3.13.5"} {
		if _, ok := got[key]; !ok {
			t.Errorf("missing %s in %v", key, keys(got))
		}
	}
	if _, ok := got["project:legacy"]; ok {
		t.Error("foreign venv listed without IncludeForeign")
	}
	if _, ok := got["project:c"]; ok {
		t.Error("venv beyond MaxDepth was listed")
	}
	for k := range got {
		if strings.Contains(got[k].Path, ".cache") {
			t.Errorf("cache-internal venv listed: %s", got[k].Path)
		}
	}

	app := got["project:app"]
	if app.Project != filepath.Join(home, "code", "app") || app.Python != "3.13.5" || app.UV != "0.7.19" {
		t.Errorf("project env fields wrong: %+v", app)
	}
	if app.Created.IsZero() || app.Modified.IsZero() {
		t.Errorf("timestamps missing: created=%v modified=%v", app.Created, app.Modified)
	}
	if ruff := got["tool:ruff"]; len(ruff.Entrypoints) != 1 || ruff.Entrypoints[0] != "ruff" {
		t.Errorf("tool entrypoints = %v", ruff.Entrypoints)
	}

	if err := Analyze(context.Background(), &app); err != nil {
		t.Fatal(err)
	}
	if !app.Analyzed || len(app.Packages) != 2 || app.Size <= app.PackagesSize() {
		t.Errorf("analysis: analyzed=%v pkgs=%d size=%d pkgsize=%d", app.Analyzed, len(app.Packages), app.Size, app.PackagesSize())
	}

	opts.IncludeForeign = true
	envs, _ = Discover(context.Background(), opts)
	found := false
	for _, e := range envs {
		if e.Name == "legacy" && !e.IsUV() {
			found = true
		}
	}
	if !found {
		t.Error("IncludeForeign did not surface the non-uv venv")
	}
}

func keys(m map[string]Environment) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestNormalizeVersion(t *testing.T) {
	for in, want := range map[string]string{
		"3.13.5": "3.13.5", "3.12.3.final.0": "3.12.3", "3.9": "3.9", "": "", "abc": "",
	} {
		if got := normalizeVersion(in); got != want {
			t.Errorf("normalizeVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFormat(t *testing.T) {
	for in, want := range map[int64]string{
		0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 1536: "1.5 KB", 5 << 20: "5.0 MB", 120 << 30: "120 GB",
	} {
		if got := FormatBytes(in); got != want {
			t.Errorf("FormatBytes(%d) = %q, want %q", in, got, want)
		}
	}
	now := time.Date(2026, 9, 9, 12, 0, 0, 0, time.UTC)
	for d, want := range map[time.Duration]string{
		30 * time.Second: "just now", 5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago",
		2 * 24 * time.Hour: "2d ago", 40 * 24 * time.Hour: "Jul 31", 400 * 24 * time.Hour: "2025-08-05",
	} {
		if got := FormatAge(now.Add(-d), now); got != want {
			t.Errorf("FormatAge(-%v) = %q, want %q", d, got, want)
		}
	}
	if got := FormatAge(time.Time{}, now); got != "—" {
		t.Errorf("zero time = %q", got)
	}
}
