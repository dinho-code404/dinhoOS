#!/usr/bin/env bash
# Build the DinhoOS ISO inside a KVM-accelerated Arch Linux live environment.
#
# The official Arch Linux ISO is booted with its own kernel and initramfs. Its
# archiso `script=` boot parameter downloads iso/qemu/setup.sh from the host and
# runs mkarchiso there. The produced ISO is extracted from the build disk image
# afterwards, so nothing on the host is installed or modified.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
profile_dir="${PROFILE_DIR:-$root/iso/profile}"
image="${IMAGE_NAME:-dinhoos-1.0.1-x86_64.iso}"
archiso="${ARCHISO:-}"
if [[ -z "$archiso" ]]; then
  for candidate in \
    "$HOME/Downloads/archlinux-2026.11.01-x86_64.iso" \
    "$HOME/Documents/exprements/archlinux-2026.11.01-x86_64.iso" \
    "$HOME/Documents/files/archlinux-2026.11.01-x86_64.iso"; do
    [[ -f "$candidate" ]] && { archiso="$candidate"; break; }
  done
fi
archiso="${archiso:-$HOME/Downloads/archlinux-2026.11.01-x86_64.iso}"
# /tmp is often a small tmpfs; the build disk grows to several GiB.
work="${WORK_DIR:-${XDG_DATA_HOME:-$HOME/.local/share}/dinhoos-build}"
disk="$work/disk.img"
dist="$root/dist"

for tool in qemu-system-x86_64 7z debugfs python3 blkid file; do
  command -v "$tool" >/dev/null || { echo "missing tool: $tool" >&2; exit 2; }
done
[[ -f "$archiso" ]] || { echo "Arch Linux ISO not found: $archiso" >&2; exit 2; }
[[ -f "$root/build/bin/dinhoos-installer" ]] || { echo "run 'make build-installer' first" >&2; exit 2; }
[[ -f "$root/dist/dinhoos-core" && -f "$root/dist/dinhoos-helper" ]] || { echo "build core and helper first" >&2; exit 2; }
[[ -f "$root/frontend/dist/index.html" ]] || { echo "build the frontend first" >&2; exit 2; }

mkdir -p "$work" "$work/serve" "$dist"

# Assemble the payload (binary checksums included) before packing the profile.
payload_version="$(sed -n 's/^iso_version="\(.*\)"$/\1/p' "$profile_dir/profiledef.sh")"
PAYLOAD_VERSION="${payload_version:-1.0.1}" bash "$root/iso/make-payload.sh"
install -m 0755 "$root/build/bin/dinhoos-installer" \
  "$profile_dir/airootfs/usr/local/bin/dinhoos-installer"
if [[ "$profile_dir" != "$root/iso/profile" ]]; then
  # Desktop edition reuses the exact same payload as the server edition.
  target_payload="$profile_dir/airootfs/usr/share/dinhoos/install/payload"
  rm -rf "$target_payload"
  mkdir -p "$(dirname "$target_payload")"
  cp -a "$root/iso/profile/airootfs/usr/share/dinhoos/install/payload" "$target_payload"
fi

if [[ ! -f "$work/vmlinuz-linux" || ! -f "$work/initramfs-linux.img" ]]; then
  echo "extracting kernel and initramfs from the Arch ISO"
  rm -rf "$work/extract"
  7z x -y -o"$work/extract" "$archiso" \
    arch/boot/x86_64/vmlinuz-linux arch/boot/x86_64/initramfs-linux.img >/dev/null
  cp "$work/extract/arch/boot/x86_64/vmlinuz-linux" "$work/"
  cp "$work/extract/arch/boot/x86_64/initramfs-linux.img" "$work/"
fi

label="$(blkid -p -o value -s LABEL "$archiso" 2>/dev/null || true)"
if [[ -z "$label" ]]; then
  label="$(file -b "$archiso" | grep -o "'[^']*'" | head -1 | tr -d "'")"
fi
echo "archiso label: ${label:-unknown}"

# Reuse the ISO's own kernel options (archisobasedir + archisosearchuuid/label)
# so the live initramfs can always locate the squashfs image.
bootopts="$(7z e -so "$archiso" loader/entries/01-archiso-linux.conf 2>/dev/null \
  | sed -n 's/^options[[:space:]]*//p' | head -1)"
echo "archiso boot options: ${bootopts:-<fallback to label>}"
[[ -n "$bootopts" ]] || bootopts="archisobasedir=arch archisolabel=$label"

[[ -f "$disk" ]] || truncate -s 24G "$disk"

echo "packing profile"
tar -czf "$work/serve/dinhoos-profile.tar.gz" -C "$profile_dir" .
install -m 0755 "$root/iso/qemu/setup.sh" "$work/serve/setup.sh"

echo "starting profile HTTP server on 127.0.0.1:8000"
( cd "$work/serve" && exec python3 -m http.server 8000 --bind 127.0.0.1 >/dev/null 2>&1 ) &
server_pid=$!
trap 'kill "$server_pid" 2>/dev/null || true' EXIT
sleep 1

echo "booting Arch Linux live environment and running mkarchiso"
append="$bootopts console=ttyS0 script=http://10.0.2.2:8000/setup.sh"

timeout 7200 qemu-system-x86_64 \
  -accel kvm -cpu host -smp 6 -m 3072 \
  -kernel "$work/vmlinuz-linux" -initrd "$work/initramfs-linux.img" \
  -append "$append" \
  -cdrom "$archiso" \
  -drive file="$disk",format=raw,if=virtio,cache=unsafe \
  -netdev user,id=n0 -device virtio-net-pci,netdev=n0 \
  -display none -serial file:"$work/serial.log" -no-reboot || true

echo
grep -a "DINHOOS-BUILD" "$work/serial.log" | tail -20 || true

expected_size="$(debugfs -R "stat /out/$image" "$disk" 2>/dev/null \
  | sed -n 's/.*Size: \([0-9][0-9]*\).*/\1/p' | head -1 || true)"
if [[ -z "$expected_size" ]]; then
  echo "ISO was not produced; last serial output:" >&2
  tr '\r' '\n' <"$work/serial.log" | tail -40 >&2 || true
  exit 1
fi

rm -f "$dist/$image"
debugfs -R "dump /out/$image $dist/$image" "$disk" >/dev/null 2>&1 || true
actual_size="$(stat -c%s "$dist/$image" 2>/dev/null || echo 0)"
if [[ "$actual_size" != "$expected_size" ]]; then
  echo "ISO extraction failed: expected $expected_size bytes, got $actual_size" >&2
  exit 1
fi
echo "extracted: $dist/$image ($actual_size bytes)"
ls -lh "$dist/$image"
sha256sum "$dist/$image"
