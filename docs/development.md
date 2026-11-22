# Development

KubeMaze is a Go backend (`cmd/`, `internal/`) and a React + Vite PWA (`web/`).
The PWA build is embedded into the binary from `internal/web/dist`, so a
release is one binary in one image.

- [Running from source](#running-from-source)
- [Tests and checks](#tests-and-checks)
- [The dev harness](#the-dev-harness)
- [Screenshots](#screenshots)
- [Project layout](#project-layout)
- [Commits and releases](#commits-and-releases)

## Running from source

Requirements: Go (the version in `go.mod`) and Node.js.

```bash
# Backend — terminal 1
export KUBEMAZE_CONFIG=$PWD/config.yaml
export KUBEMAZE_PASSWORD_HASH="$(go run ./cmd/kubemaze hash)"
export KUBEMAZE_SESSION_KEY="$(openssl rand -base64 32)"
export KUBEMAZE_SECURE_COOKIE=false     # http://localhost
go run ./cmd/kubemaze

# Frontend — terminal 2
cd web && npm install && npm run dev    # Vite on 5173, proxying /api to :8080
```

`npm run build` writes the PWA to `internal/web/dist`, which the next
`go build` embeds. `go run ./cmd/kubemaze check` validates a config and exits.

## Tests and checks

```bash
go vet ./... && go test -race ./...     # backend
cd web && npm run lint                  # oxlint
cd web && npm test                      # frontend unit tests (Vitest)
cd web && npm run build                 # typecheck and build
```

CI (`.github/workflows/verify.yml`) runs the same, plus `gofmt -l .`, the
version-script test and a build-and-smoke-test of the image.

## The dev harness

`dev/k3s/up.sh` starts two disposable k3s clusters in Docker (`homelab` with
metrics-server, `edge-pi` without), applies **invented** seed workloads from
`dev/k3s/seed/` — healthy and failing pods, a crash-looping one, Jobs, a CRD
with a custom resource, Secrets with made-up values — writes the kubeconfigs
and a `dev/config.yaml` that also lists a third, unreachable cluster
(`staging`). `dev/k3s/down.sh` removes everything.

```bash
dev/k3s/up.sh
dev/run.sh          # builds the PWA and the binary, serves on 127.0.0.1:8080
                    # password: kubemaze-dev
```

Never point the harness, or a screenshot, at a real cluster.

## Screenshots

`docs/images/` are the README's pictures. They come from the harness, from the
seed workloads, never from a real installation, and carry the version `dev`:

```bash
dev/k3s/up.sh && dev/run.sh      # in another terminal
cd web && npm run readme-shots   # writes ../docs/images/*.png
```

`npm run shoot` takes a broader set (every screen, both sizes and themes, plus
the login) into `dev/shots/`, which is git-ignored, and fails on any console
error, which is how a CSP violation shows up. Renaming or dropping a seeded
object means retaking the screenshots that show it.

## Project layout

```
cmd/kubemaze/      the binary: serve, hash, check, version
internal/auth/     password, signed sessions, login limiting
internal/cluster/  per-cluster connection, informers, health, metrics, change bus
internal/status/   object -> state, list columns, detail facts (pure functions)
internal/api/      the JSON handlers, the SSE stream, secret redaction, logs
internal/config/   the config file
internal/server/   the route table, security headers
internal/web/      the embedded PWA
web/               the PWA source (React, Vite, Tailwind)
dev/               the k3s harness and its invented workloads
deploy/k8s/        example manifests
docker/            Dockerfile and a compose file that builds from source
```

## Commits and releases

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/),
and the type decides the next version, **commit by commit**: every `feat:`
raises the minor number, every `type!:` the major one, anything else
(`fix:`, `docs:`, `chore:`, …) the patch.

Once the repository is public, **every push to `main` is a release**
(`.github/workflows/release.yml`, the same pipeline as MazeCD's): verify runs
first, the version is computed from the commits since the last tag, and the
image is published to GHCR under that version and `latest`:

```
ghcr.io/amaze-labs/kubemaze:X.Y.Z
ghcr.io/amaze-labs/kubemaze:latest
```

for `linux/amd64` and `linux/arm64`, cross-compiled in one build. An image
whose files didn't change since the previous release is retagged rather than
rebuilt. The git tag (`1.2.3`, no `v`) is pushed last, once the image is out,
followed by a GitHub Release listing the commits.
