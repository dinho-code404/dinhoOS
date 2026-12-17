# DinhoOS Desktop (1.1.1)

A lightweight desktop edition built on top of the same payload as the headless
server edition. It adds XFCE, LightDM and a full-screen Chromium window that
serves **the same React UI as the web dashboard** — there is no separate native
UI to maintain. Since 1.1.1 the kiosk opens the 16-step web installer wizard
(`/install`); the dashboard preview stays available on port 8080.

## Build

```sh
PROFILE_DIR=iso/profile-desktop \
IMAGE_NAME=dinhoos-desktop-1.1.1-x86_64.iso \
./iso/qemu-build.sh
```

The script assembles the shared payload from `iso/profile`, copies it into the
desktop profile, and runs `mkarchiso` with `iso/profile-desktop`. The server ISO
(1.0.1) is unchanged.

## What is inside

- XFCE session + LightDM autologin. The *live* session logs in as root —
  like the archiso live environment itself — so the installer server can
  really partition disks. The installed system's root stays locked.
- `dinhoos-desktop-ui`: starts `dinhoos-ui :8080` (dashboard preview),
  starts `dinhoos-installer --web` on `127.0.0.1:8081` serving the payload
  web UI, and opens `http://127.0.0.1:8081/install` in Chromium kiosk mode
- the same payload, now with a `1.1.1` manifest version
- NetworkManager, key-only SSH, and all normal DinhoOS service files

## Web installer wizard

The kiosk opens the 16-step wizard in the same React UI: Welcome,
Language & Region, Hardware Detection, Installation Mode, Disk
Configuration, Storage Setup, Network Configuration, Hostname & Domain,
Administrator Account, Security Setup, System Services, Virtualization,
Package Selection, Review Configuration, Installation Progress, and
Installation Complete.

Hardware/disk/network/locale/timezone data is read live from the running
system. Storage supports a single disk; RAID/LVM/ZFS are shown as
unsupported. The Review step re-validates with the installer core and
requires typing the exact `ERASE /dev/...` phrase before anything is
written. See `docs/install.md` for the manual `--web` invocation.

## ESXi-style installer

The desktop ISO includes `dinhoos-install`. Run it from the console:

```text
Available disks:
  ...
Target disk (e.g. /dev/sda): /dev/sda
WARNING: ALL data on /dev/sda will be erased.
Type ERASE to continue: ERASE
SSH public key path [Enter for embedded build-host key]:
```

It then calls `dinhoos-installer --disk ... --ssh-key ... --yes`. The installer
still verifies the payload and the target disk before touching anything.
The embedded key is the public half of `~/.ssh/dinhoos_live_ed25519`, so the
same private key works for the live environment and the installed system.

## Status

Built and boot-tested on 2026-12-15:
`dist/dinhoos-desktop-1.1.1-x86_64.iso`, SHA-256
`5476aa94b0883c6bf1bf49bd95269d4f7571826a61acc08875354bc4027c4dce`.
Boot test confirmed payload verification (23 files), the locally served
dashboard, DHCP and key-only SSH. Additionally, inside the booted VM the
web installer was started on port 8081: `/api/install/status` answered
`idle`, `/install` returned HTTP 200, and `/api/hardware` returned the
VM's real CPU/RAM/firmware data. XFCE screen rendering was not visually
verified on this host (no VNC/GUI). The headless 1.0.1 ISO remains the
stable server artifact.
