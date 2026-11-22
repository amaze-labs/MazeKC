// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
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

func selectedPod(name string, ready bool) *corev1.Pod {
	cond := corev1.ConditionFalse
	if ready {
		cond = corev1.ConditionTrue
	}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "media"},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, PodIP: "10.42.0.7",
			Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: cond}}},
	}
}

func selectingService() *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "photo-ml", Namespace: "media"},
		Spec:       corev1.ServiceSpec{Type: corev1.ServiceTypeClusterIP, Selector: map[string]string{"app": "photo-ml"}},
	}
}

func TestServiceWithReadyEndpoint(t *testing.T) {
	expect(t, OfService(selectingService(), []*corev1.Pod{selectedPod("a", false), selectedPod("b", true)}, testNow), OK, "Active")
}

func TestServiceNoPodSelected(t *testing.T) {
	s := OfService(selectingService(), nil, testNow)
	expect(t, s, Warn, "No ready endpoints")
	if s.Reason != "NoReadyEndpoints" || s.Message != "the selector matches no pod" {
		t.Errorf("status = %+v", s)
	}
}

func TestServiceNoReadyPod(t *testing.T) {
	s := OfService(selectingService(), []*corev1.Pod{selectedPod("a", false), selectedPod("b", false)}, testNow)
	expect(t, s, Warn, "No ready endpoints")
	if s.Message != "none of the 2 selected pods is ready" {
		t.Errorf("message = %q", s.Message)
	}
}

func TestServiceTerminatingPodIsNoEndpoint(t *testing.T) {
	p := selectedPod("a", true)
	p.DeletionTimestamp = &metav1.Time{Time: testNow}
	expect(t, OfService(selectingService(), []*corev1.Pod{p}, testNow), Warn, "No ready endpoints")
}

func TestServicePublishNotReadyAddresses(t *testing.T) {
	svc := selectingService()
	svc.Spec.PublishNotReadyAddresses = true
	expect(t, OfService(svc, []*corev1.Pod{selectedPod("a", false)}, testNow), OK, "Active")
	p := selectedPod("b", false)
	p.Status.PodIP = ""
	expect(t, OfService(svc, []*corev1.Pod{p}, testNow), Warn, "No ready endpoints")
}

func TestServiceWithoutSelectorIgnoresPods(t *testing.T) {
	svc := selectingService()
	svc.Spec.Selector = nil
	expect(t, OfService(svc, nil, testNow), OK, "Active")
	svc = selectingService()
	svc.Spec.Type, svc.Spec.ExternalName = corev1.ServiceTypeExternalName, "db.example.com"
	expect(t, OfService(svc, nil, testNow), OK, "Active")
}

func TestServiceNoEndpointBeforeLoadBalancerPending(t *testing.T) {
	// A Service that reaches no pod serves nothing, inside the cluster or out:
	// that says more than a load balancer still waiting for its address.
	svc := selectingService()
	svc.Spec.Type = corev1.ServiceTypeLoadBalancer
	expect(t, OfService(svc, nil, testNow), Warn, "No ready endpoints")
	expect(t, OfService(svc, []*corev1.Pod{selectedPod("a", true)}, testNow), Warn, "Pending")
}

func TestServiceUnstructured(t *testing.T) {
	u, err := runtime.DefaultUnstructuredConverter.ToUnstructured(selectingService())
	if err != nil {
		t.Fatal(err)
	}
	obj := &unstructured.Unstructured{Object: u}
	obj.SetAPIVersion("v1")
	obj.SetKind("Service")
	expect(t, OfService(obj, nil, testNow), Warn, "No ready endpoints")
}

func TestOfServiceOtherKind(t *testing.T) {
	expect(t, OfService(&networkingv1.Ingress{}, nil, testNow), OK, "Active")
}

func TestIngress(t *testing.T) {
	expect(t, Of(&networkingv1.Ingress{}, testNow), OK, "Active")
}
