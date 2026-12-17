# DinhoOS Desktop (1.1.0)

A lightweight desktop edition built on top of the same payload as the headless
server edition. It adds XFCE, LightDM and a full-screen Chromium window that
serves **the same React dashboard as the web UI** — there is no separate native
UI to maintain.

## Build

```sh
PROFILE_DIR=iso/profile-desktop \
IMAGE_NAME=dinhoos-desktop-1.1.0-x86_64.iso \
./iso/qemu-build.sh
```

The script assembles the shared payload from `iso/profile`, copies it into the
desktop profile, and runs `mkarchiso` with `iso/profile-desktop`. The server ISO
(1.0.1) is unchanged.

## What is inside

- XFCE session + LightDM autologin as `dinhoos`
- `dinhoos-desktop-ui`: starts `dinhoos-ui :8080` (Caddy static server for the
  shipped dashboard) and opens `http://127.0.0.1:8080/` in Chromium kiosk mode
- the same 22-file payload, now with a `1.1.0` manifest version
- NetworkManager, key-only SSH, and all normal DinhoOS service files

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

Built and boot-tested on 2026-12-08:
`dist/dinhoos-desktop-1.1.0-x86_64.iso`, SHA-256
`b58aaccd151beaef380e99dd64ed26d8aab74add83c9772bf4c86271483a7156`.
Boot test confirmed payload verification (23 files), the locally served
dashboard, DHCP and key-only SSH. XFCE screen rendering was not visually
verified on this host (no VNC/GUI). The headless 1.0.1 ISO remains the stable
server artifact.
