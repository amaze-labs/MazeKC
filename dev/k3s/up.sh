#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
# Start the two dev clusters, write kubeconfigs + dev/config.yaml, apply seeds.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
dev="$(dirname "$here")"
cd "$here"

declare -A PORT=([homelab]=16443 [edge-pi]=26443)
declare -A COLOR=([homelab]="#7b61ff" [edge-pi]="#2fb7a0" [staging]="#e8a33d")

mkdir -p out/homelab out/edge-pi
# k3s writes an admin kubeconfig readable by all (the containers run as
# root, this script does not): keep other local users out of the directory.
chmod 700 out
docker compose up -d

for c in homelab edge-pi; do
  echo "waiting for $c kubeconfig..."
  for _ in $(seq 1 120); do [ -s "out/$c/kubeconfig.yaml" ] && break; sleep 1; done
  [ -s "out/$c/kubeconfig.yaml" ] || { echo "no kubeconfig for $c" >&2; exit 1; }
  kc="$here/kubeconfig-$c.yaml"
  sed -e "s#server: https://.*#server: https://127.0.0.1:${PORT[$c]}#" \
      -e "s#name: default#name: $c#g" \
      -e "s#cluster: default#cluster: $c#" \
      -e "s#user: default#user: $c#" \
      -e "s#current-context: default#current-context: $c#" \
      "out/$c/kubeconfig.yaml" > "$kc"
  chmod 600 "$kc"
done

cat > kubeconfig-staging.yaml <<'E2'
apiVersion: v1
kind: Config
clusters:
  - name: staging
    cluster:
      server: https://127.0.0.1:36443
      insecure-skip-tls-verify: true
users:
  - name: staging
    user:
      token: dummy-token-not-real
contexts:
  - name: staging
    context: {cluster: staging, user: staging}
current-context: staging
E2
chmod 600 kubeconfig-staging.yaml

cat > "$dev/config.yaml" <<E2
listen: "127.0.0.1:8080"
clusters:
  - name: homelab
    kubeconfig: $here/kubeconfig-homelab.yaml
    color: "${COLOR[homelab]}"
  - name: edge-pi
    kubeconfig: $here/kubeconfig-edge-pi.yaml
    color: "${COLOR[edge-pi]}"
  - name: staging
    kubeconfig: $here/kubeconfig-staging.yaml
    color: "${COLOR[staging]}"
secrets:
  revealValues: false
E2

for c in homelab edge-pi; do
  k=(kubectl --kubeconfig "$here/kubeconfig-$c.yaml")
  echo "waiting for $c node Ready..."
  for _ in $(seq 1 120); do
    "${k[@]}" get nodes 2>/dev/null | grep -q ' Ready' && break; sleep 2
  done
  "${k[@]}" wait --for=condition=Ready node --all --timeout=120s
  # Seeds apply in name order (namespaces/CRDs first). Plain `kubectl apply`,
  # so every object, the Secret included, carries last-applied-configuration.
  for f in seed/$c/*.yaml; do
    for _ in 1 2 3 4 5 6; do
      "${k[@]}" apply -f "$f" >/dev/null && break
      sleep 3
    done
    "${k[@]}" apply -f "$f" >/dev/null
  done
  if [ "$c" = homelab ]; then
    # status is a subresource: apply can't set it, so patch it.
    "${k[@]}" -n apps patch widget sprocket --subresource=status --type=merge \
      -p '{"status":{"conditions":[{"type":"Ready","status":"True","reason":"Assembled","message":"sprocket is assembled","lastTransitionTime":"2026-01-01T00:00:00Z"}]}}' >/dev/null
    "${k[@]}" -n apps patch widget cog --subresource=status --type=merge \
      -p '{"status":{"conditions":[{"type":"Ready","status":"False","reason":"MissingTeeth","message":"cog has no teeth","lastTransitionTime":"2026-01-01T00:00:00Z"}]}}' >/dev/null
  fi
  echo "$c seeded"
done
echo "done. Run dev/run.sh"
