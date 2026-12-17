# Operations

## Services

- `dinhoos-helper.service` — privileged helper (root).
- `dinhoos-core.service` — API + dashboard.
- `caddy.service` — reverse proxy / TLS termination (recommended).
- `docker.service` — container runtime for apps.

## Logs

- Core logs: `journalctl -u dinhoos-core -f`
- Helper logs: `journalctl -u dinhoos-helper -f`
- Dashboard **Logs** page reads journal entries via the API (filtered).

## Backups

- Use the dashboard Backups page or API. Backups are tar.gz archives with metadata and checksums recorded in state.
- Restore replaces selected paths; Core may require a service restart depending on what was restored (see API behavior).

## Updates

- System package updates are performed through the privileged helper using `pacman`/`checkupdates` flows exposed by the API (admin only to apply).

## Troubleshooting

- If the dashboard shows “Helper offline”, verify `dinhoos-helper` is running and the socket exists at `/run/dinhoos/helper.sock` with correct permissions.
- If apps fail to start, check `docker compose` output in the app detail logs and ensure the app data directories are writable.
