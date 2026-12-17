#!/usr/bin/env bash
# Download project-local Go and Node.js toolchains into .toolchain/.
#
# This script never touches the host package manager and never requires root.
# Toolchain versions are pinned for reproducible builds.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TOOLCHAIN="$ROOT/.toolchain"
GO_VERSION="${GO_VERSION:-1.27.4}"
NODE_VERSION="${NODE_VERSION:-26.13.1}"
ARCH="linux-amd64"
GO_ARCH="linux-amd64"
NODE_ARCH="linux-x64"

mkdir -p "$TOOLCHAIN"

if [ -x "$TOOLCHAIN/go/bin/go" ]; then
  echo "Go already installed: $("$TOOLCHAIN/go/bin/go" version)"
else
  echo "Downloading Go $GO_VERSION ..."
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  curl -fsSL "https://go.dev/dl/go${GO_VERSION}.${GO_ARCH}.tar.gz" -o "$tmp/go.tgz"
  mkdir -p "$TOOLCHAIN/go"
  tar -C "$TOOLCHAIN/go" --strip-components=1 -xzf "$tmp/go.tgz"
  echo "Installed: $("$TOOLCHAIN/go/bin/go" version)"
fi

if [ -x "$TOOLCHAIN/node/bin/node" ] && [ -x "$TOOLCHAIN/node/bin/npm" ]; then
  echo "Node already installed: $("$TOOLCHAIN/node/bin/node" --version)"
else
  echo "Downloading Node.js $NODE_VERSION ..."
  tmp="$(mktemp -d)"
  trap 'rm -rf "$tmp"' EXIT
  curl -fsSL "https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-${NODE_ARCH}.tar.xz" -o "$tmp/node.tar.xz"
  mkdir -p "$TOOLCHAIN/node"
  tar -C "$TOOLCHAIN/node" --strip-components=1 -xJf "$tmp/node.tar.xz"
  echo "Installed: node $("$TOOLCHAIN/node/bin/node" --version), npm $("$TOOLCHAIN/node/bin/npm" --version)"
fi

echo "Toolchains available in $TOOLCHAIN"
