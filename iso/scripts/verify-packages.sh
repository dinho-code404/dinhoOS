#!/usr/bin/env bash
# Verify that every package listed for the ISO and for the installer exists in
# the Arch Linux repositories. Network access is required; only repository
# databases are downloaded (a few megabytes).
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
iso_list="${1:-$root/iso/profile/packages.x86_64}"
installer_src="$root/installer/internal/installer/installer.go"
mirror="${ARCH_MIRROR:-https://arch.mirror.constant.com}"

[[ -f "$iso_list" ]] || { echo "package list not found: $iso_list" >&2; exit 2; }
[[ -f "$installer_src" ]] || { echo "installer source not found: $installer_src" >&2; exit 2; }

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "mirror: $mirror"
for repo in core extra; do
  mkdir -p "$tmp/$repo"
  echo "fetching $repo database"
  curl -fsSL --retry 3 --max-time 120 "$mirror/$repo/os/x86_64/$repo.db" -o "$tmp/$repo.db"
  tar -xzf "$tmp/$repo.db" -C "$tmp/$repo"
done
awk '/^%NAME%$/ { getline; print }' "$tmp"/core/*/desc "$tmp"/extra/*/desc | sort -u >"$tmp/available.txt"

check_list() {
  local label="$1" file="$2" missing=() count=0 pkg
  local -a wanted=()
  mapfile -t wanted < <(grep -v -E '^\s*(#|$)' "$file")
  for pkg in "${wanted[@]}"; do
    count=$((count + 1))
    grep -qxF "$pkg" "$tmp/available.txt" || missing+=("$pkg")
  done
  echo "$label: $count packages"
  if ((${#missing[@]})); then
    echo "  missing from Arch repositories: ${missing[*]}" >&2
    return 1
  fi
  return 0
}

awk '/^var Packages = \[\]string\{/,/^\}/' "$installer_src" \
  | grep -o '"[^"]*"' | tr -d '"' >"$tmp/installer_packages.txt"

status=0
check_list "ISO package list" "$iso_list" || status=1
check_list "installer package set" "$tmp/installer_packages.txt" || status=1

if ((status != 0)); then
  exit 1
fi
echo "all packages exist in the Arch repositories"
