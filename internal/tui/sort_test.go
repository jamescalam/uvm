package tui

import (
	"math/rand"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aurelio-labs/uv-manager/internal/uv"
)

func TestSortOrders(t *testing.T) {
	m := fixtureModel(120, 40)
	m.envs = nil
	rng := rand.New(rand.NewSource(1))
	vers := []string{"3.9.6", "3.14", "3.13.5", "3.12.7", "3.10.1", "3.11.10"}
	for i := 0; i < 25; i++ {
		m.envs = append(m.envs, uv.Environment{
			Kind: uv.KindProject, Name: string(rune('a'+rng.Intn(26))) + "env", Path: "/p/" + string(rune('A'+i)),
			Python: vers[rng.Intn(len(vers))], Size: int64(rng.Intn(1 << 30)), Analyzed: true,
		})
	}
	m.rebuildRows()

	press := func(k string) {
		mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		m = mm.(Model)
	}
	press("s") // size, desc
	for i := 1; i < len(m.rows); i++ {
		if m.envs[m.rows[i-1]].Size < m.envs[m.rows[i]].Size {
			t.Fatalf("size sort broken at %d", i)
		}
	}
	press("s") // used
	press("s") // modified
	press("s") // python, desc
	for i := 1; i < len(m.rows); i++ {
		if compareVersions(m.envs[m.rows[i-1]].Python, m.envs[m.rows[i]].Python) < 0 {
			t.Fatalf("python sort broken at %d: %s before %s", i, m.envs[m.rows[i-1]].Python, m.envs[m.rows[i]].Python)
		}
	}
	press("S") // reverse → asc
	for i := 1; i < len(m.rows); i++ {
		if compareVersions(m.envs[m.rows[i-1]].Python, m.envs[m.rows[i]].Python) > 0 {
			t.Fatalf("reversed python sort broken at %d", i)
		}
	}
}
