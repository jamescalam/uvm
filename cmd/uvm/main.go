// Command uvm is a TUI for the Python environments uv manages on this
// machine — project .venvs, `uv tool` environments, and uv-managed
// interpreters — with per-environment size, last-used time, and a package
// inventory sized from each distribution's RECORD manifest.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/aurelio-labs/uv-manager/internal/tui"
	"github.com/aurelio-labs/uv-manager/internal/uv"
)

// version is stamped by the release workflow via
// -ldflags "-X main.version=v0.1.0"; "dev" means a local build.
var version = "dev"

// multiFlag collects a repeatable string flag.
type multiFlag []string

func (f *multiFlag) String() string     { return strings.Join(*f, ",") }
func (f *multiFlag) Set(v string) error { *f = append(*f, v); return nil }

func main() {
	var roots multiFlag
	var (
		depth       = flag.Int("depth", 6, "how many directory levels below each root to search for .venvs")
		all         = flag.Bool("all", false, "also list virtualenvs that uv did not create")
		concurrency = flag.Int("concurrency", 4, "environments analyzed at once")
		once        = flag.Bool("once", false, "print a plain-text inventory and exit (no TUI)")
		showVersion = flag.Bool("version", false, "print version and exit")
	)
	flag.Var(&roots, "root", "directory to search for project environments (repeatable; default: $HOME)")
	flag.Parse()

	if *showVersion {
		fmt.Println("uvm " + version)
		return
	}

	if len(roots) == 0 {
		home := uv.HomeDir()
		if home == "" {
			fmt.Fprintln(os.Stderr, "uvm: cannot determine home directory; pass --root")
			os.Exit(1)
		}
		roots = multiFlag{home}
	}

	opts := uv.Options{
		Dirs:           uv.ResolveDirs(),
		Roots:          roots,
		MaxDepth:       *depth,
		IncludeForeign: *all,
	}

	if *once {
		if err := runOnce(opts); err != nil {
			fmt.Fprintln(os.Stderr, "uvm: "+err.Error())
			os.Exit(1)
		}
		return
	}

	model := tui.New(opts, *concurrency, uv.Version())
	if _, err := tea.NewProgram(model, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "uvm: "+err.Error())
		os.Exit(1)
	}
}

// runOnce prints the inventory as plain text — the sanity check for the data
// layer before trusting the TUI, and something you can pipe into grep.
func runOnce(opts uv.Options) error {
	ctx := context.Background()
	envs, err := uv.Discover(ctx, opts)
	if err != nil {
		return err
	}
	now := time.Now()
	var total int64
	fmt.Printf("%-8s %-32s %-8s %5s %9s %11s %11s  %s\n", "KIND", "NAME", "PYTHON", "PKGS", "SIZE", "USED", "MODIFIED", "PATH")
	for i := range envs {
		e := &envs[i]
		_ = uv.Analyze(ctx, e)
		total += e.Size
		size := uv.FormatBytes(e.Size)
		if e.Err != nil {
			size = "err"
		}
		fmt.Printf("%-8s %-32s %-8s %5d %9s %11s %11s  %s\n",
			e.Kind, trunc(e.Name, 32), e.Python, len(e.Packages), size,
			uv.FormatAge(e.Used, now), uv.FormatAge(e.Modified, now), uv.Tilde(e.Path))
	}
	fmt.Printf("\n%d environments · %s on disk\n", len(envs), uv.FormatBytes(total))
	return nil
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
