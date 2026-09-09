# uvm 🐍

A TUI for every Python environment [uv](https://docs.astral.sh/uv/) manages
on your machine: project `.venv`s, `uv tool` environments, and uv-managed
interpreters — with size, last-used time, and a per-package size breakdown.

uv itself has no single "show me everything" view: `uv python list` covers
interpreters, `uv tool list` covers tools, and project environments are just
directories scattered wherever you ran `uv sync`. uvm walks all three, sizes
each one, and lets you drill into what's actually taking the space.

```
╭──────────────────────────────────────────────────────────────────────────────────────────╮
│ ◈ uvm ▓ uv 0.7.19 ▓ 33 envs · 30 project · 1 tool · 2 python ▓ 9.8 GB on disk ▓ ● scanned │
╰──────────────────────────────────────────────────────────────────────────────────────────╯
╭─ ENVIRONMENTS (33) ──────────────────────────────────────────────╮╭─ SELECTED ──────────────╮
│ KIND     NAME              PYTHON   PKGS      SIZE        USED   ││ name     semantic-router│
│ project  ComfyUI           3.12.7    155    1.9 GB      Jun 11   ││ kind     project        │
│ project  semantic-router   3.13.5     76   99.7 MB      8m ago   ││ path     ~/Documents/…  │
│ tool     mistral-vibe      3.13.5     58   62.3 MB      Dec 10   ││ base     uv-managed · … │
│ python   cpython-3.13.5    3.13.5      1   50.5 MB      8m ago   ││ used     8m ago         │
│ …                                                                 ││ packages 76 · 71.2 MB   │
├─ enter ─────────────────────────────────────────────────────────┤╰─────────────────────────╯
│ ◆ semantic-router  project · CPython 3.13.5 · 76 packages        │╭─ DISK ──────────────────╮
│ PACKAGE          VERSION      SIZE  SHARE              FILES  VIA ││ project    30    9.6 GB │
│ numpy            2.3.2     34.1 MB    48%  █████░░░░░    800  uv  ││ tool        1   62.3 MB │
│ pydantic-core    2.33.2     5.1 MB     7%  █░░░░░░░░░     40  uv  ││ python      2    101 MB │
│ semantic-router  0.1.11     4.0 KB     0%  ░░░░░░░░░░      2  edit││ cache          16.0 GB  │
╰──────────────────────────────────────────────────────────────────╯╰─────────────────────────╯
  ↑/↓ select · enter packages · s sort:size · S reverse · / filter · r rescan · q quit
```

- **Environments** (left) — every environment in one flat table: kind,
  name, Python version, package count, size on disk, and last used. Sort by any of them, filter by name/path/version.
- **Packages** (`enter`) — the selected environment's installed
  distributions with exact on-disk size (including compiled bytecode), share
  of the environment, file count, and how it got there (`uv`, `pip`, or an
  editable install).
- **Selected** (top-right) — paths, base interpreter (uv-managed vs system),
  the uv version that created it, tool entrypoints, created/modified/used
  timestamps, and how much
  of the footprint is packages vs interpreter scaffolding.
- **Disk** (bottom-right) — totals by kind plus the size of uv's wheel cache.

- **Delete** (`D`) — remove the selected environment after typing its name
  into a confirmation popup that shows the full path (so two `api` venvs
  can't be confused). Tools and managed interpreters are removed through
  `uv tool uninstall` / `uv python uninstall` so uv's own bookkeeping stays
  consistent; project venvs are removed directly. Nothing else on disk is
  touched — the project directory, its `pyproject.toml` and `uv.lock` stay.

## Install

**Prebuilt binary** — download the latest release for your platform:

```bash
gh release download -R aurelio-labs/uv-manager \
  --pattern "uvm-$(uname -s | tr '[:upper:]' '[:lower:]')-$(uname -m | sed 's/x86_64/amd64/')" \
  -O uvm --clobber
chmod +x uvm && sudo mv uvm /usr/local/bin/
uvm --version
```

**From source** (Go 1.25+):

```bash
git clone git@github.com:aurelio-labs/uv-manager.git && cd uv-manager
go install ./cmd/uvm          # installs to ~/go/bin — ensure it's on PATH
```

### Releasing (maintainers)

Push a version tag; CI runs the tests, cross-compiles darwin/linux/windows,
and attaches the binaries to a GitHub Release (`.github/workflows/release.yml`):

```bash
git tag v0.1.0 && git push origin v0.1.0
```

## Usage

```bash
uvm                          # scan $HOME (6 levels deep) for project venvs
uvm --root ~/work --root ~/oss --depth 4
uvm --all                    # also show virtualenvs uv didn't create
uvm --once                   # plain-text inventory, no TUI (pipe to grep/sort)
```

### Keys

| key | context | action |
|---|---|---|
| `↑/↓` (`k/j`), `pgup/pgdn`, `g/G` | any | move / page / jump |
| `enter` (`l`) | environments | open the package list; `esc` (`h`) back |
| `s` | environments | cycle sort: name → size → used → modified → python → packages |
| `s` | packages | toggle sort: size ↔ name |
| `S` | any | reverse the sort order |
| `/` | any | filter (environments: name/path/version/kind; packages: name/summary) — `enter` keeps it, `esc` clears |
| `D` | any | delete the selected environment (popup: type its name, `enter` to confirm, `esc` to cancel) |
| `r` | any | rescan |
| `q` / `ctrl-c` | any | quit |

### Flags

| flag | default | notes |
|---|---|---|
| `--root` | `$HOME` | directory to search for project `.venv`s; repeatable |
| `--depth` | `6` | levels below each root to search |
| `--all` | | include virtualenvs not created by uv (shown dimmed, `uv: not created by uv`) |
| `--concurrency` | `4` | environments sized in parallel |
| `--once` | | print the inventory and exit |

uv's own directories are resolved the way uv resolves them: `UV_PYTHON_INSTALL_DIR`,
`UV_TOOL_DIR`, `UV_CACHE_DIR` if set; otherwise `uv python dir` / `uv tool dir` /
`uv cache dir`; otherwise the platform defaults (`~/.local/share/uv/{python,tools}`,
`~/.cache/uv`). uv doesn't need to be on PATH for uvm to work.

## How it works

```
discover ──▶ tool dir     : every subdir with a pyvenv.cfg (+ uv-receipt.toml entrypoints)
         ──▶ python dir   : cpython-3.13.5-macos-aarch64-none/… (uv-managed interpreters)
         ──▶ roots        : walk, stop at any dir holding pyvenv.cfg; keep it if `uv = …`
analyze  ──▶ per env      : walk the tree for total size; parse site-packages/*.dist-info
                            METADATA + INSTALLER + direct_url.json + RECORD → per-package size
```

Design notes:

- **Which venvs count as "uv's"** — uv writes `uv = <version>` into
  `pyvenv.cfg` of every environment it creates. That line is the filter;
  `--all` turns it off. uv's own cache (`environments-v2/…` holds ephemeral
  build venvs) is always excluded.
- **Package sizes come from RECORD** — each `dist-info/RECORD` lists every
  file the wheel installed. uvm stats each one (so numbers match disk, not
  the wheel's claim) and adds the matching `__pycache__/*.pyc`, which RECORD
  omits but which can double a pure-Python package's footprint. Whatever
  isn't attributed to a package (activation scripts, the `python` symlink,
  `bin/` shims) shows as **other** in the details panel. Distributions can
  claim the same files (`opencv-python` and `opencv-python-headless` both
  ship `cv2/`), so per-package sizes are what each package *would* cost
  alone; the details panel reports the double-counted amount as **shared**
  and computes **other** from unique bytes.
- **Last used** — on launch, Python's `site.py` lists `site-packages` to
  find `.pth` files, which bumps the directory's access time. That's the
  "used" column. A managed interpreter inherits the newest "used" of any
  environment built on it (venvs exec the base binary directly). On macOS
  APFS this is exact; on Linux `relatime` mounts it's refreshed at most once
  a day, so read it as "no earlier than". "modified" is the last
  `uv sync`/install (mtime of `site-packages`), and is exact everywhere.
- **Deleting is guarded** — the popup only accepts the exact environment
  name, and the path is re-validated on disk right before removal: it must
  be an absolute directory holding a `pyvenv.cfg` (or, for interpreters,
  live inside uv's python dir), and never `/`, `$HOME`, or one of uv's own
  top-level directories. Deleting an interpreter warns how many
  environments are built on it (they will stop working).
- **Sizes stream in** — discovery is one directory walk (~1s for a home
  dir); sizing is one walk per environment, fanned out over
  `--concurrency` workers, so rows fill in as they finish. Sorting by size
  while that happens keeps the cursor on the same environment.

## Development

```bash
go build ./...
go vet ./...
go test ./...                 # data layer fixtures + rendered-frame checks
UVM_DUMP=1 go test ./internal/tui -run TestRenderFrames -v   # print the frames
go run ./cmd/uvm --once       # end-to-end against your real machine
```

Layout:

```
cmd/uvm/          flags, --once text output, TUI wiring
internal/uv/      uv dirs, discovery walk, pyvenv.cfg / dist-info parsing, sizing
internal/tui/     bubbletea model, tables, panels, background scan pipeline
```

The TUI is deliberately uv-free: `internal/uv` returns plain structs and the
model only renders them, so the data layer is tested with fixtures and the
frames are tested at several terminal sizes without a terminal.
