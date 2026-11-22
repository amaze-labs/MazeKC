# Kubernetes access

KubeMaze only reads. It calls `list` and `watch` on resources and `get` on
the `pods/log` subresource, and nothing else — there is no code path that
creates, changes, deletes, executes or forwards. Even a single object is read
with a `list` restricted to its name, so the credential never needs `get` on
anything but logs. This page shows the matching
role, how to give KubeMaze a credential on a remote cluster, and what it looks
like when the credential can read less.

- [The kubemaze-reader ClusterRole](#the-kubemaze-reader-clusterrole)
- [A remote cluster: ServiceAccount and token](#a-remote-cluster-serviceaccount-and-token)
- [In-cluster mode](#in-cluster-mode)
- [Less access](#less-access)
- [Why the role has no get](#why-the-role-has-no-get)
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
    verbs: ["list", "watch"]
  - apiGroups: [""]
    resources: ["pods/log"]
    verbs: ["get"]
```

This is `deploy/k8s/clusterrole.yaml`. The wildcard is what lets KubeMaze show
every kind the API server offers, custom resources included, without being
told about them; it covers nodes, namespaces, workloads, events, the
`metrics.k8s.io` usage figures when metrics-server is installed, and Secrets
(see [Secrets](#secrets)). It grants only `list` and `watch`
([why no `get`](#why-the-role-has-no-get)), plus `get` on `pods/log` for the
Logs tab. Discovery (`/api`, `/apis`) and `/version` are open to any
authenticated identity by default (the built-in `system:discovery` and
`system:public-info-viewer` roles) and need no rule.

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
kubectl --kubeconfig=homelab.yaml auth can-i get pods --subresource=log -n default     # yes
kubectl --kubeconfig=homelab.yaml auth can-i get pods -n default                       # no
kubectl --kubeconfig=homelab.yaml auth can-i get nodes --subresource=proxy             # no
kubectl --kubeconfig=homelab.yaml auth can-i create pods --subresource=exec -n default # no
kubectl --kubeconfig=homelab.yaml auth can-i delete pods -n default                    # no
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

## Why the role has no get

`resources: ["*"]` is every resource **and every subresource**. With `get` on
it, a token could also `get` `nodes/proxy`, `pods/proxy` and `pods/exec`;
`nodes/proxy` in particular reaches the kubelet API, which on many clusters can
run commands in pods. A kubeconfig is only as read-only as its role: whoever
steals it gets what the role says, not what KubeMaze does.

KubeMaze therefore never sends a `get` for an object. Lists, the cluster
overview and the aggregated screens come from watch caches (`list` and
`watch`); an object's detail, the owner walk (Pod → ReplicaSet → Deployment),
the reveal endpoint and a pod's usage figures read the object with a `list`
restricted to its name (`fieldSelector=metadata.name=<name>`, in its
namespace), and keep a watch cache of the kind while it is being looked at.
`list` and `watch` reach no subresource that proxies or executes: the API
server checks those as `get` or `create` on the subresource. The only `get`
left is on `pods/log`, which the Logs tab needs and which reads, nothing more.

## Secrets

KubeMaze itself replaces every Secret value with its size before it answers,
drops the `last-applied-configuration` annotation (which holds the data) and
can reveal one value at a time only when `secrets.revealValues` is `true`.
The default role still grants `list` on Secrets, though, and a list carries
the values: the credential can read them directly with
`kubectl get secrets -o yaml`. This is deliberate, so that KubeMaze can show
Secrets' keys and sizes out of the box. To keep Secrets out of reach of the
ServiceAccount token, replace the wildcard with the kinds you want visible —
the triage set plus whatever you care about:

```yaml
rules:
  - apiGroups: [""]
    resources: ["nodes", "namespaces", "pods", "events", "services", "endpoints",
                "configmaps", "persistentvolumes", "persistentvolumeclaims"]
    verbs: ["list", "watch"]
  - apiGroups: ["apps", "batch", "networking.k8s.io"]
    resources: ["*"]
    verbs: ["list", "watch"]
  - apiGroups: ["metrics.k8s.io"]
    resources: ["nodes", "pods"]
    verbs: ["list"]
  - apiGroups: [""]
    resources: ["pods/log"]
    verbs: ["get"]
```

Secrets then appear as
**No access**, like any other kind left out, and custom resources need their
own rule each.
