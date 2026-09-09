package uv

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// uvBinary is the uv executable used for tool/interpreter removal. Tests
// blank it to force the plain directory path.
var uvBinary = "uv"

// Delete removes an environment from disk. Tool environments and managed
// interpreters go through uv itself when it is available, so uv's own
// bookkeeping (the tool's entrypoint links in ~/.local/bin, its receipt)
// stays consistent; a project venv is a plain directory and is removed
// directly. The environment is re-validated on disk first so a stale row
// can never delete something else.
func Delete(ctx context.Context, e Environment, dirs Dirs) error {
	if err := checkDeletable(e, dirs); err != nil {
		return err
	}
	switch e.Kind {
	case KindTool:
		if uvAvailable() {
			return runUV(ctx, "tool", "uninstall", e.Name)
		}
	case KindPython:
		if uvAvailable() {
			return runUV(ctx, "python", "uninstall", filepath.Base(e.Path))
		}
	}
	return os.RemoveAll(e.Path)
}

// checkDeletable refuses anything that doesn't look like the environment we
// think it is: relative or root-ish paths, uv's own top-level dirs, a
// "venv" without a pyvenv.cfg, an "interpreter" outside the python dir.
func checkDeletable(e Environment, dirs Dirs) error {
	p := filepath.Clean(e.Path)
	if !filepath.IsAbs(p) {
		return fmt.Errorf("refusing to delete relative path %q", e.Path)
	}
	if p == string(filepath.Separator) || p == filepath.VolumeName(p)+string(filepath.Separator) {
		return errors.New("refusing to delete the filesystem root")
	}
	if home := HomeDir(); home != "" && p == filepath.Clean(home) {
		return errors.New("refusing to delete the home directory")
	}
	for _, d := range []string{dirs.Python, dirs.Tools, dirs.Cache} {
		if d != "" && p == filepath.Clean(d) {
			return fmt.Errorf("refusing to delete uv directory %s", Tilde(p))
		}
	}
	fi, err := os.Lstat(p)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", Tilde(p))
	}
	if e.Kind == KindPython {
		if dirs.Python == "" || !strings.HasPrefix(p, filepath.Clean(dirs.Python)+string(filepath.Separator)) {
			return fmt.Errorf("%s is not inside the uv python dir", Tilde(p))
		}
		return nil
	}
	if _, err := os.Stat(filepath.Join(p, "pyvenv.cfg")); err != nil {
		return fmt.Errorf("%s has no pyvenv.cfg; not a virtualenv", Tilde(p))
	}
	return nil
}

func uvAvailable() bool {
	if uvBinary == "" {
		return false
	}
	_, err := exec.LookPath(uvBinary)
	return err == nil
}

// runUV runs a uv subcommand and surfaces its last line of output on failure.
func runUV(ctx context.Context, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, uvBinary, args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
			msg = msg[i+1:]
		}
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("uv %s: %s", strings.Join(args, " "), msg)
	}
	return nil
}
