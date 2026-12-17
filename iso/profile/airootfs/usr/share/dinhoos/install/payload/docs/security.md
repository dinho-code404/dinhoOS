# Security

## Authentication and sessions

- Passwords are hashed with Argon2id; hashes are never returned by the API (`User.Public()`).
- Sessions use random tokens stored as SHA-256 hashes; cookies are HttpOnly, SameSite=Strict, and `Secure` is configurable (`secure_cookies`).
- CSRF token is bound to each session and required on mutating requests (`X-CSRF-Token`).
- Origin header is validated for state-changing requests.

## Privileged helper

- Unix socket at `/run/dinhoos/helper.sock`, mode restricted by filesystem permissions and peer UID/GID checks.
- Operation allowlist only (service actions, package checks/updates jobs, network apply/rollback helpers, disk/smart helpers, etc., as implemented). No generic shell endpoint.

## Network exposure

- Recommended: Caddy terminates TLS and reverse proxies to Core on loopback.
- Example firewall rules in `services/nftables/dinhoos.nft` (baseline drop, allow SSH/HTTP/HTTPS on `input`; review before production).

## File manager

- Sandboxed to configured roots; symlink escapes are rejected; operations are audited.

## Reporting issues

Security-sensitive issues should be handled privately with the maintainers when possible; avoid filing public issues with exploit details.
