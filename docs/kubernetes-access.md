# Kubernetes access

KubeMaze only reads. It calls `get`, `list` and `watch` on resources and `get`
on the `pods/log` subresource, and nothing else — there is no code path that
creates, changes, deletes, executes or forwards. This page shows the matching
role, how to give KubeMaze a credential on a remote cluster, and what it looks
like when the credential can read less.

- [The kubemaze-reader ClusterRole](#the-kubemaze-reader-clusterrole)
- [A remote cluster: ServiceAccount and token](#a-remote-cluster-serviceaccount-and-token)
- [In-cluster mode](#in-cluster-mode)
- [Less access](#less-access)
- [What the wildcard grants beyond KubeMaze's needs](#what-the-wildcard-grants-beyond-kubemazes-needs)
- [Secrets](#secrets)

## The kubemaze-reader ClusterRole

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: kubemaze-reader
rules:
  - apiGroups: ["*"]
    resources: ["*"]
    verbs: ["get", "list", "watch"]
  - apiGroups: [""]
    resources: ["pods/log"]
    verbs: ["get"]
```

This is `deploy/k8s/clusterrole.yaml`. The wildcard is what lets KubeMaze show
every kind the API server offers, custom resources included, without being
told about them; it covers nodes, namespaces, workloads, events, the
`metrics.k8s.io` usage figures when metrics-server is installed, and Secrets
(see [What the wildcard grants](#what-the-wildcard-grants-beyond-kubemazes-needs)). Discovery (`/api`, `/apis`) and `/version` are open
to any authenticated identity by default and need no rule.

## A remote cluster: ServiceAccount and token

KubeMaze runs somewhere else and watches a cluster through a kubeconfig. Make
the credential as a ServiceAccount with a long-lived token, on the cluster to
be watched (example names: namespace `kubemaze`, cluster `homelab`, API server
`https://203.0.113.10:6443`):

```bash
kubectl create namespace kubemaze
kubectl -n kubemaze create serviceaccount kubemaze
kubectl apply -f https://raw.githubusercontent.com/amaze-labs/KubeMaze/main/deploy/k8s/clusterrole.yaml
kubectl create clusterrolebinding kubemaze-reader \
  --clusterrole=kubemaze-reader --serviceaccount=kubemaze:kubemaze
```

(or `kubectl apply -f deploy/k8s/clusterrole.yaml` from a checkout.) Since
Kubernetes 1.24 a ServiceAccount has no token Secret of its own; ask for one,
tied to the ServiceAccount, and it does not expire until you delete it:

```bash
kubectl apply -f - <<'EOF'
apiVersion: v1
kind: Secret
metadata:
  name: kubemaze-token
  namespace: kubemaze
  annotations:
    kubernetes.io/service-account.name: kubemaze
type: kubernetes.io/service-account-token
EOF
```

Build the kubeconfig from it. Use the address KubeMaze will reach the API
server on, and the cluster's CA certificate (the token Secret carries it as
`ca.crt`):

```bash
SERVER=https://203.0.113.10:6443
TOKEN=$(kubectl -n kubemaze get secret kubemaze-token -o jsonpath='{.data.token}' | base64 -d)
kubectl -n kubemaze get secret kubemaze-token -o jsonpath='{.data.ca\.crt}' | base64 -d > homelab-ca.crt

kubectl config set-cluster homelab --server="$SERVER" \
  --certificate-authority=homelab-ca.crt --embed-certs=true --kubeconfig=homelab.yaml
kubectl config set-credentials kubemaze --token="$TOKEN" --kubeconfig=homelab.yaml
kubectl config set-context homelab --cluster=homelab --user=kubemaze --kubeconfig=homelab.yaml
kubectl config use-context homelab --kubeconfig=homelab.yaml
rm homelab-ca.crt
```

Check what the credential may do before handing the file over:

```bash
kubectl --kubeconfig=homelab.yaml auth can-i list pods --all-namespaces      # yes
kubectl --kubeconfig=homelab.yaml auth can-i get pods/log -n default         # yes
kubectl --kubeconfig=homelab.yaml auth can-i delete pods -n default          # no
```

Mount `homelab.yaml` read-only into the container and reference it:

```yaml
clusters:
  - name: homelab
    kubeconfig: /etc/kubemaze/kubeconfigs/homelab.yaml
```

The kubeconfig holds a bearer token: treat it like a password, keep it out of
version control, and give it `chmod 600`. To revoke it, delete the
`kubemaze-token` Secret (or the ServiceAccount). If the API server's
certificate does not name the address you use, the connection fails; use an
address it does name rather than turning verification off. Kubeconfigs that
rely on an exec plugin (cloud CLIs) cannot be used — the image has no such
binary — which is the reason for the token above.

## In-cluster mode

When KubeMaze runs as a pod in the cluster it watches, it needs no kubeconfig:

```yaml
clusters:
  - name: here
    inCluster: true
```

It then uses the pod's ServiceAccount, so that ServiceAccount must be bound to
`kubemaze-reader`. `deploy/k8s/` does exactly this (ServiceAccount
`kubemaze` in namespace `kubemaze`, ClusterRole, ClusterRoleBinding,
Deployment); see [Installation](installation.md#kubernetes). The same instance
can watch other clusters too, with `kubeconfig` entries next to it.

## Less access

KubeMaze does not need the wildcard to start. A kind the credential may not
read is shown as **No access to <kind>** where its list would be, its counts
are left blank rather than shown as zero, and everything else keeps working;
the refusal is logged once, with the resource name, and the kind is asked
again after a back-off in case the role has changed. A credential that can
read only some kinds gives a smaller but working view.

The aggregated screens (Clusters, Attention, Search) are built from the
triage set — nodes, namespaces, pods, events, Deployments, StatefulSets,
DaemonSets, Jobs and CronJobs — so give at least `list` and `watch` on those,
cluster-wide, for them to be complete. Without `get` on `pods/log`, only a
pod's Logs tab is affected. Without metrics-server, or without access to
`metrics.k8s.io`, usage figures are simply absent.

## What the wildcard grants beyond KubeMaze's needs

`resources: ["*"]` is every resource **and every subresource**, so the token
can `get` Secrets and also subresources such as `nodes/proxy`, `pods/proxy`
and `pods/exec`. KubeMaze never calls any of them (it has no code path for
it), but the token inside a kubeconfig is only as read-only as its role:
anyone who steals the kubeconfig gets what the role says, not what KubeMaze
does. `nodes/proxy` in particular reaches the kubelet API, which on many
clusters can run commands in pods. If the cluster is one where that matters,
use the explicit form below instead of the wildcard.

## Secrets

KubeMaze itself replaces every Secret value with its size before it answers,
drops the `last-applied-configuration` annotation (which holds the data) and
can reveal one value at a time only when `secrets.revealValues` is `true`.
The wildcard role, however, lets the credential read the values directly with
`kubectl`. To keep Secrets, and the subresources above, out of reach of the
ServiceAccount token, replace the wildcard with the kinds you want visible —
the triage set plus whatever you care about:

```yaml
rules:
  - apiGroups: [""]
    resources: ["nodes", "namespaces", "pods", "events", "services", "endpoints",
                "configmaps", "persistentvolumes", "persistentvolumeclaims"]
    verbs: ["get", "list", "watch"]
  - apiGroups: ["apps", "batch", "networking.k8s.io"]
    resources: ["*"]
    verbs: ["get", "list", "watch"]
  - apiGroups: ["metrics.k8s.io"]
    resources: ["nodes", "pods"]
    verbs: ["get", "list"]
  - apiGroups: [""]
    resources: ["pods/log"]
    verbs: ["get"]
```

(`apps`, `batch` and `networking.k8s.io` have no subresource that executes
anything; their `*` is limited to status and scale.) Secrets then appear as
**No access**, like any other kind left out, and custom resources need their
own rule each.
