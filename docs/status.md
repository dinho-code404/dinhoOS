# DinhoOS status (honest)

Last updated: 2026-11-21 (release check for 1.0.1).

## Implemented and verified in this workspace

- **Backend**: `core/` compiles; `go test -count=1 ./...` and `go vet ./...` pass
  for all packages (`api`, `apps`, `auth`, `backups`, `files`, `security`,
  `users`, etc.).
- **Installer**: `installer/` compiles; its tests and `go vet ./...` pass.
  `dinhoos-installer --verify-payload` verifies the real staged payload
  (**22 files**, including core, helper, web, app catalog, services and docs).
- **Frontend**: `npm run build` in `frontend/` succeeds with the project-local
  Node toolchain; output is in `frontend/dist/`.
- **App catalog**: 14 app manifests validated by backend tests and the runtime
  catalog endpoint.
- **Dashboard smoke (local dev)**: logged into the dev core on
  `127.0.0.1:18080`, checked Overview, Apps catalog and navigation without
  runtime crashes.
- **ISO profile**: valid `mkarchiso` profile in `iso/profile/` (profiledef,
  packages, pacman.conf, syslinux BIOS + systemd-boot UEFI entries, airootfs
  overlay). `./iso/scripts/verify-packages.sh` confirms that all **51 ISO**
  packages and all **30 installer** packages exist in current Arch repos.
- **Static checks**: `make docs-check` and `make security-check` pass.

## Verified release artifact (2026-11-23)

Built with `./iso/qemu-build.sh` in a KVM Arch Linux live environment using
the profile in `iso/profile/`:

- `dist/dinhoos-1.0.1-x86_64.iso` — 1,066,434,560 bytes (1018 MiB)
- SHA-256: `5dab8b4de2dbb8ef90b2d3351783276bd1e7cc0fd2db640833b9cb0ba799b36a`
- Official Arch ISO used for the build verified against upstream `sha256sums.txt`
  before use.

Boot test `./iso/qemu-test.sh dist/dinhoos-1.0.1-x86_64.iso` (QEMU/BIOS, serial
console) produced:

- syslinux menu `DinhoOS Home Server`, kernel parameters include
  `console=tty0 console=ttyS0,115200`;
- `dinhoos login:` prompt and root shell with `hostname = dinhoos`;
- `/usr/share/dinhoos/install/payload/manifest.json` present in the image;
- `dinhoos-installer --verify-payload` → **`Payload 1.0.1 verified (22 files).`**,
  exit code `0`;
- `dinhoos-ui` served the bundled dashboard HTML from the booted ISO
  (`BOOT-TEST: dashboard UI preview served from the ISO`);
- NetworkManager obtained a DHCP address in the booted live environment
  (`BOOT-TEST: live network has DHCP address`);
- SSH into the live ISO with the build-host key succeeded
  (`BOOT-TEST: live ISO SSH with build-host key works`). Live SSH is key-only;
  the private key is `~/.ssh/dinhoos_live_ed25519` on the build host and is
  never stored in the repository.

The test exits non-zero on any boot or payload failure; it passed on the
artifact above. No disk was partitioned or formatted on the host.

## Desktop edition (1.1.1, 2026-12-15)

- `dist/dinhoos-desktop-1.1.1-x86_64.iso` — 1,383,366,656 bytes (1.3 GiB)
- SHA-256: `5476aa94b0883c6bf1bf49bd95269d4f7571826a61acc08875354bc4027c4dce`
- Built from `iso/profile-desktop`. The Chromium kiosk now opens the
  16-step web installer wizard (`dinhoos-installer --web` on
  `127.0.0.1:8081`); the CLI `dinhoos-install` wrapper remains available.
- Boot test: `dinhoos login:` prompt, `Payload 1.1.1 verified (23 files)`,
  exit 0, dashboard served from the ISO, DHCP address obtained, key-only SSH
  into the live ISO works; serial boot log shows
  `Started Light Display Manager` (LightDM enabled via `display-manager.service`
  and `graphical.target`).
- Web installer verified inside the booted VM: `/api/install/status`
  answered `idle`, `/install` returned HTTP 200, `/api/hardware` returned
  the VM's real CPU/RAM/firmware. On the build host the API likewise
  returned the host's real CPU/RAM/disk data and refused a mounted disk.
- **Not verified:** a full install onto a virtual disk from the wizard
  (no target disk was erased in tests), and the XFCE desktop rendering
  itself (no VNC/GUI display on this host). Use
  `~/Documents/boot-dinhoos-desktop.sh` to see it.

## Implemented but not end-to-end verified here

- **Installer execution on real disks**: no partitioning or formatting was
  performed on this host; only `--verify-payload` and `--plan`-level checks
  were exercised.
- **App lifecycle against Docker**: manager logic exists; full install/start/
  stop/update flows need Docker and the privileged helper on a target system.
- **Network/storage privileged operations**: implemented in `dinhoos-helper`;
  require root and real host services (NetworkManager, udisks/smartctl).
- **Backup restore/apply with real data volumes**: needs integration testing
  on the target layout.
- **UEFI boot of the finished ISO**: the profile ships a systemd-boot entry,
  but this build host has no OVMF firmware, so only BIOS boot can be tested.
