#!/usr/bin/env bash
set -euo pipefail

ISO_PATH="${1:-}"
if [[ -z "$ISO_PATH" ]]; then
  echo "usage: $0 <path-to-iso>" >&2
  exit 1
fi
if [[ ! -f "$ISO_PATH" ]]; then
  echo "not found: $ISO_PATH" >&2
  exit 1
fi
echo "ISO: $ISO_PATH"
echo "size: $(du -h "$ISO_PATH" | awk '{print $1}')"
echo "sha256:"
sha256sum "$ISO_PATH"
echo
echo "Boot validation: ./iso/qemu-test.sh <path-to-iso> (QEMU/BIOS, performed for 1.0.1)."
echo "UEFI boot testing requires OVMF firmware on the test host (not performed here)."
