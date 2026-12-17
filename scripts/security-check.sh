#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

echo "[security-check] scanning for obvious unsafe patterns..."

# Disallow obvious hardcoded secrets markers in source (best-effort).
if grep -rnE "(BEGIN RSA PRIVATE KEY|BEGIN OPENSSH PRIVATE KEY|password\s*:=\s*\"[^\"]{8,}\")" core frontend/src 2>/dev/null | grep -v "_test.go" | grep -v "node_modules" | head -5; then
  echo "warning: potential hardcoded secret-like content found (review above)." >&2
else
  echo "[security-check] no obvious hardcoded secrets found (heuristic)."
fi

echo "[security-check] done."
