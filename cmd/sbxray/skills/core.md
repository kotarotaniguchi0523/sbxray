---
name: core
description: Core agent workflow, exit codes, JSON IR fields, and rules (--full adds flag reference, JSON schema example, and troubleshooting)
---
# sbxray — Core Workflow for Coding Agents

`sbxray` statically inspects Docker Sandboxes (`sbxenv*.yaml` and `./kits/*`) offline and optionally compares declarations against running `sbx` sandboxes using read-only commands.

## Rules for Agents

1. **Always use `--json` (preferred) or `--text`**. Never launch the interactive TUI (no-arg TTY mode).
2. **Never run mutating `sbx` commands** when using `sbxray` for inspection. `sbxray --live` only runs read-only list commands (`--json --no-input`) and never reads secret values.
3. **Trust exit codes** (listed below).

<!-- BEGIN GENERATED exit-codes: edit cmd/sbxray/*.go, then run `mise run generate` -->

Exit codes: 0 ok, 1 --fail-on threshold reached, 2 usage or parse error.

<!-- END GENERATED -->

## Standard Inspection Loop

```sh
# 1. Inspect the current project as strictly redacted JSON (safe to read in full)
sbxray --json

# 2. Inspect specific layered files (rightmost file wins)
sbxray base.sbxenv.yaml local.sbxenv.yaml --env-arg workspace=./app --json

# 3. Gate on warnings or risk severity
sbxray . --text --fail-on=warning
sbxray . --json --fail-on=high

# 4. Compare declarations against running sandboxes (read-only)
sbxray . --json --live
```

## Reading `--json` Output

Key top-level fields in `schemaVersion: "1"`:

- `meta`: `schemaVersion`, `targetSbxVersion`, `redaction` (`strict`), `sources[]` (`id`, `path`, `sha256`)
- `invocation`: resolved CLI options (`projectDir`, `name`, `clone`, `skipHostCommands`, `cloud`, etc.)
- `summary`: counts (`hostExec`, `hostPersistent`, `rwMounts`, `egressAllows`, `errors`, `warnings`)
- `diagnostics[]`: `level` (`error` | `warning` | `info`), `code`, `message`, `origin`
- `items[]`: resolved effective settings with `id`, `value`, `severity`, `badges`, `origins[]`, `history[]`
- `boundaries`: IDs of the `items[]` at each security boundary
- `coverage[]`: items outside static analysis (remote OCI kits, `:dev` templates, host-wide policies, unknown capabilities). Always mention these as unverified scope — never report a config as "completely safe".
- `live` (only with `--live`): `state`, `sandbox`, `drift[]`, `checked[]`, `skipped[]`, `problem`

## Need More Detail?

- Full flag reference & troubleshooting: `sbxray skills get core --full`

<!-- BEGIN GENERATED guides: edit cmd/sbxray/*.go, then run `mise run generate` -->

- `sbxray skills get core`: Core agent workflow, exit codes, JSON IR fields, and rules (--full adds flag reference, JSON schema example, and troubleshooting)
- `sbxray skills get ci`: CI and pull request gating with --fail-on, --redact, and --cloud
- `sbxray skills get live-drift`: Read-only comparison against running sbx sandboxes with --live
- `sbxray skills get memory`: Read-only memory pressure diagnosis across sandboxes with stop, limit-review, and disk cleanup candidates
- `sbxray skills get disk`: Read-only diagnosis of a sandbox's own root disk (space and inodes), kept apart from the host's, with safe cleanup candidates

<!-- END GENERATED -->

Use `sbxray describe [command]` for the CLI contract and `sbxray skills list --json` for the skill catalog.
