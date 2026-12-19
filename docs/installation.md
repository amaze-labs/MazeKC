# Installation

MazeKC ships as one Docker image: a single Go binary that serves the API, the
live stream and the embedded PWA on port 8080. It reads its clusters from a
mounted YAML file and its secrets from environment variables; both are
described in [Configuration](configuration.md). It keeps no state of its own —
no database, no volume to back up.

- [How it works](#how-it-works)
- [Docker Compose](#docker-compose)
- [Kubernetes](#kubernetes)
- [HTTPS and reverse proxies](#https-and-reverse-proxies)
- [Upgrading](#upgrading)
- [Health check and logs](#health-check-and-logs)
- [Installing as an app](#installing-as-an-app)

## How it works

The browser only ever talks to MazeKC. MazeKC holds a connection to each
cluster's API server with that cluster's own credentials, so kubeconfigs,
tokens and client certificates never reach the device and the API servers need
no CORS configuration. Per cluster it keeps nodes, namespaces, pods, events and
the workload kinds in memory, always current through watch streams; any other
kind is listed and followed only while someone is looking at it, and dropped
after five idle minutes.

## Docker Compose

Requirements: Docker with the Compose plugin. The image is built for
`linux/amd64` and `linux/arm64`, runs as a non-root user and needs no writable
filesystem.

1. Make a read-only kubeconfig for each cluster —
   [Kubernetes access](kubernetes-access.md).
2. Write `config.yaml` with your clusters —
   [Configuration](configuration.md#the-config-file).
3. Generate the password hash. `mazekc hash` prompts for the password on the
   terminal (at least 12 characters) and prints a bcrypt hash, so the password
   never lands in your shell history:

   ```bash
   docker run --rm -it ghcr.io/amaze-labs/mazekc:latest hash
   ```

4. Put the secrets in `.env` next to `docker-compose.yml`:

   ```bash
   MAZEKC_PASSWORD_HASH='$2a$12$...'
   MAZEKC_SESSION_KEY=...
   ```

   The hash goes in single quotes, because it contains `$`, which Compose would
   otherwise read as a variable. The session key is `openssl rand -base64 32`.

5. Start it with the `docker-compose.yml` from the [README](../README.md#quick-start):

   ```bash
   docker compose up -d
   ```

The container runs as user `65532`: the mounted kubeconfigs must be readable
by it (`chmod 644`, or `chown 65532`), or `serve` stops with `permission
denied` naming the file.

Kubeconfigs that authenticate with an **exec plugin** (`aws eks get-token`,
`gke-gcloud-auth-plugin`, `kubelogin`…) cannot work: the image is distroless
and has no such binary. Use a ServiceAccount token instead —
[Kubernetes access](kubernetes-access.md#a-remote-cluster-serviceaccount-and-token).

### Building from source

`docker/compose.yaml` builds the image from this repository instead of pulling
it, reading the secrets from your shell, `config.yaml` and the `kubeconfigs/`
directory from the repository root:

```bash
export MAZEKC_PASSWORD_HASH="$(go run ./cmd/mazekc hash)"
export MAZEKC_SESSION_KEY="$(openssl rand -base64 32)"
export MAZEKC_SECURE_COOKIE=false   # http://localhost only
export VERSION=dev                  # optional: the version the binary reports
cd docker && docker compose up --build
```

## Kubernetes

The manifests in [`deploy/k8s/`](../deploy/k8s/) run MazeKC inside a cluster
and let it watch that cluster (`inCluster: true`) through a ServiceAccount
bound to the read-only `mazekc-reader` ClusterRole: a namespace, the
ServiceAccount, the ClusterRole and its binding, a ConfigMap holding
`config.yaml`, a Deployment (non-root, read-only root filesystem, all
capabilities dropped, probes on `/healthz`) and a Service.

First get the password's hash. With `-t` the container has a terminal, so
`hash` asks for the password without echoing it:

```bash
docker run --rm -it ghcr.io/amaze-labs/mazekc:latest hash
```

Then create the Secret, pasting the hash between single quotes (its `$`
signs must not be expanded by the shell), and apply the manifests:

```bash
kubectl apply -f deploy/k8s/namespace.yaml
kubectl -n mazekc create secret generic mazekc \
  --from-literal=MAZEKC_PASSWORD_HASH='$2a$12$...paste the hash here...' \
  --from-literal=MAZEKC_SESSION_KEY="$(openssl rand -base64 32)"
kubectl apply -f deploy/k8s/
```

(`deploy/k8s/secret.yaml.example` is the same Secret as a template, if you
prefer to keep it in a file.) The server refuses to start if the value is not
a well-formed bcrypt hash. Then reach it with
`kubectl -n mazekc port-forward svc/mazekc 8080:80` and open
<http://localhost:8080> — add `MAZEKC_SECURE_COOKIE: "false"` to the Secret
for that, or put an Ingress with TLS in front of the Service and leave it off.

To watch other clusters from the same pod, add `kubeconfig` entries to the
ConfigMap and mount the kubeconfigs from a Secret at
`/etc/mazekc/kubeconfigs`; each cluster is independent.

The configuration is read once at start-up, so a changed ConfigMap or Secret
needs a restart of the pod (`kubectl -n mazekc rollout restart deployment
mazekc`). Keep `MAZEKC_SESSION_KEY` stable across restarts, or every phone
is signed out.

## HTTPS and reverse proxies

The session cookie is `Secure` and the service worker requires a secure
context. `http://localhost` counts as secure for the service worker, but the
cookie is not sent over plain http by every browser: set
`MAZEKC_SECURE_COOKIE=false` for local trials, and only then. Anywhere else,
put MazeKC behind TLS — an ingress, Traefik, Caddy, nginx. Pod logs and the
live stream are long-lived responses: the proxy must not buffer them or cut
them after a short timeout (for nginx, `proxy_buffering off` and a long
`proxy_read_timeout`).

MazeKC shows the state of your clusters and, with the reader role, the
metadata of everything in them. **Do not publish it on the internet bare**:
keep it on a private network, behind a VPN, or behind a proxy that
authenticates first. Login is rate limited per connecting address and paced
account-wide — see [SECURITY.md](../SECURITY.md) for what that means for a
password-guessing attack — and the limiter keys on the address MazeKC sees,
so a proxy that hides client addresses puts every client in one bucket.

## Upgrading

```bash
docker compose pull
docker compose up -d
```

Pin a release (`ghcr.io/amaze-labs/mazekc:X.Y.Z`) instead of `latest` to
choose when to upgrade. Versions follow the commits: a feature bumps the minor
number, a fix the patch, a breaking change the major one.

Every image built after 0.9.5 carries a signed build provenance attestation,
which proves it was built by this repository's release workflow from the
commit it names. A release that changes nothing in the image (documentation,
CI) reuses the previous one and is not attested again: check the release
that built it. To check one with the GitHub CLI:

```bash
gh attestation verify oci://ghcr.io/amaze-labs/mazekc:X.Y.Z --owner amaze-labs
```

**The PWA updates itself.** A phone that has MazeKC open picks up the new
build the next time it opens or returns to the foreground. Sessions live in
the signed cookie, so they survive an upgrade as long as the session key and
the password stay the same.

## Health check and logs

- `GET /healthz` answers `200` without a session — the probe to point a load
  balancer or Kubernetes at. There is no `HEALTHCHECK` in the image (it is
  distroless: no shell, no curl), so probe from outside.
- `GET /api/version` answers `{"version":"X.Y.Z"}` without a session.
- Logs go to the container's output, one line per record. Start-up prints the
  version, the listen address and the cluster names; a cluster that cannot be
  reached, or a kind the credentials may not read, is logged with the
  cluster's name.

## Installing as an app

MazeKC is a PWA: on iOS, *Share → Add to Home Screen*; on Android, *Install
app* from the browser menu. It opens full screen and follows the phone's light
or dark theme.
