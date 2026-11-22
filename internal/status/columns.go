// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Column is one list column; its ID is the key of Cells.
type Column struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

var ageColumn = Column{"age", "Age"}

var columnsByKind = map[schema.GroupKind][]Column{
	{Kind: "Pod"}:                                 {{"ready", "Ready"}, {"restarts", "Restarts"}, {"node", "Node"}},
	{Group: "apps", Kind: "Deployment"}:           {{"ready", "Ready"}, {"image", "Image"}},
	{Group: "apps", Kind: "StatefulSet"}:          {{"ready", "Ready"}},
	{Group: "apps", Kind: "DaemonSet"}:            {{"ready", "Ready"}},
	{Group: "batch", Kind: "Job"}:                 {{"completions", "Completions"}, {"duration", "Duration"}},
	{Group: "batch", Kind: "CronJob"}:             {{"schedule", "Schedule"}, {"lastRun", "Last run"}},
	{Kind: "Service"}:                             {{"type", "Type"}, {"clusterIP", "Cluster IP"}, {"ports", "Ports"}},
	{Group: "networking.k8s.io", Kind: "Ingress"}: {{"hosts", "Hosts"}, {"class", "Class"}},
	{Kind: "PersistentVolumeClaim"}:               {{"capacity", "Capacity"}, {"class", "Class"}, {"volume", "Volume"}},
	{Kind: "PersistentVolume"}:                    {{"capacity", "Capacity"}, {"claim", "Claim"}},
	{Kind: "Node"}:                                {{"roles", "Roles"}, {"version", "Version"}},
	{Kind: "ConfigMap"}:                           {{"keys", "Keys"}},
	{Kind: "Secret"}:                              {{"keys", "Keys"}},
}

// Columns returns the list columns of a kind. The age column is always last.
func Columns(gk schema.GroupKind) []Column {
	cols := append([]Column(nil), columnsByKind[gk]...)
	return append(cols, ageColumn)
}

