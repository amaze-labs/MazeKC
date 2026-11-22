// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// serviceStatus only looks at the Service itself. Whether its selector matches
// a ready endpoint is a detail-only check that needs other objects (OfService).
func serviceStatus(s *corev1.Service) Status {
	if s.Spec.Type == corev1.ServiceTypeLoadBalancer && len(s.Status.LoadBalancer.Ingress) == 0 {
		return Status{State: Warn, Label: "Pending", Reason: "NoExternalAddress", Message: "the load balancer has no external address yet"}
	}
	return Status{State: OK, Label: "Active"}
}

// OfService is Of, refined for a Service shown on its own (the detail screen)
// with the pods its selector matches: when none of them would be a ready
// endpoint the Service is warn "No ready endpoints". That outranks a load
// balancer still waiting for its address: a Service that reaches no pod serves
// nothing, inside the cluster or out. A Service without a selector (its
// endpoints are managed by hand) or of type ExternalName is Of. Anything that
// is not a Service is Of.
func OfService(obj runtime.Object, selected []*corev1.Pod, now time.Time) Status {
	st := Of(obj, now)
	s, ok := normalize(obj).(*corev1.Service)
	if !ok || len(s.Spec.Selector) == 0 || s.Spec.Type == corev1.ServiceTypeExternalName {
		return st
	}
	for _, p := range selected {
		if isEndpoint(s, p) {
			return st
		}
	}
	msg := "the selector matches no pod"
	switch n := len(selected); {
	case n == 1:
		msg = "the selected pod is not ready"
	case n > 1:
		msg = fmt.Sprintf("none of the %d selected pods is ready", n)
	}
	return Status{State: Warn, Label: "No ready endpoints", Reason: "NoReadyEndpoints", Message: msg}
}

// isEndpoint reports whether the endpoints controller would publish p as a
// ready address of s: a pod that is not terminating and is Ready, or, with
// publishNotReadyAddresses, any running pod with an IP.
func isEndpoint(s *corev1.Service, p *corev1.Pod) bool {
	if p.DeletionTimestamp != nil || p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed {
		return false
	}
	if s.Spec.PublishNotReadyAddresses {
		return p.Status.PodIP != ""
	}
	c := podCondition(p, corev1.PodReady)
	return c != nil && c.Status == corev1.ConditionTrue
}
