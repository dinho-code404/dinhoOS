#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
required=(
  "README.md"
  "docs/architecture.md"
  "docs/security.md"
  "docs/install.md"
  "docs/operations.md"
  "docs/iso-build.md"
  "docs/status.md"
)

for f in "${required[@]}"; do
  if [[ ! -f "$ROOT/$f" ]]; then
    echo "missing required doc: $f" >&2
    exit 1
  fi
done

echo "docs-check: required documents are present."
