---
name: memory
description: Read-only memory pressure diagnosis across sandboxes with stop, limit-review, and disk cleanup candidates
---
# sbxray — Memory Pressure Diagnosis

Diagnose memory pressure across local sandboxes without changing anything.

## Commands

```sh
# Files in the working directory and the host only (default: no sbx call)
sbxray memory diagnose --json

# Also read existing sandboxes with `sbx ls --json --no-input`
sbxray memory diagnose --json --live

# Human-readable (Japanese) report
sbxray memory diagnose --text --live
```

## Flags

<!-- BEGIN GENERATED memory-flags: edit cmd/sbxray/*.go, then run `mise run generate` -->

| Flag | Description |
|---|---|
| `--text` | Emit plain text (default) |
| `--json` | Emit JSON (strictly redacted) |
| `--redact` | Apply strict redaction to text |
| `--live` | Read sandboxes with 'sbx ls --json --no-input' (read-only) |
| `--offline` | Never run sbx (default) |
| `-h, --help` | Show this help |

<!-- END GENERATED -->

## Three Things Kept Apart

- **Host** (`host`): physical memory (`hw.memsize`), swap (`vm.swapusage`) and memory pressure (`kern.memorystatus_vm_pressure_level`: `normal` | `warning` | `critical`), read through sysctl on macOS only. On any other OS, or inside a sandbox, every host value is `null` / `unknown`.
- **Limit** (`sandboxes[].limit`): `sandboxOptions.memory` from the environment file (`source: declared`), the documented default of 50% of host memory clamped to 512 MiB–32 GiB (`source: default-estimate`), or `source: unknown` (no file found, unreadable value, unknown host). A limit is not usage.
- **Guest usage** (`sandboxes[].guestUsageBytes`): always `null`. `sbx`'s listings do not report it; the interactive `sbx` dashboard shows it.

## Output Fields

- `schemaVersion` (`"1"`), `kind` (`memory-diagnosis`), `redaction` (always `strict`)
- `totals`: how many sandboxes are running, stopped, or not created, and the sum of the running limits
- `findings[]`: `severity`, `kind` (`host-pressure`, `host-swap`, `limits-exceed-host`, `limit-above-host`, `limit-above-75-percent`, `limit-below-minimum`, `not-responding`, `no-pressure`), `title`, `evidence[]`, `subject`, `source`
- `stopAdvice`, `stopCandidates[]` (running sandboxes, longest unused first, with `reasons[]` and a manual `command`), `limitReviews[]`
- `diskCandidates[]` (stopped sandboxes) and `diskCommands[]` (`sbx df`, `sbx prune --dry-run`, `sbx template prune --dry-run`) — about disk, not memory; for a sandbox whose own `/` is filling up use `sbxray skills get disk`
- `notes[]`: the limits of the diagnosis; relay them with any conclusion

## Rules for Agents

- Never run the suggested `sbx stop` / `sbx prune` / `sbx df` commands yourself; show them to the user.
- Report unknown values as unknown. Do not estimate guest usage from limits.
- Stop and disk candidates appear only with `--live` when `sbx ls` answered (`live.available`).
- `--json` is strictly redacted: names of sandboxes no file declares are `<redacted>-N` and get no `command`; no paths are emitted.
