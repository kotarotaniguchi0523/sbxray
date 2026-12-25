---
name: disk
description: Read-only diagnosis of a sandbox's own root disk (space and inodes), kept apart from the host's, with safe cleanup candidates
---
# sbxray — Guest Disk Diagnosis

A sandbox's `/` has a fixed size (20 GB by default), so it can fill up while the host still has hundreds of GiB free.

## Commands

```sh
# Inside the sandbox: measure with statfs
sbxray disk diagnose --json

# Elsewhere: read values taken in the guest (this command's --json output, or df output)
sbxray disk diagnose --json --snapshot df.txt
```

To take a snapshot without sbxray in the guest, the user can run this on the host. `sbx exec` starts a stopped sandbox, so do not run it yourself:

```sh
sbx exec <sandbox-name> sh -c 'export LC_ALL=C; df -PkT / /var/lib/docker; df -PiT / /var/lib/docker' > df.txt
```

## Flags

<!-- BEGIN GENERATED disk-flags: edit cmd/sbxray/*.go, then run `mise run generate` -->

| Flag | Description |
|---|---|
| `--text` | Emit plain text (default) |
| `--json` | Emit JSON (no paths; --snapshot can read it back) |
| `--snapshot FILE` | Read values taken in a guest instead of measuring ('-' for stdin) |
| `-h, --help` | Show this help |

<!-- END GENERATED -->

## Output Fields

- `schemaVersion` (`"1"`), `kind` (`disk-diagnosis`), `redaction` (always `strict`)
- `status`: `ok` | `medium` | `high` | `unknown`, for the guest's root filesystem only
- `filesystems[]`: `kind` (`guest-root`, `guest-docker`, `guest-volume`, `host-shared`), `bytes` and `inodes` (`total`, `used`, `available`, `usedPercent`), each `null` when unknown
- `findings[]`: `severity`, `kind` (`<filesystem kind>-space`, `<filesystem kind>-inodes`, `root-ok`), `title`, `evidence`
- `caches[]`: measured size of each known cache (`id`, `bytes`, `partial`)
- `cleanupCandidates[]`: regenerable caches on `/` with `bytes` (`partial: true` marks a lower bound) and a manual `command`
- `protected[]`, `checks[]`, `notes[]`: relay these with any cleanup advice
- `source` (`guest`, `snapshot-json`, `snapshot-df`, `none`), `measuredAt` (`null` for df input), `problem` (why nothing was read, if so)

Thresholds are sbxray's own: 85% is `medium`, 95% is `high`, and less than 1 GiB available on `/` is `high`. The exit code stays 0 whatever the status.

## Rules for Agents

- Never treat `host-shared` space as room in the guest.
- Never run a cleanup command without the user's approval, and never while a build or install is running.
- Never delete databases, Docker volumes, uncommitted work, agent history, or files in `/tmp` to make room.
- Report `unknown` as unknown. No paths are emitted; do not add them.
