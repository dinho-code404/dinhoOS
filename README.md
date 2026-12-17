# DinhoOS

DinhoOS is an Arch Linux based, self-hosted home server operating system. It ships as a UEFI installable image with a local dashboard (React), a Go API/service (`dinhoos-core`), a root-only privileged helper (`dinhoos-helper`), Docker Compose backed app installs, and secure-by-default server hardening files.

## What this repo contains

- `core/` — Go backend (`dinhoos-core`, `dinhoos-helper`)
- `frontend/` — React + TypeScript dashboard (Vite)
- `installer/` — Go disk installer used inside the live ISO
- `app-store/` — validated app manifests (14 apps)
- `services/` — systemd units, Caddy config, nftables example, Docker daemon config, sysusers/tmpfiles
- `scripts/` — helper scripts (bootstrap, docs helpers)
- `docs/` — architecture, security, install, operations, and status notes
- `iso/` — archiso profile sources (see `docs/iso-build.md`)

## Release 1.0.1

- Bootable image: `dist/dinhoos-1.0.1-x86_64.iso` (1006 MiB)
- SHA-256: `5dab8b4de2dbb8ef90b2d3351783276bd1e7cc0fd2db640833b9cb0ba799b36a`
- Verified by booting in QEMU and running `dinhoos-installer --verify-payload`
  inside the image; the boot test also serves the bundled dashboard with
  `dinhoos-ui`. See `docs/status.md` for the full evidence and
  `docs/iso-build.md` for reproduction steps.

## Release 1.1.1 (Desktop + web installer)

- Bootable desktop image: `dist/dinhoos-desktop-1.1.1-x86_64.iso` (1.3 GiB)
- SHA-256: `5476aa94b0883c6bf1bf49bd95269d4f7571826a61acc08875354bc4027c4dce`
- XFCE + LightDM kiosk opening the 16-step web installer wizard in the same
  React UI (`dinhoos-installer --web`); hardware/disk/network data is real,
  RAID/LVM/ZFS are shown as unsupported. See `docs/desktop.md`.

## Current status (honest)

| Area | Status |
|------|--------|
| Backend API + privileged helper protocol | Implemented in `core/` (see tests) |
| Dashboard UI (all sections) | Implemented in `frontend/` (builds locally) |
| App catalog (14 manifests) | Implemented and validated |
| Installer (`installer/`) | Implemented + unit tests pass (not run on real disks here) |
| ISO profile + build | Arch `mkarchiso` profile and QEMU/KVM build path implemented — see `dist/` and `docs/iso-build.md` |
| Tests | Backend unit/integration tests pass in this repo; frontend production build passes |

## Prerequisites (development host)

- Linux x86_64
- Bash, curl, tar
- Docker is **not required** to run unit tests, but is required to exercise container/app flows
- Project-local toolchains are installed via `make bootstrap` into `.toolchain/`

## Quick start (development)

```bash
make bootstrap
make build
```

Run the core in development mode (uses `.devdata/`, serves `frontend/dist` if built):

```bash
cd /path/to/dinhoos
DINHOOS_DEV=1 DINHOOS_LISTEN=127.0.0.1:18080 ./dist/dinhoos-core
```

On first run you will see a setup token in logs or `.devdata/setup-token`. Open the dashboard URL printed/logged context, complete setup, then sign in.

Build frontend:

```bash
cd frontend
export PATH="$PWD/../.toolchain/node/bin:$PATH"
npm install
npm run build
```

## Build commands

```bash
make build-core
make build-installer
make build-web
make test-core
```

## Security notes

- Privileged operations are isolated in `dinhoos-helper` over a Unix socket with peer credential checks and an allowlisted operation registry.
- Dashboard sessions use HttpOnly cookies, CSRF protection for mutating API calls, and origin checks.
- Secrets (password hashes, session tokens) are never returned to the API; responses use sanitized user objects.
- Do not run destructive disk operations from this repository on your main machine.

## Documentation

- `docs/architecture.md`
- `docs/security.md`
- `docs/install.md`
- `docs/operations.md`
- `docs/iso-build.md`
- `docs/status.md`

## License

MIT — see `LICENSE`.
