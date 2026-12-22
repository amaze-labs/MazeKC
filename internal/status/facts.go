// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"fmt"
	"sort"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
)

// Ref points at an object, with the fields of the API's ResourceRef. Group is
// the real API group: empty for the core group.
type Ref struct {
	Group     string `json:"group"`
	Version   string `json:"version"`
	Resource  string `json:"resource"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
}

// Fact is one label/value line of the detail screen, optionally a link.
type Fact struct {
	Label string `json:"label"`
	Value string `json:"value"`
	Ref   *Ref   `json:"ref,omitempty"`
}

type builtin struct {
	group, version, resource string
	namespaced               bool
}

var builtins = map[string]builtin{
	"Pod":                   {"", "v1", "pods", true},
	"Service":               {"", "v1", "services", true},
	"ConfigMap":             {"", "v1", "configmaps", true},
	"Secret":                {"", "v1", "secrets", true},
	"ServiceAccount":        {"", "v1", "serviceaccounts", true},
	"PersistentVolumeClaim": {"", "v1", "persistentvolumeclaims", true},
	"Node":                  {"", "v1", "nodes", false},
	"Namespace":             {"", "v1", "namespaces", false},
	"PersistentVolume":      {"", "v1", "persistentvolumes", false},
	"Deployment":            {"apps", "v1", "deployments", true},
	"ReplicaSet":            {"apps", "v1", "replicasets", true},
	"StatefulSet":           {"apps", "v1", "statefulsets", true},
	"DaemonSet":             {"apps", "v1", "daemonsets", true},
	"Job":                   {"batch", "v1", "jobs", true},
	"CronJob":               {"batch", "v1", "cronjobs", true},
	"Ingress":               {"networking.k8s.io", "v1", "ingresses", true},
}

// BuiltinRef builds the Ref of a well-known built-in kind. The namespace is
// dropped for cluster-scoped kinds. ok is false for any other kind.
func BuiltinRef(kind, namespace, name string) (Ref, bool) {
	b, ok := builtins[kind]
	if !ok {
		return Ref{}, false
	}
	if !b.namespaced {
		namespace = ""
	}
	return Ref{Group: b.group, Version: b.version, Resource: b.resource, Kind: kind, Namespace: namespace, Name: name}, true
}

type factList []Fact

func (f *factList) add(label, value string) {
	if strings.TrimSpace(value) != "" {
		*f = append(*f, Fact{Label: label, Value: value})
	}
}

func (f *factList) link(label, value string, ref Ref) {
	if value != "" {
		*f = append(*f, Fact{Label: label, Value: value, Ref: &ref})
	}
}

func (f *factList) ref(label, kind, ns, name string) {
	if name == "" {
		return
	}
	if r, ok := BuiltinRef(kind, ns, name); ok {
		f.link(label, name, r)
		return
	}
	f.add(label, name)
}

// Facts computes the detail facts of obj.
func Facts(obj runtime.Object) []Fact {
	if obj == nil {
		return nil
	}
	var f factList
	obj = normalize(obj)
	switch o := obj.(type) {
	case *corev1.Pod:
		f.ref("Node", "Node", "", o.Spec.NodeName)
		f.add("Phase", string(o.Status.Phase))
		f.add("Pod IP", o.Status.PodIP)
		f.add("Host IP", o.Status.HostIP)
		f.add("QoS class", string(o.Status.QOSClass))
		f.add("Restart policy", string(o.Spec.RestartPolicy))
		f.add("Service account", o.Spec.ServiceAccountName)
	case *appsv1.Deployment:
		f.add("Replicas", fmt.Sprintf("%d desired · %d updated · %d ready · %d available",
			desiredReplicas(o.Spec.Replicas), o.Status.UpdatedReplicas, o.Status.ReadyReplicas, o.Status.AvailableReplicas))
		f.add("Strategy", string(o.Spec.Strategy.Type))
		if o.Spec.Paused {
			f.add("Paused", "yes")
		}
		if o.Spec.Selector != nil {
			f.add("Selector", selectorString(o.Spec.Selector.MatchLabels))
		}
	case *appsv1.ReplicaSet:
		f.add("Replicas", fmt.Sprintf("%d desired · %d ready", desiredReplicas(o.Spec.Replicas), o.Status.ReadyReplicas))
	case *appsv1.StatefulSet:
		f.add("Replicas", fmt.Sprintf("%d desired · %d ready · %d updated",
			desiredReplicas(o.Spec.Replicas), o.Status.ReadyReplicas, o.Status.UpdatedReplicas))
		f.ref("Service", "Service", o.Namespace, o.Spec.ServiceName)
		f.add("Update strategy", string(o.Spec.UpdateStrategy.Type))
	case *appsv1.DaemonSet:
		f.add("Nodes", fmt.Sprintf("%d desired · %d current · %d ready",
			o.Status.DesiredNumberScheduled, o.Status.CurrentNumberScheduled, o.Status.NumberReady))
		f.add("Update strategy", string(o.Spec.UpdateStrategy.Type))
	case *batchv1.Job:
		f.add("Status", fmt.Sprintf("%d active · %d succeeded · %d failed", o.Status.Active, o.Status.Succeeded, o.Status.Failed))
		if o.Spec.Completions != nil {
			f.add("Completions", fmt.Sprint(*o.Spec.Completions))
		}
		if o.Spec.Parallelism != nil {
			f.add("Parallelism", fmt.Sprint(*o.Spec.Parallelism))
		}
		if o.Spec.BackoffLimit != nil {
			f.add("Backoff limit", fmt.Sprint(*o.Spec.BackoffLimit))
		}
		if t := o.Status.StartTime; t != nil {
			f.add("Started", rfc3339(t.Time))
		}
		if t := o.Status.CompletionTime; t != nil {
			f.add("Finished", rfc3339(t.Time))
		}
	case *batchv1.CronJob:
		f.add("Schedule", o.Spec.Schedule)
		f.add("Concurrency", string(o.Spec.ConcurrencyPolicy))
		if o.Spec.Suspend != nil && *o.Spec.Suspend {
			f.add("Suspended", "yes")
		}
		if t := o.Status.LastScheduleTime; t != nil {
			f.add("Last schedule", rfc3339(t.Time))
		}
		if t := o.Status.LastSuccessfulTime; t != nil {
			f.add("Last success", rfc3339(t.Time))
		}
	case *corev1.Node:
		f.add("Roles", strings.Join(nodeRoles(o), ", "))
		f.add("Kubelet", o.Status.NodeInfo.KubeletVersion)
		f.add("OS image", o.Status.NodeInfo.OSImage)
		f.add("Kernel", o.Status.NodeInfo.KernelVersion)
		f.add("Runtime", o.Status.NodeInfo.ContainerRuntimeVersion)
		f.add("Architecture", o.Status.NodeInfo.Architecture)
		for _, a := range o.Status.Addresses {
			switch a.Type {
			case corev1.NodeInternalIP:
				f.add("Internal IP", a.Address)
			case corev1.NodeExternalIP:
				f.add("External IP", a.Address)
			}
		}
		var taints []string
		for _, t := range o.Spec.Taints {
			taints = append(taints, fmt.Sprintf("%s=%s:%s", t.Key, t.Value, t.Effect))
		}
		f.add("Taints", strings.Join(taints, ", "))
	case *corev1.Service:
		f.add("Type", string(o.Spec.Type))
		f.add("Cluster IP", o.Spec.ClusterIP)
		f.add("External IPs", strings.Join(o.Spec.ExternalIPs, ", "))
		var lb []string
		for _, i := range o.Status.LoadBalancer.Ingress {
			lb = append(lb, orDefault(i.IP, i.Hostname))
		}
		f.add("Load balancer", strings.Join(lb, ", "))
		f.add("Ports", servicePorts(o))
		f.add("Selector", selectorString(o.Spec.Selector))
		f.add("Session affinity", string(o.Spec.SessionAffinity))
	case *networkingv1.Ingress:
		if o.Spec.IngressClassName != nil {
			f.add("Class", *o.Spec.IngressClassName)
		}
		var hosts, addrs []string
		for _, r := range o.Spec.Rules {
			if r.Host != "" {
				hosts = append(hosts, r.Host)
			}
		}
		for _, i := range o.Status.LoadBalancer.Ingress {
			addrs = append(addrs, orDefault(i.IP, i.Hostname))
		}
		f.add("Hosts", strings.Join(hosts, ", "))
		f.add("Address", strings.Join(addrs, ", "))
	case *corev1.PersistentVolumeClaim:
		f.add("Phase", string(o.Status.Phase))
		if q, ok := o.Status.Capacity[corev1.ResourceStorage]; ok {
			f.add("Capacity", q.String())
		}
		f.add("Access modes", accessModes(o.Spec.AccessModes))
		if o.Spec.StorageClassName != nil {
			f.add("Storage class", *o.Spec.StorageClassName)
		}
		f.ref("Volume", "PersistentVolume", "", o.Spec.VolumeName)
	case *corev1.PersistentVolume:
		f.add("Phase", string(o.Status.Phase))
		if q, ok := o.Spec.Capacity[corev1.ResourceStorage]; ok {
			f.add("Capacity", q.String())
		}
		f.add("Access modes", accessModes(o.Spec.AccessModes))
		f.add("Reclaim policy", string(o.Spec.PersistentVolumeReclaimPolicy))
		f.add("Storage class", o.Spec.StorageClassName)
		if r := o.Spec.ClaimRef; r != nil {
			f.ref("Claim", "PersistentVolumeClaim", r.Namespace, r.Name)
		}
	case *corev1.Namespace:
		f.add("Phase", string(o.Status.Phase))
	case *corev1.ConfigMap:
		f.add("Keys", fmt.Sprint(len(o.Data)+len(o.BinaryData)))
	case *corev1.Secret:
		f.add("Type", string(o.Type))
		f.add("Keys", fmt.Sprint(len(o.Data)+len(o.StringData)))
	default:
		if gvk := obj.GetObjectKind().GroupVersionKind(); gvk.Kind != "" {
			f.add("Kind", gvk.Kind)
			f.add("API version", gvk.GroupVersion().String())
		}
	}
	if acc, err := meta.Accessor(obj); err == nil {
		for _, o := range acc.GetOwnerReferences() {
			if o.Controller != nil && *o.Controller {
				value := o.Kind + "/" + o.Name
				if r, ok := BuiltinRef(o.Kind, acc.GetNamespace(), o.Name); ok {
					f.link("Controlled by", value, r)
				} else {
					f.add("Controlled by", value)
				}
				break
			}
		}
	}
	return f
}

func accessModes(m []corev1.PersistentVolumeAccessMode) string {
	var s []string
	for _, a := range m {
		s = append(s, string(a))
	}
	return strings.Join(s, ", ")
}

func selectorString(m map[string]string) string {
	var s []string
	for k, v := range m {
		s = append(s, k+"="+v)
	}
	sort.Strings(s)
	return strings.Join(s, ", ")
}

// Condition is one entry of status.conditions. Good tells whether it is the
// healthy value for its type (True for most, False for pressures and failures).
type Condition struct {
	Type    string `json:"type"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
	Good    bool   `json:"good"`
}

