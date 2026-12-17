# ISO build (archiso)

## Status

The DinhoOS ISO is built with Arch Linux's own `mkarchiso` from the profile in
`iso/profile/`. `mkarchiso` only runs on Arch Linux, so `iso/qemu-build.sh`
boots the official Arch Linux ISO in a KVM VM, runs `mkarchiso` there, and
copies the finished image back to `dist/`. Nothing is installed on the host and
no host disk is touched.

Requirements on the build host: `qemu-system-x86_64` with `/dev/kvm`, `7z`,
`python3`, `debugfs`, `blkid`, and an official Arch Linux ISO.

## Build

```sh
# Any Linux host with QEMU/KVM:
ARCHISO=/path/to/archlinux-YYYY.MM.DD-x86_64.iso ./iso/qemu-build.sh
```

The script:

1. runs `iso/make-payload.sh` (payload + SHA-256 manifest) and refreshes the
   installer binary in the profile,
2. extracts `vmlinuz-linux` and `initramfs-linux.img` from the Arch ISO,
3. serves the packed profile over HTTP on `127.0.0.1:8000`,
4. boots the Arch live environment with `-kernel`/`-initrd` and archiso's
   `script=` parameter, which runs `iso/qemu/setup.sh` in the guest,
5. lets the guest run `mkarchiso -v -w /mnt/work -o /mnt/out /root/profile` on a
   raw virtio build disk,
6. extracts `dist/dinhoos-1.0.1-x86_64.iso` from that disk with `debugfs`.

On an Arch Linux host with `archiso` installed, `iso/build.sh` runs `mkarchiso`
directly.

Build disk layout inside the guest: `/mnt/cache` (pacman cache), `/mnt/work`
(mkarchiso work directory), `/mnt/out` (ISO output). The build disk keeps its
ext4 filesystem between runs, so repeated builds reuse the package cache.

The host work directory defaults to `~/.local/share/dinhoos-build` (override
with `WORK_DIR`). Do not put it on a small tmpfs: the build disk grows to
several gigabytes.

## Profile

- `iso/profile/profiledef.sh` — `iso_name=dinhoos`, `iso_label=DINHOOS_202611`,
  `iso_version=1.0.1`, `install_dir=dinhoos`, boot modes `bios.syslinux` and
  `uefi.systemd-boot`, squashfs xz.
- `iso/profile/packages.x86_64` — live system packages: kernel, firmware,
  mkinitcpio archiso hooks, systemd, NetworkManager, OpenSSH, Docker, Caddy,
  nftables, and installation tooling.
- `iso/profile/airootfs/etc/mkinitcpio.conf.d/archiso.conf` — archiso initramfs
  hooks with xz compression.
- `iso/profile/airootfs/usr/share/dinhoos/install/payload/` — installer payload
  (core, helper, dashboard, app catalog, service files, docs) plus
  `manifest.json` with per-file SHA-256.
- `iso/profile/airootfs/usr/local/bin/dinhoos-installer`, `dinhoos-setup`, and
  `dinhoos-ui` — installer entry points and a local preview server for the
  bundled dashboard design (`dinhoos-ui :8080`).
- Kernel parameters include `console=tty0 console=ttyS0,115200` so headless
  servers can be installed and recovered over a serial console.

## Boot test

```sh
./iso/qemu-test.sh dist/dinhoos-1.0.1-x86_64.iso
```

The test boots the produced ISO in QEMU (BIOS/syslinux) over a serial console,
logs in to the live environment, runs
`dinhoos-installer --verify-payload`, and starts `dinhoos-ui` to confirm the
bundled dashboard HTML is served from the image. It exits non-zero if the ISO
does not boot, the payload does not verify, or the UI preview fails.

UEFI boot testing needs OVMF (`edk2-ovmf`) installed on the test host; the
profile ships a systemd-boot entry for UEFI media.

## Verification checklist

- [x] ISO boots to the live environment (serial console, QEMU/BIOS)
- [x] `dinhoos-installer --verify-payload` succeeds with the shipped payload
  (verified inside the booted 1.0.1 ISO: 22 files, exit 0)
- [x] Bundled dashboard design is served from the ISO with `dinhoos-ui`
- [x] Live ISO obtains a DHCP address (NetworkManager) and accepts key-only SSH
- [ ] `dinhoos-installer --plan ...` on a real target disk (needs a scratch disk)
- [ ] Full install to a scratch disk and first boot (manual test)
- [ ] Dashboard reachable after install behind Caddy

Record results in `docs/status.md` with dates and commands used.
