## Full Flag Reference

Paths and flags mirror `sbx env create`. Passing a directory reads `<dir>/sbxenv.yaml`. With no path, `./sbxenv.yaml` is merged over `~/.sbxenv.yaml`. The flags below are for inspecting files; `sbxray describe <command>` lists those of the other commands.

<!-- BEGIN GENERATED command-names: edit cmd/sbxray/*.go, then run `mise run generate` -->

Use `--` before a path if a filename matches a command (`help`, `describe`, `skills`, `memory`, `disk`).

<!-- END GENERATED -->

<!-- BEGIN GENERATED flags: edit cmd/sbxray/*.go, then run `mise run generate` -->

### Output & mode flags

| Flag | Description |
|---|---|
| `--json` | Emit schemaVersion "1" JSON IR (strictly redacted) |
| `--text` | Emit plain text (default when not on a TTY) |
| `--redact` | Apply strict redaction to the TUI and --text too |
| `--fail-on LEVEL` | Exit 1 when this level is reached: none, warning, error, critical, high, medium, low (default none) |
| `--live` | Compare with existing sbx sandboxes (read-only) |
| `--offline` | Never run sbx (default for explicit paths, --text, and --json) |

### sbx env create compatible flags

| Flag | Description |
|---|---|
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

### General flags

| Flag | Description |
|---|---|
| `--version` | Print version, IR schema, and target sbx version |
| `-h, --help` | Show this help |

<!-- END GENERATED -->

## Expressions & Local Kits

- Supported expressions: `${{ env.args.NAME }}`, `${{ env.projectDir }}`, `${{ env.fileDir }}` (`$${{ ... }}` is literal; `$VAR` is not expanded).
- Local kits (`./kits/*`) expand: `network-policy@1`, `credential@1`, `host-mount@1`, `ssh-agent@1`, `git-identity@1`, `lifecycle@1`.
- Network policy `deny` always overrides `allow` across kits.

## Redaction Guarantee

- Secret values (`secrets.*.value`, string-form `secrets`) and URL credentials (`user:token@`) are never emitted in any mode.
- `--json` and `--redact` additionally redact env values, arg values (including interpolated path/port/domain segments), command bodies, `op://` vault details, and URL paths/queries.
- They also hide host paths: the project directory, workspaces, mounts and absolute local kit sources (with the name such a kit, or one at `.`, takes from its directory) appear as `<redacted>`, and each file sbxray read (environment, args and kit descriptor files) as `<redacted>/<file name>`, also in errors (numbered `<redacted>#2/<file name>` when two files it read share a name). Paths inside the sandbox (mount targets) stay.

## Troubleshooting Common Exit 2 Errors

- **`no environment file`**: No `./sbxenv.yaml` or `~/.sbxenv.yaml` was found. Pass an explicit file or directory path (e.g. `sbxray path/to/sbxenv.yaml --json`).
- **`multiple YAML documents`**: `sbxenv*.yaml` must contain a single YAML document (`---` document separators are rejected).
- **Filename matches subcommand**: Use `--` before positional paths (e.g. `sbxray --json -- help`).
- **`--text and --json cannot be combined`** / **`--live and --offline cannot be combined`**: Pass only one flag from each pair.

With `--json`, read `error.message`, optional `error.candidates`, and `error.next_step` from stderr. Use `sbxray describe` to check flags or `sbxray skills list --json` to find a guide.