// Age formats the time between t and now compactly: 45s, 41m, 12h, 27d, 2y.
// A zero t is a dash.
func Age(t, now time.Time) string {
	if t.IsZero() {
		return "—"
	}
	d := now.Sub(t)
	switch {
	case d < time.Second:
		return "0s"
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	days := int(d / (24 * time.Hour))
	if days < 365 {
		return fmt.Sprintf("%dd", days)
	}
	return fmt.Sprintf("%dy", days/365)
}

// Cells computes the list cells of obj, keyed by column ID.
func Cells(obj runtime.Object, now time.Time) map[string]string {
	cells := map[string]string{}
	if acc, err := meta.Accessor(obj); err == nil {
		cells["age"] = Age(acc.GetCreationTimestamp().Time, now)
	} else {
		cells["age"] = "—"
	}
	switch o := normalize(obj).(type) {
	case *corev1.Pod:
		total := len(o.Spec.Containers)
		if total == 0 {
			total = len(o.Status.ContainerStatuses)
		}
		ready := 0
		for i := range o.Status.ContainerStatuses {
			if o.Status.ContainerStatuses[i].Ready {
				ready++
			}
		}
		cells["ready"] = fmt.Sprintf("%d/%d", ready, total)
		cells["restarts"] = strconv.Itoa(int(podRestarts(o)))
		cells["node"] = dash(o.Spec.NodeName)
	case *appsv1.Deployment:
		cells["ready"] = fmt.Sprintf("%d/%d", o.Status.ReadyReplicas, desiredReplicas(o.Spec.Replicas))
		cells["image"] = dash(imageSummary(o.Spec.Template.Spec.Containers))
	case *appsv1.StatefulSet:
		cells["ready"] = fmt.Sprintf("%d/%d", o.Status.ReadyReplicas, desiredReplicas(o.Spec.Replicas))
	case *appsv1.DaemonSet:
		cells["ready"] = fmt.Sprintf("%d/%d", o.Status.NumberReady, o.Status.DesiredNumberScheduled)
	case *batchv1.Job:
		want := int32(1)
		if o.Spec.Completions != nil {
			want = *o.Spec.Completions
		}
		cells["completions"] = fmt.Sprintf("%d/%d", o.Status.Succeeded, want)
		cells["duration"] = "—"
		if s := o.Status.StartTime; s != nil {
			end := now
			if c := o.Status.CompletionTime; c != nil {
				end = c.Time
			}
			cells["duration"] = Age(s.Time, end)
		}
	case *batchv1.CronJob:
		cells["schedule"] = dash(o.Spec.Schedule)
		cells["lastRun"] = "—"
		if l := o.Status.LastScheduleTime; l != nil {
			cells["lastRun"] = Age(l.Time, now)
		}
	case *corev1.Service:
		cells["type"] = string(o.Spec.Type)
		cells["clusterIP"] = dash(o.Spec.ClusterIP)
		cells["ports"] = dash(servicePorts(o))
	case *networkingv1.Ingress:
		var hosts []string
		for _, r := range o.Spec.Rules {
			if r.Host != "" {
				hosts = append(hosts, r.Host)
			}
		}
		cells["hosts"] = dash(strings.Join(hosts, ","))
		class := o.Annotations["kubernetes.io/ingress.class"]
		if o.Spec.IngressClassName != nil {
			class = *o.Spec.IngressClassName
		}
		cells["class"] = dash(class)
	case *corev1.PersistentVolumeClaim:
		q := o.Status.Capacity[corev1.ResourceStorage]
		if q.IsZero() {
			q = o.Spec.Resources.Requests[corev1.ResourceStorage]
		}
		cells["capacity"] = dash(quantityString(q.IsZero(), q.String()))
		cells["class"] = "—"
		if o.Spec.StorageClassName != nil {
			cells["class"] = dash(*o.Spec.StorageClassName)
		}
		cells["volume"] = dash(o.Spec.VolumeName)
	case *corev1.PersistentVolume:
		q := o.Spec.Capacity[corev1.ResourceStorage]
		cells["capacity"] = dash(quantityString(q.IsZero(), q.String()))
		cells["claim"] = "—"
		if r := o.Spec.ClaimRef; r != nil {
			cells["claim"] = r.Namespace + "/" + r.Name
		}
	case *corev1.Node:
		cells["roles"] = dash(strings.Join(nodeRoles(o), ","))
		cells["version"] = dash(o.Status.NodeInfo.KubeletVersion)
	case *corev1.ConfigMap:
		cells["keys"] = strconv.Itoa(len(o.Data) + len(o.BinaryData))
	case *corev1.Secret:
		cells["keys"] = strconv.Itoa(len(o.Data) + len(o.StringData))
	}
	return cells
}

// Hint is the one-line why of a status ("14 restarts", "Unschedulable"), or "".
func Hint(obj runtime.Object, now time.Time) string {
	return HintFor(obj, Of(obj, now))
}

// HintFor is Hint for an object whose status s is already known (from
// OfOwned, for instance).
func HintFor(obj runtime.Object, s Status) string {
	if s.State != Bad && s.State != Warn {
		return ""
	}
	if p, ok := normalize(obj).(*corev1.Pod); ok {
		if n := podRestarts(p); n > 0 {
			return fmt.Sprintf("%d %s", n, plural(n, "restart", "restarts"))
		}
	}
	if s.Reason != "" {
		return s.Reason
	}
	return shorten(s.Message, 80)
}

func shorten(s string, n int) string {
	s = strings.TrimSpace(strings.SplitN(s, "\n", 2)[0])
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func dash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func quantityString(zero bool, s string) string {
	if zero {
		return ""
	}
	return s
}

func join(s []string) string { return strings.Join(s, ", ") }

func imageSummary(cs []corev1.Container) string {
	if len(cs) == 0 {
		return ""
	}
	if len(cs) == 1 {
		return cs[0].Image
	}
	return fmt.Sprintf("%s +%d", cs[0].Image, len(cs)-1)
}

func servicePorts(s *corev1.Service) string {
	var out []string
	for _, p := range s.Spec.Ports {
		proto := p.Protocol
		if proto == "" {
			proto = corev1.ProtocolTCP
		}
		if p.NodePort != 0 {
			out = append(out, fmt.Sprintf("%d:%d/%s", p.Port, p.NodePort, proto))
		} else {
			out = append(out, fmt.Sprintf("%d/%s", p.Port, proto))
		}
	}
	return strings.Join(out, ",")
}

const nodeRolePrefix = "node-role.kubernetes.io/"

func nodeRoles(n *corev1.Node) []string {
	var roles []string
	for k := range n.Labels {
		if r, ok := strings.CutPrefix(k, nodeRolePrefix); ok && r != "" {
			roles = append(roles, r)
		}
	}
	sort.Strings(roles)
	return roles
}
