<div align="center">

# sbxray

**X-ray vision for Docker Sandboxes (`sbxenv.yaml`)**<br>
Inspect effective config, security boundaries, provenance, and live drift before you launch.

**English** | [日本語](README.ja.md)

[![CI](https://img.shields.io/github/actions/workflow/status/kotarotaniguchi0523/sbxray/ci.yml?branch=main&style=flat-square&label=CI)](https://github.com/kotarotaniguchi0523/sbxray/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/kotarotaniguchi0523/sbxray?style=flat-square)](https://github.com/kotarotaniguchi0523/sbxray/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue?style=flat-square)](LICENSE)

<!-- ::badges -->

[![Go](https://img.shields.io/badge/Go-1.27.5-00ADD8?style=flat-square&logo=go&logoColor=white)](go.mod)
[![Target sbx](https://img.shields.io/badge/sbx-v0.54.0-2496ED?style=flat-square&logo=docker&logoColor=white)](.github/sbx-version)

<!-- ::end -->

</div>

---

**sbxray** statically resolves layered Docker Sandboxes environment files (`sbxenv*.yaml`) and local kits (`./kits/*`) completely offline — no running sandbox, Docker, or `sbx` daemon required.

- **Layered resolution & provenance** — Merge `sbxenv*.yaml` layers and trace every value to its exact `file:line` and kit.
- **Security boundary analysis** — Surface host execution, writable mounts, outbound network rules, credentials, SSH agent forwarding, and exposed ports — without misleading "safe" green indicators.
- **Live drift detection** — Compare declarations against existing `sbx` sandboxes using read-only commands without ever reading secret values.
- **Single static binary** — Output as an interactive TUI, plain text, or strictly redacted JSON (`--json`).

<!-- ::screen{name="overview"} -->

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/tui-overview-dark.svg">
  <img alt="sbxray TUI: the Overview manifest compares declarations with a running sandbox" src="docs/images/tui-overview-light.svg">
</picture>

<!-- ::end -->

<!-- ::screen{name="risk"} -->

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/tui-risk-dark.svg">
  <img alt="sbxray TUI: the Risk list beside the drift detail" src="docs/images/tui-risk-light.svg">
</picture>

<!-- ::end -->

> [!NOTE]
> Items outside static analysis (remote kits, `:dev` templates, host-wide policies, unknown capabilities) are always reported under **Coverage** in `--text` / `--json`; those a file names (remote kits, `:dev` templates, unknown capabilities) are also marked `未展開` in `4 ファイル`, and the premises every run shares (host-wide policies, the built-in agent, stored secrets) are explained in the help (`?`).

## Installation

### mise (Recommended)

```sh
mise use -g packslip:github.com/kotarotaniguchi0523/sbxray
```

Verifies Sigstore keyless signatures (`packslip.sigstore.json`) and digests automatically. To pin the signer from the first install:

```sh
packslip install github.com/kotarotaniguchi0523/sbxray --pin ps1_q5dhguvg3md2hsfxcizfdued7a
```

### Nix / Go / Manual

```sh
# Nix (macOS / Linux)
nix run github:kotarotaniguchi0523/sbxray -- --version

# Go
go install github.com/kotarotaniguchi0523/sbxray/cmd/sbxray@latest
```

Pre-built `tar.gz` archives for macOS and Windows (`amd64` / `arm64`) are available on [GitHub Releases](https://github.com/kotarotaniguchi0523/sbxray/releases) with SHA-256 checksums and GitHub build provenance attestations.

## Usage

Paths and flags mirror `sbx env create`. Passing a directory reads `<dir>/sbxenv.yaml`; later files override earlier ones.

<!-- ::examples{command="help"} -->

```sh
# Interactive TUI (finds ./sbxenv.yaml, ~/.sbxenv.yaml, and live sandboxes)
sbxray

# Layer several files (the rightmost wins)
sbxray base.sbxenv.yaml local.sbxenv.yaml --env-arg workspace=./app

# CI gate: exit 1 on any warning or error
sbxray . --text --fail-on=warning

# Strictly redacted JSON
sbxray . --json > plan.json

# The same, with read-only drift against live sandboxes
sbxray . --json --live
```

<!-- ::end -->

<!-- ::flags -->

| Flag | Description |
|---|---|
| `--json` | Emit schemaVersion "1" JSON IR (strictly redacted) |
| `--text` | Emit plain text (default when not on a TTY) |
| `--redact` | Apply strict redaction to the TUI and --text too |
| `--fail-on LEVEL` | Exit 1 when this level is reached: none, warning, error, critical, high, medium, low (default none) |
| `--live` | Compare with existing sbx sandboxes (read-only) |
| `--offline` | Never run sbx (default for explicit paths, --text, and --json) |
| `--env-arg NAME=VALUE` | Environment argument; wins over files (repeatable) |
| `--env-args-file FILE` | Environment arguments as NAME=VALUE lines; later files win (repeatable) |
| `--kit-arg [KIT.]NAME=VALUE` | Override a kit argument (repeatable) |
| `--kit-args-file FILE` | Kit arguments as lines of a file (repeatable) |
| `--name NAME` | Override the sandbox name |
| `--clone[=true\|false]` | Override workspace.clone |
| `--skip-host-commands` | Treat lifecycle and local MCP commands as skipped |
| `--cloud` | Validate for sbx --cloud |
| `--ttl DURATION` | Cloud expiration (with --cloud) |
| `--on-timeout ACTION` | Cloud expiration action (with --cloud): stop, restart, delete |
| `--version` | Print version, IR schema, and target sbx version |
| `-h, --help` | Show this help |

<!-- ::end -->

<!-- ::exit-codes -->

Exit codes: 0 ok, 1 --fail-on threshold reached, 2 usage or parse error.

<!-- ::end -->

### Commands

<!-- ::commands -->

| Command | Description |
|---|---|
| `sbxray help [command]` | Show the help of sbxray or one command |
| `sbxray describe [command] [--json]` | Print the CLI contract as JSON |
| `sbxray skills [list] [--json]` | List the built-in agent guides |
| `sbxray skills get <name> [--full]` | Print a built-in agent guide |
| `sbxray memory diagnose [flags]` | Diagnose memory pressure across sandboxes (read-only) |
| `sbxray disk diagnose [flags]` | Diagnose how full a sandbox's own disks are (read-only) |

<!-- ::end -->

## Interactive TUI

<!-- ::views -->

| View | Description |
|---|---|
| `1 概要` (Overview) | A manifest of the configuration: what the files declare and, with live data, what `sbx` actually has, stamped where they differ |
| `2 リスク` (Risk) | Live drift, then diagnostics, then risky items, each section sorted by severity |
| `3 設定` (Items) | All resolved items (`g` toggles grouping by Layer / Boundary / Kit) |
| `4 ファイル` (Sources) | Input files and kits with SHA-256 digests and unexpanded remote markers |

<!-- ::end -->

Rows carry at most one mark in the left margin (`✗` high, `!` medium); the full list of boundary tags is in the detail pane. Colours are the terminal's own 16 ANSI colours, so light and dark themes both work, and every mark is a glyph, so nothing depends on colour.

Each detail pane shows official Docker Sandboxes docs, relevant OWASP references, and sbxray's boundary assessment (currently in Japanese), along with merge history and `file:line` provenance. Supports mouse navigation and `NO_COLOR`.

<!-- ::keys -->

| Key | Description |
|---|---|
| `1` `2` `3` `4` `[` `]` | Switch view |
| `<` `>` `s` | Switch target sandbox / pick one from a list |
| `j` `k` `↑` `↓` | Move (scrolls in the detail pane) |
| `h` `l` | Switch panes (back / detail on a narrow screen) |
| `Enter` `Esc` | Open the detail / go back, clear the search |
| `g` | Group items by layer / boundary / kit |
| `f` | Filter by layer (cycles through files and kits) |
| `/` | Search (Enter confirms, Esc clears) |
| `?` | Help (j / k scroll, any other key closes) |
| `q` | Quit (prints a one-line summary) |

<!-- ::end -->

## Live Drift & Redaction

- **Read-only live comparison**: When run with no arguments in a terminal (or with `--live`), `sbxray` runs only the read-only `sbx` commands below, with `--json --no-input`, to highlight drift across agents, mounts, ports, network policies, secrets, and MCP servers. Secret values are never read.
- **Strict redaction**: Secret values and embedded URL credentials are never emitted in any mode. `--json` and `--redact` also redact env values, arg values (including interpolated segments), command bodies, `op://` details, and URL paths/queries, hide host paths (the project directory, workspaces, mounts, absolute kit sources, and the name such a kit or one at `.` takes from its directory) as `<redacted>` and name each file sbxray read by its file name only (`<redacted>/sbxenv.yaml`, numbered `<redacted>#2/sbxenv.yaml` when two share a name), and show every value `sbx` reports (names, agents, paths, ports, hosts, secret names) as `<redacted>`, since it can carry a hidden argument; each drift is still listed by kind. Control and BiDi characters are escaped before terminal output.

`sbxray` refuses to run any `sbx` command outside this list:

<!-- ::sbx-commands -->

| Command | Description |
|---|---|
| `sbx ls` | Sandboxes with their agent, mounts, ports, and status |
| `sbx policy ls` | Network rules of a sandbox |
| `sbx secret ls` | Names of the registered secrets, never their values |
| `sbx mcp ls` | Registered MCP servers |

<!-- ::end -->

## Memory Diagnosis

`sbxray memory diagnose` checks, read-only, whether several sandboxes are running the host short of memory, and suggests sandboxes to stop and limits to review. It never stops, removes, or reconfigures a sandbox.

<!-- ::examples{command="memory"} -->

```sh
# Environment files here and the host only (sbx is not run)
sbxray memory diagnose

# Also read existing sandboxes (runs only sbx ls)
sbxray memory diagnose --live

# Strictly redacted JSON
sbxray memory diagnose --json --live
```

<!-- ::end -->

Three things are reported apart:

- **Host**: physical memory, swap, and memory pressure (normal / warning / critical), read through sysctl on macOS (`hw.memsize`, `vm.swapusage`, `kern.memorystatus_vm_pressure_level`). On other OSes and inside a sandbox they are shown as unknown.
- **Limit**: `sandboxOptions.memory` from the environment file. When it is unset, the value expected from the documented default (50% of host memory, clamped to 512 MiB–32 GiB) is shown and marked as an estimate. A sandbox without an environment file has an unknown limit.
- **Guest usage**: always unknown, since `sbx`'s listings do not report it. The dashboard shown by running `sbx` with no arguments has each sandbox's usage.

With `--live`, running sandboxes are listed as stop candidates, longest unused first, with an `sbx stop` command to run by hand. Stopped sandboxes are listed separately as disk cleanup candidates, with commands to check usage (`sbx df`, `sbx prune --dry-run`, `sbx template prune --dry-run`). sbxray runs none of them.

## Guest Disk Diagnosis

`sbxray disk diagnose` checks, read-only, whether a sandbox's own root disk is filling up. A sandbox's `/` has a [fixed size (20 GB by default)](https://docs.docker.com/ai/sandboxes/troubleshooting/#sandbox-runs-out-of-disk-space), so it can run out while the host still has plenty of space.

<!-- ::examples{command="disk"} -->

```sh
# Inside the sandbox: measure it
sbxray disk diagnose

# On the host: snapshot it (sbx exec starts a stopped sandbox), then read that
sbx exec <sandbox-name> sh -c 'export LC_ALL=C
  df -PkT / /var/lib/docker; df -PiT / /var/lib/docker' > df.txt
sbxray disk diagnose --snapshot df.txt
```

<!-- ::end -->

It shows size, free space, usage, and inodes for the guest's disks, and lists disks shared from the host apart without judging them. 85% used is medium and 95% is high; less than 1 GiB free on `/` is also high (sbxray's own thresholds). Values that were not read are shown as unknown.

Cleanup candidates are limited to caches that can be rebuilt or downloaded again (Go, npm, pip, uv, apt), with their size and the command to run by hand. They appear only when the measurement was taken by sbxray inside the sandbox. sbxray deletes nothing, and the report lists what not to delete, such as databases, Docker volumes, and uncommitted work. `--json` output contains no paths and can be read back with `--snapshot`.

## For Coding Agents (Built-in Skills)

`sbxray` embeds version-matched documentation and workflows directly in the binary (no web search needed):

<!-- ::examples{command="describe,skills"} -->

```sh
# The CLI contract as JSON
sbxray describe

# List the built-in guides
sbxray skills list --json

# The core agent workflow and JSON output guide
sbxray skills get core

# The same, with the full flag reference
sbxray skills get core --full
```

<!-- ::end -->

A lightweight discovery stub is also included at [`skills/sbxray/SKILL.md`](skills/sbxray/SKILL.md).

## Development

```sh
mise install
```

<!-- ::tasks{only="lint,test,generate,e2e"} -->

| Task | Description |
|---|---|
| `mise run lint` | gofmt, go vet, declscope, and the repository rules (`internal/rules`) |
| `mise run test` | Run unit tests with the race detector |
| `mise run generate` | Redraw the components in the documents (tables, examples, TUI images) and the help goldens from the code |
| `mise run e2e` | Drive the built binary in a real PTY (Microsoft tui-test); UPDATE_SNAPSHOTS=1 rewrites baselines |

<!-- ::end -->

See [`DESIGN.md`](DESIGN.md) for architecture details and [`AGENTS.md`](AGENTS.md) for contributor/agent rules.

## License

[MIT](LICENSE)
