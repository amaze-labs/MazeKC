// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import corev1 "k8s.io/api/core/v1"

// serviceStatus only looks at the Service itself. Whether its selector matches
// a ready endpoint is a detail-only check that needs other objects.
func serviceStatus(s *corev1.Service) Status {
	if s.Spec.Type == corev1.ServiceTypeLoadBalancer && len(s.Status.LoadBalancer.Ingress) == 0 {
		return Status{State: Warn, Label: "Pending", Reason: "NoExternalAddress", Message: "the load balancer has no external address yet"}
	}
	return Status{State: OK, Label: "Active"}
}