// Conditions lists status.conditions of any object, typed or not.
func Conditions(obj runtime.Object) []Condition {
	switch normalize(obj).(type) {
	case nil, *corev1.Secret, *corev1.ConfigMap:
		return nil
	}
	st, _ := content(obj)["status"].(map[string]any)
	var out []Condition
	for _, c := range conditionMaps(st) {
		cond := Condition{Type: str(c["type"]), Status: str(c["status"]), Reason: str(c["reason"]), Message: str(c["message"])}
		switch {
		case neutralCondition(cond.Type):
			cond.Good = cond.Status == "True" || cond.Status == "False"
		case negativeCondition(cond.Type):
			cond.Good = cond.Status == "False"
		default:
			cond.Good = cond.Status == "True"
		}
		out = append(out, cond)
	}
	return out
}

// negativeCondition reports condition types where False is the healthy value.
func negativeCondition(t string) bool {
	switch t {
	case "NetworkUnavailable", "Failed", "FailureTarget", "Stalled", "Degraded",
		"DisruptionTarget", "PodResizePending", // Pod
		"ScalingLimited",                                            // HorizontalPodAutoscaler
		"NamespaceContentRemaining", "NamespaceFinalizersRemaining", // Namespace, while it is deleted
		"NonStructuralSchema", "Terminating": // CustomResourceDefinition
		return true
	}
	// ReplicaFailure, NamespaceDeletionContentFailure and the like; DiskPressure and the like.
	return strings.HasSuffix(t, "Failure") || strings.HasSuffix(t, "Pressure")
}

// neutralCondition reports condition types that say what an object is doing,
// not how it fares: a Job somebody suspended, a certificate being renewed.
func neutralCondition(t string) bool {
	switch t {
	case "Suspended", "Issuing", "PodResizeInProgress", "Resizing", "FileSystemResizePending":
		return true
	}
	return false
}
