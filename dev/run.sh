#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Build the PWA + binary and serve dev/config.yaml on 127.0.0.1:8080.
# Dev password: kubemaze-dev
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(dirname "$here")"
cd "$root"
[ -f dev/config.yaml ] || { echo "run dev/k3s/up.sh first" >&2; exit 1; }

# The web is a placeholder until Task 6; don't fail the run on it.
if [ -f web/package.json ]; then
  (cd web && npm install --no-audit --no-fund && npm run build) || echo "warning: web build failed; serving what is embedded" >&2
fi

mkdir -p dev/bin
CGO_ENABLED=0 go build -o dev/bin/kubemaze ./cmd/kubemaze

if [ ! -s dev/.password-hash ]; then
  printf 'kubemaze-dev\n' | dev/bin/kubemaze hash > dev/.password-hash
fi
if [ ! -s dev/.session-key ]; then
  head -c 32 /dev/urandom | base64 > dev/.session-key
fi
chmod 600 dev/.password-hash dev/.session-key

export KUBEMAZE_CONFIG="$here/config.yaml"
export KUBEMAZE_PASSWORD_HASH="$(cat dev/.password-hash)"
export KUBEMAZE_SESSION_KEY="$(cat dev/.session-key)"
export KUBEMAZE_SECURE_COOKIE=false
exec dev/bin/kubemaze serve
