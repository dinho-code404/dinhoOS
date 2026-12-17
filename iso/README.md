# ISO profile

Archiso (releng-based) profile for DinhoOS.

## Contents

- `profile/` — archiso profile (`profiledef.sh`, `packages.x86_64`, `pacman.conf`,
  `syslinux/`, `efiboot/`, `airootfs/`)
- `profile/airootfs/usr/share/dinhoos/install/payload/` — installer payload
  (core, helper, web dashboard, app-store manifest, service files) with a
  SHA-256 `manifest.json`
- `make-payload.sh` — reassembles the payload from repository build artifacts
- `qemu-build.sh` — builds the ISO in a KVM-accelerated Arch Linux live
  environment (no Arch host installation required)
- `qemu/setup.sh` — guest script that runs `mkarchiso` inside that environment
- `build.sh` — direct `mkarchiso` wrapper for an Arch Linux host
- `verify.sh` — size and checksum inspection helper

## Build paths

### From an Arch Linux host with `archiso`

```sh
./build.sh 1.0.1 /path/to/this/profile
```

### From any Linux host with QEMU/KVM (used here)

Requires an official Arch Linux ISO, `qemu-system-x86_64`, `7z`, `expect`-free
serial capture, `python3`, and `debugfs`:

```sh
ARCHISO=~/Downloads/archlinux-2026.11.01-x86_64.iso ./qemu-build.sh
```

The script extracts the Arch ISO kernel/initramfs, boots it with KVM, runs
`mkarchiso` from `qemu/setup.sh` via archiso's `script=` boot parameter, then
extracts `dist/dinhoos-1.0.1-x86_64.iso` from the build disk image.

## Requirements on the build host

`mkarchiso` is Arch Linux only. The QEMU path provides that environment without
modifying the host: no packages are installed on the host and no disks are
formatted.
