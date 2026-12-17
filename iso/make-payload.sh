#!/usr/bin/env bash
# Assemble the DinhoOS installation payload inside the archiso airootfs overlay.
# The payload is verified by dinhoos-installer before any disk is touched.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
payload="$root/iso/profile/airootfs/usr/share/dinhoos/install/payload"

rm -rf "$payload"
mkdir -p "$payload"/bin "$payload"/web "$payload"/app-store "$payload"/services "$payload"/docs

install -m 0755 "$root/dist/dinhoos-core" "$payload/bin/dinhoos-core"
install -m 0755 "$root/dist/dinhoos-helper" "$payload/bin/dinhoos-helper"
cp -a "$root/frontend/dist/." "$payload/web/"
install -m 0644 "$root/app-store/nextcloud.yaml" "$payload/app-store/nextcloud.yaml"
cp -a "$root/services/." "$payload/services/"
cp -a "$root/docs/." "$payload/docs/"

# Build the checksum manifest the installer verifies at runtime.
python3 - "$payload" <<'PY'
import hashlib, json, os, sys

payload = sys.argv[1]
files = {}
for base, _dirs, names in os.walk(payload):
    for name in names:
        path = os.path.join(base, name)
        rel = os.path.relpath(path, payload)
        if rel == "manifest.json":
            continue
        with open(path, "rb") as fh:
            files[rel] = hashlib.sha256(fh.read()).hexdigest()

with open(os.path.join(payload, "manifest.json"), "w", encoding="utf-8") as fh:
    json.dump({"version": os.environ.get("PAYLOAD_VERSION", "1.0.1"), "files": dict(sorted(files.items()))}, fh, indent=2)
    fh.write("\n")
print(f"payload: {len(files)} files hashed")
PY
