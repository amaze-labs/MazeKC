# KubeMaze documentation

New here? The [project README](../README.md) shows what KubeMaze looks like and
gets it running. These guides cover the rest.

## Guides

| Guide | For | Covers |
| --- | --- | --- |
| [Installation](installation.md) | whoever runs it | Docker Compose, Kubernetes, HTTPS and reverse proxies, upgrades, health check and logs, installing as an app |
| [Configuration](configuration.md) | whoever runs it | The config file, every key and environment variable, changing the password |
| [Kubernetes access](kubernetes-access.md) | cluster admins | The read-only ClusterRole, a ServiceAccount token for a remote cluster, in-cluster mode, what less access looks like |
| [Development](development.md) | contributors | Running from source, tests, the dev harness, screenshots, project layout, releases |

See also [SECURITY.md](../SECURITY.md) (reporting, and the trade-offs that are
deliberate) and [THIRD-PARTY-NOTICES.md](../THIRD-PARTY-NOTICES.md).

## Common tasks

- [Create a read-only kubeconfig for a remote cluster](kubernetes-access.md#a-remote-cluster-serviceaccount-and-token)
- [Run KubeMaze inside the cluster it watches](installation.md#kubernetes)
- [Put KubeMaze behind a reverse proxy with HTTPS](installation.md#https-and-reverse-proxies)
- [Add a cluster](configuration.md#changing-the-configuration)
- [Change the password](configuration.md#changing-the-password)
- [Upgrade to a new release](installation.md#upgrading)

## What KubeMaze deliberately does not do

No scale, restart, delete, edit, exec or port-forward: the code makes no call
that changes a cluster, and the reader ClusterRole could not allow one. No
push notifications, no metrics history (only the instantaneous value from
metrics-server), no multi-user support or roles, no Helm or ArgoCD views.
