#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Stop and delete the dev clusters (containers, volumes, generated kubeconfigs).
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
cd "$here"
docker compose down -v
rm -rf out kubeconfig-*.yaml ../config.yaml
