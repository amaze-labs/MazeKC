# MazeKC

A self-hosted **mobile-first PWA for watching several Kubernetes clusters from
one screen**: which cluster is unwell, which pod is failing and why, every
resource the API server offers, its YAML, its events, its logs. **Read-only**,
by construction.

![MazeKC: the clusters on one screen, a cluster's pods, and a pod with its logs](docs/images/overview.png)

## What it does

- **Every cluster in one list**, worst first: nodes, pods and workloads per
  cluster at a glance, with the last known state and its age when a cluster
  cannot be reached. One unreachable cluster never breaks the others.
- **Every pod as a square** — the Clusters screen also shows as a grid, one
  square per pod coloured by its state, grouped by node, namespace or cluster:
  the overall health in one look, and a tap away from the pods behind a row.
- **Every resource, custom ones included** — drill from a cluster to a
  category, a kind and an object, for every kind the API server offers, CRDs
  and aggregated APIs too.
- **Every image, and how old it is** — the Images screen lists every image
  running, by cluster or across them, with when the release in use came out
  (green within a month, amber within two, red after), the newer releases on
  the registry, and the projects that look unmaintained. Public registries are
  read anonymously; mirrors map to their upstream.
- **An object, whole** — its state in words, facts, containers, conditions,
  owners and related objects, events, the YAML and, for a pod, the logs of
  the current and the previous run.
- **Live, not polled** — changes arrive on Kubernetes' own watch streams and
  refresh the screen you are looking at; nothing to pull down.
- **Read-only by construction** — the code calls only `list` and `watch`,
  plus `pods/log`; even one object is read with a list restricted to its name.
  There is no scale, restart, delete or exec to switch on, and the
  [`mazekc-reader`](docs/kubernetes-access.md) ClusterRole grants exactly
  that — no `get`, so no `nodes/proxy` or `pods/exec` either.
- **Secrets stay on the server** — a Secret's values are replaced by their
  size before anything leaves it; one value at a time can be revealed only if
  you turn `secrets.revealValues` on.
- **Light footprint** — one Go binary in one distroless container (about 51 MB on disk, 12 MB
  compressed) serving the API, the stream and the embedded PWA. Kubeconfigs and
  tokens never reach the browser; the only other thing the server talks to is
  the public registries of the images running, and that can be turned off.

| | |
| --- | --- |
| ![The clusters, worst first](docs/images/clusters-light.png) | ![A cluster's overview](docs/images/cluster-light.png) |
| **Clusters**, worst first | **A cluster**: what needs a look |
| ![A kind's list of pods](docs/images/pods-light.png) | ![A pod with its containers and conditions](docs/images/pod-light.png) |
| **Pods**, with their state in words | **A pod**: containers, conditions, events, YAML |
| ![Every pod as a square, grouped by node](docs/images/grid-light.png) | ![A pod's logs](docs/images/logs-light.png) |
| **The pod grid**, by node, namespace or cluster | **Logs**, current or previous run |
| ![Every image in use, oldest release first](docs/images/images-light.png) | ![The images in the dark theme](docs/images/images-dark.png) |
| **Images**, oldest release first, with what is newer | **Images**, dark |
| ![The pod grid in the dark theme](docs/images/grid-dark.png) | ![The clusters in the dark theme](docs/images/clusters-dark.png) |
| **The pod grid**, dark | **Dark theme**, following the phone |

On a wide screen the same views become three panes:

![MazeKC on a desktop: clusters, a list and the selected object side by side](docs/images/desktop-light.png)

## Quick start

You need Docker with the Compose plugin and a kubeconfig for each cluster —
[Kubernetes access](docs/kubernetes-access.md) shows how to make a read-only
one. Save this as `docker-compose.yml`:

```yaml
services:
  mazekc:
    image: ghcr.io/amaze-labs/mazekc:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:8080:8080"
    env_file: .env
    volumes:
      - ./config.yaml:/etc/mazekc/config.yaml:ro
      - ./kubeconfigs:/etc/mazekc/kubeconfigs:ro
    read_only: true
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
```

and this as `config.yaml`, one entry per cluster:

```yaml
clusters:
  - name: homelab
    kubeconfig: /etc/mazekc/kubeconfigs/homelab.yaml
```

Choose a password of at least 12 characters and get its hash — `hash` asks for
it on the terminal and prints the bcrypt hash — then generate a session key:

```bash
docker run --rm -it ghcr.io/amaze-labs/mazekc:latest hash
openssl rand -base64 32
```

Put both in `.env`. Keep the hash in single quotes: it contains `$`, which
Compose would otherwise read as a variable.

```bash
MAZEKC_PASSWORD_HASH='$2a$12$...'
MAZEKC_SESSION_KEY=...
MAZEKC_SECURE_COOKIE=false   # only while you try it on http://localhost
```

Then start it:

```bash
docker compose up -d
```

Open <http://localhost:8080> and sign in with that password. Anywhere other
than `localhost` MazeKC has to be served over HTTPS and, if it is reachable
from the internet, kept behind a VPN or an authenticating proxy: see
[Installation](docs/installation.md) and [SECURITY.md](SECURITY.md).

## Documentation

| | |
| --- | --- |
| [Installation](docs/installation.md) | Docker, Kubernetes, HTTPS and reverse proxies, upgrades, health check |
| [Configuration](docs/configuration.md) | The config file and every environment variable, with its default |
| [Kubernetes access](docs/kubernetes-access.md) | The read-only ClusterRole, a ServiceAccount token for a remote cluster, in-cluster mode |
| [Development](docs/development.md) | Running from source, tests, the dev harness, screenshots, releases |
| [Security](SECURITY.md) | Reporting a vulnerability, and the trade-offs that are deliberate |

## License

Copyright © 2026 Amaze Labs

MazeKC is free software, licensed under the **GNU Affero General Public
License v3.0 or later**; see [LICENSE](LICENSE). Third-party components and
their licences are listed in [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md).

You can run, modify and self-host it freely. The AGPL's network clause means that
if you offer a modified MazeKC to others over a network, as a hosted or managed
service, you must also offer those users the source of your modified version.
