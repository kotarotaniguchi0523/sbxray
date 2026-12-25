#!/bin/bash
# generate.sh - redraw the components in the documents and the help goldens from the code.
# `mise run generate`, the commit hook, and relock.yml all run it.
set -euo pipefail
cd "$(dirname "$0")/../.."
UPDATE_GENERATED=1 go test -count=1 -run '^(TestDocumentsShowWhatTheCodeDraws|TestHelpMatchesItsGolden)$' ./cmd/sbxray
