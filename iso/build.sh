#!/usr/bin/env bash
# DinhoOS ISO build wrapper around archiso (mkarchiso).
#
# mkarchiso exists only on Arch Linux. On other hosts use iso/qemu-build.sh,
# which runs the same profile inside an Arch live environment.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
profile="$root/iso/profile"
work="${WORK_DIR:-/tmp/dinhoos-iso-work}"
out="$root/dist"

until [[ $# -eq 0 ]]; do
  case "$1" in
    --profile) profile="$2"; shift 2 ;;
    --out) out="$2"; shift 2 ;;
    --work) work="$2"; shift 2 ;;
    -h|--help)
      echo "usage: $0 [--profile DIR] [--out DIR] [--work DIR]"
      exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

if ! command -v mkarchiso >/dev/null 2>&1; then
  echo "mkarchiso is not installed; install archiso on Arch Linux," >&2
  echo "or build from any Linux host with ./iso/qemu-build.sh." >&2
  exit 2
fi

version="$(sed -n 's/^iso_version="\(.*\)"$/\1/p' "$profile/profiledef.sh")"
echo "building DinhoOS ${version:-unknown} from $profile"
mkdir -p "$work" "$out"
mkarchiso -v -w "$work" -o "$out" "$profile"
sha256sum "$out"/dinhoos-*.iso
