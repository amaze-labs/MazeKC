// SPDX-License-Identifier: AGPL-3.0-or-later

// Package status turns Kubernetes objects into what the dashboard shows:
// a display status, list columns and detail facts. Everything here is pure:
// an object (and the current time) in, plain values out.
package status

import (
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// State is the coarse display state of an object.
type State string

const (
	OK       State = "ok"
	Progress State = "progress"
	Warn     State = "warn"
	Bad      State = "bad"
	Done     State = "done"
	Unknown  State = "unknown"
)

// Status is the display status sent with every object.
type Status struct {
	State   State  `json:"state"`
	Label   string `json:"label"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

// Rank orders states worst first: bad, warn, progress, unknown, ok, done.
// Anything else sorts after done.
func Rank(s State) int {
	switch s {
	case Bad:
		return 0
	case Warn:
		return 1
	case Progress:
		return 2
	case Unknown:
		return 3
	case OK:
		return 4
	case Done:
		return 5
	}
	return 6
}

// podReadyGrace is how long a running pod may stay not ready before it is bad.
const podReadyGrace = 2 * time.Minute

// typed maps the kinds that have their own rules to a constructor of the typed
// object, used to convert unstructured objects.
var typed = map[schema.GroupKind]func() runtime.Object{
	{Kind: "Pod"}:                                 func() runtime.Object { return &corev1.Pod{} },
	{Kind: "Node"}:                                func() runtime.Object { return &corev1.Node{} },
	{Kind: "Namespace"}:                           func() runtime.Object { return &corev1.Namespace{} },
	{Kind: "Service"}:                             func() runtime.Object { return &corev1.Service{} },
	{Kind: "ConfigMap"}:                           func() runtime.Object { return &corev1.ConfigMap{} },
	{Kind: "Secret"}:                              func() runtime.Object { return &corev1.Secret{} },
	{Kind: "PersistentVolumeClaim"}:               func() runtime.Object { return &corev1.PersistentVolumeClaim{} },
	{Kind: "PersistentVolume"}:                    func() runtime.Object { return &corev1.PersistentVolume{} },
	{Group: "apps", Kind: "Deployment"}:           func() runtime.Object { return &appsv1.Deployment{} },
	{Group: "apps", Kind: "ReplicaSet"}:           func() runtime.Object { return &appsv1.ReplicaSet{} },
	{Group: "apps", Kind: "StatefulSet"}:          func() runtime.Object { return &appsv1.StatefulSet{} },
	{Group: "apps", Kind: "DaemonSet"}:            func() runtime.Object { return &appsv1.DaemonSet{} },
	{Group: "batch", Kind: "Job"}:                 func() runtime.Object { return &batchv1.Job{} },
	{Group: "batch", Kind: "CronJob"}:             func() runtime.Object { return &batchv1.CronJob{} },
	{Group: "networking.k8s.io", Kind: "Ingress"}: func() runtime.Object { return &networkingv1.Ingress{} },
}

// normalize converts an unstructured object of a kind with its own rules to the
// typed object. Anything else is returned as is.
func normalize(obj runtime.Object) runtime.Object {
	u, ok := obj.(*unstructured.Unstructured)
	if !ok {
		return obj
	}
	mk, ok := typed[u.GroupVersionKind().GroupKind()]
	if !ok {
		return obj
	}
	t := mk()
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, t); err != nil {
		return obj
	}
	return t
}

// Of computes the display status of obj. now is used by the time based rules
// (a running pod that stays not ready).
func Of(obj runtime.Object, now time.Time) Status {
	if obj == nil {
		return unknownStatus()
	}
	switch o := normalize(obj).(type) {
	case *corev1.Pod:
		return podStatus(o, now)
	case *appsv1.Deployment:
		return deploymentStatus(o)
	case *appsv1.ReplicaSet:
		return replicaSetStatus(o)
	case *appsv1.StatefulSet:
		return statefulSetStatus(o)
	case *appsv1.DaemonSet:
		return daemonSetStatus(o)
	case *batchv1.Job:
		return jobStatus(o)
	case *batchv1.CronJob:
		return cronJobStatus(o, now)
	case *corev1.Node:
		return nodeStatus(o)
	case *corev1.Namespace:
		return namespaceStatus(o)
	case *corev1.PersistentVolumeClaim:
		return pvcStatus(o)
	case *corev1.PersistentVolume:
		return pvStatus(o)
	case *corev1.Service:
		return serviceStatus(o)
	case *networkingv1.Ingress:
		return Status{State: OK, Label: "Active"}
	default:
		return genericStatus(obj)
	}
}

func unknownStatus() Status { return Status{State: Unknown, Label: "—"} }

func plural(n int32, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
