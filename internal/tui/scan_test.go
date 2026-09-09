package tui

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aurelio-labs/uv-manager/internal/uv"
)

// TestInitDrivesScan runs the real pipeline — Init, the background scan, and
// every message it produces — against a fixture home, exactly as the Bubble
// Tea runtime would. It guards the value-receiver trap: state set up inside
// Init is lost, so discovery must be wired in New/Update.
func TestInitDrivesScan(t *testing.T) {
	home := t.TempDir()
	venv := filepath.Join(home, "proj", ".venv")
	sp := filepath.Join(venv, "lib", "python3.13", "site-packages", "x-1.0.dist-info")
	if err := os.MkdirAll(sp, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(venv, "pyvenv.cfg"), []byte("home = /x/bin\nversion_info = 3.13.5\nuv = 0.7.19\n"), 0o644)
	os.WriteFile(filepath.Join(sp, "METADATA"), []byte("Name: x\nVersion: 1.0\n"), 0o644)
	os.WriteFile(filepath.Join(sp, "RECORD"), []byte("x-1.0.dist-info/METADATA,,\n"), 0o644)

	m := New(uv.Options{
		Dirs:     uv.Dirs{Python: filepath.Join(home, "np"), Tools: filepath.Join(home, "nt"), Cache: filepath.Join(home, "nc")},
		Roots:    []string{home},
		MaxDepth: 4,
	}, 2, "test")
	m.width, m.height = 120, 40

	pending := []tea.Cmd{m.Init()}
	deadline := time.After(10 * time.Second)
	for !m.done {
		if len(pending) == 0 {
			t.Fatal("scan pipeline went quiet before scanDoneMsg")
		}
		cmd := pending[0]
		pending = pending[1:]
		msg := cmd()
		select {
		case <-deadline:
			t.Fatal("timed out waiting for the scan to finish")
		default:
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			pending = append(pending, batch...)
			continue
		}
		if _, ok := msg.(animMsg); ok {
			continue // the animation loop never ends; don't follow it
		}
		next, c := m.Update(msg)
		m = next.(Model)
		if c != nil {
			pending = append(pending, c)
		}
	}

	if len(m.envs) != 1 || m.envs[0].Name != "proj" {
		t.Fatalf("envs = %+v", m.envs)
	}
	if !m.envs[0].Analyzed || len(m.envs[0].Packages) != 1 || m.analyzed != 1 {
		t.Errorf("analysis did not land on the model: %+v", m.envs[0])
	}
	if !m.cacheDone {
		t.Error("cache size never arrived")
	}
	if got := m.View(); len(got) == 0 {
		t.Error("empty view")
	}
}
