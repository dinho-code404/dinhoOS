# Architecture

## Components

- **dinhoos-core** (`core/cmd/dinhoos-core`): HTTP API, WebSocket metrics, serves the built dashboard, orchestrates system/app/file/backup operations. Runs as an unprivileged service user (`dinhoos`) in production.
- **dinhoos-helper** (`core/cmd/dinhoos-helper`): root-only daemon exposing a fixed set of privileged operations over a Unix socket (`/run/dinhoos/helper.sock`). Uses `SO_PEERCRED` to accept only the `dinhoos` user.
- **Dashboard** (`frontend/`): React SPA built with Vite; talks to Core over REST + WebSocket under `/api/v1`.
- **Installer** (`installer/`): Go program used in the live ISO to partition (UEFI/GPT), install packages, copy payload, configure boot (systemd-boot), users, and services.

## Data flow

```
Browser → Caddy (:443) → dinhoos-core (:8080) → helper.sock (root ops) + Docker CLI + local files
```

## Persistence

- Core state (users, sessions metadata, settings, app install records, schedules): bbolt store under the data directory.
- App data: generated Compose projects under apps directory; manifests in catalog directory.

## Security boundaries

- Core never runs arbitrary shell commands from API input; it calls allowlisted helpers and the privileged helper.
- Helper validates operation names and arguments against a fixed registry and returns structured results.
- Mutating API requests require CSRF token and same-origin checks; sessions are cookie-based with idle/absolute expiry.
