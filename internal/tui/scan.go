package tui

import (
	"context"
	"sync"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aurelio-labs/uv-manager/internal/uv"
)

// Scan messages. Every message carries the generation of the scan that
// produced it so results from a superseded scan (after `r`) are dropped.

type discoveredMsg struct {
	gen  int
	envs []uv.Environment
	err  error
}

type analyzedMsg struct {
	gen int
	env uv.Environment
}

type cacheSizedMsg struct {
	gen   int
	size  int64
	files int
}

type scanDoneMsg struct{ gen int }

// startScan runs discovery then analysis in the background, streaming results
// over ch. Discovery is one directory walk (~1s); analysis is one walk per
// environment and is fanned out across `concurrency` workers.
func startScan(ctx context.Context, gen int, opts uv.Options, concurrency int, ch chan<- tea.Msg) {
	go func() {
		envs, err := uv.Discover(ctx, opts)
		ch <- discoveredMsg{gen: gen, envs: envs, err: err}
		if err != nil {
			ch <- scanDoneMsg{gen: gen}
			return
		}

		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			size, files, _ := uv.DirSize(ctx, opts.Dirs.Cache)
			ch <- cacheSizedMsg{gen: gen, size: size, files: files}
		}()

		sem := make(chan struct{}, max(concurrency, 1))
		for i := range envs {
			wg.Add(1)
			sem <- struct{}{}
			go func(e uv.Environment) {
				defer wg.Done()
				defer func() { <-sem }()
				_ = uv.Analyze(ctx, &e)
				ch <- analyzedMsg{gen: gen, env: e}
			}(envs[i])
		}
		wg.Wait()
		ch <- scanDoneMsg{gen: gen}
	}()
}

// waitMsg turns the next scan event into a Bubble Tea message.
func waitMsg(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg { return <-ch }
}
