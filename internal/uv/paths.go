// Package uv discovers and inspects the Python environments uv manages on this
// machine: project virtualenvs (.venv), tool environments (`uv tool install`),
// and uv-managed interpreters (`uv python install`). It is deliberately
// TUI-free so the data layer can be exercised with `uvm --once` and tests.
package uv

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Dirs holds uv's on-disk locations.
type Dirs struct {
	Python string // managed interpreters   (`uv python dir`)
	Tools  string // tool environments      (`uv tool dir`)
	Cache  string // wheel/source cache     (`uv cache dir`)
}

// ResolveDirs finds uv's directories the same way uv does: the UV_* override
// env vars win, then we ask the `uv` binary itself (which knows about uv.toml
// settings), and finally fall back to uv's documented platform defaults so the
// tool still works when uv isn't on PATH.
func ResolveDirs() Dirs {
	d := Dirs{
		Python: os.Getenv("UV_PYTHON_INSTALL_DIR"),
		Tools:  os.Getenv("UV_TOOL_DIR"),
		Cache:  os.Getenv("UV_CACHE_DIR"),
	}
	if d.Python == "" {
		d.Python = uvQuery("python", "dir")
	}
	if d.Tools == "" {
		d.Tools = uvQuery("tool", "dir")
	}
	if d.Cache == "" {
		d.Cache = uvQuery("cache", "dir")
	}
	if d.Python == "" {
		d.Python = filepath.Join(defaultDataDir(), "python")
	}
	if d.Tools == "" {
		d.Tools = filepath.Join(defaultDataDir(), "tools")
	}
	if d.Cache == "" {
		d.Cache = defaultCacheDir()
	}
	return d
}

// Version returns the installed uv version ("" when uv isn't on PATH).
func Version() string {
	out := uvQuery("--version")
	out = strings.TrimPrefix(out, "uv ")
	if i := strings.IndexByte(out, ' '); i >= 0 { // "0.7.19 (Homebrew 2025-07-02)"
		out = out[:i]
	}
	return out
}

// uvQuery runs `uv <args>` with a short timeout and returns trimmed stdout.
func uvQuery(args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "uv", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func defaultDataDir() string {
	if runtime.GOOS == "windows" {
		if v := os.Getenv("APPDATA"); v != "" {
			return filepath.Join(v, "uv", "data")
		}
	}
	return filepath.Join(xdg("XDG_DATA_HOME", ".local", "share"), "uv")
}

func defaultCacheDir() string {
	if runtime.GOOS == "windows" {
		if v := os.Getenv("LOCALAPPDATA"); v != "" {
			return filepath.Join(v, "uv", "cache")
		}
	}
	return filepath.Join(xdg("XDG_CACHE_HOME", ".cache"), "uv")
}

func xdg(envVar string, fallback ...string) string {
	if v := os.Getenv(envVar); v != "" {
		return v
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(append([]string{home}, fallback...)...)
}

// HomeDir is the user's home, or "" if unknown.
func HomeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

// Tilde shortens a path under $HOME to ~/… for display.
func Tilde(p string) string {
	home := HomeDir()
	if home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+string(filepath.Separator)) {
		return "~" + p[len(home):]
	}
	return p
}
