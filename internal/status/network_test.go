// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
)

func TestServiceOK(t *testing.T) {
	expect(t, Of(&corev1.Service{Spec: corev1.ServiceSpec{Type: corev1.ServiceTypeClusterIP}}, testNow), OK, "Active")
}

func TestServiceLoadBalancerPending(t *testing.T) {
	s := &corev1.Service{Spec: corev1.ServiceSpec{Type: corev1.ServiceTypeLoadBalancer}}
	expect(t, Of(s, testNow), Warn, "Pending")
	s.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: "10.0.0.5"}}
	expect(t, Of(s, testNow), OK, "Active")
}

func TestIngress(t *testing.T) {
	expect(t, Of(&networkingv1.Ingress{}, testNow), OK, "Active")
}
