package uv

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDelete(t *testing.T) {
	uvBinary = "" // never shell out to a real uv from tests
	t.Cleanup(func() { uvBinary = "uv" })

	home := t.TempDir()
	dirs := Dirs{
		Python: filepath.Join(home, "uv", "python"),
		Tools:  filepath.Join(home, "uv", "tools"),
		Cache:  filepath.Join(home, "uv", "cache"),
	}
	ctx := context.Background()

	// A real project venv is removed.
	venv := filepath.Join(home, "app", ".venv")
	makeVenv(t, venv, true)
	if err := Delete(ctx, Environment{Kind: KindProject, Path: venv}, dirs); err != nil {
		t.Fatalf("delete venv: %v", err)
	}
	if _, err := os.Stat(venv); !os.IsNotExist(err) {
		t.Error("venv still exists")
	}
	if _, err := os.Stat(filepath.Join(home, "app")); err != nil {
		t.Error("project directory was removed along with the venv")
	}

	// A tool env falls back to a plain remove when uv is unavailable.
	tool := filepath.Join(dirs.Tools, "ruff")
	makeVenv(t, tool, true)
	if err := Delete(ctx, Environment{Kind: KindTool, Name: "ruff", Path: tool}, dirs); err != nil {
		t.Fatalf("delete tool: %v", err)
	}
	if _, err := os.Stat(tool); !os.IsNotExist(err) {
		t.Error("tool env still exists")
	}

	// A managed interpreter must live inside the python dir.
	interp := filepath.Join(dirs.Python, "cpython-3.13.5-linux-x86_64-gnu")
	mustMkdir(t, filepath.Join(interp, "bin"))
	if err := Delete(ctx, Environment{Kind: KindPython, Path: interp}, dirs); err != nil {
		t.Fatalf("delete interpreter: %v", err)
	}
	stray := filepath.Join(home, "elsewhere", "cpython-3.13.5")
	mustMkdir(t, filepath.Join(stray, "bin"))
	if err := Delete(ctx, Environment{Kind: KindPython, Path: stray}, dirs); err == nil {
		t.Error("interpreter outside the python dir was deleted")
	}

	// Refusals: not a venv, uv's own dirs, home, relative, missing.
	plain := filepath.Join(home, "docs")
	mustMkdir(t, plain)
	for _, e := range []Environment{
		{Kind: KindProject, Path: plain},
		{Kind: KindProject, Path: dirs.Tools},
		{Kind: KindProject, Path: home + "/nope"},
		{Kind: KindProject, Path: "relative/.venv"},
	} {
		if err := Delete(ctx, e, dirs); err == nil {
			t.Errorf("deleted %q without error", e.Path)
		}
	}
	if _, err := os.Stat(plain); err != nil {
		t.Error("refused directory was removed anyway")
	}
}
