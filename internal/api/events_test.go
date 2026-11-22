// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

// M4: the kubelet records node events with the node's name as
// involvedObject.uid; the node's detail still shows them.
func TestNodeDetailShowsKubeletEvents(t *testing.T) {
	kubelet := event("ev-kubelet", "Warning", "NodeHasDiskPressure",
		corev1.ObjectReference{Kind: "Node", Name: "worker-01", UID: types.UID("worker-01")}, time.Minute)
	kubelet.Namespace = "default"
	controller := event("ev-ctrl", "Normal", "RegisteredNode",
		corev1.ObjectReference{Kind: "Node", Name: "worker-01", UID: types.UID("uid-worker-01")}, 2*time.Minute)
	controller.Namespace = "default"
	other := event("ev-other", "Normal", "Starting",
		corev1.ObjectReference{Kind: "Node", Name: "worker-02", UID: types.UID("worker-02")}, time.Minute)
	other.Namespace = "default"
	a, _ := fixture{kube: append(seedKube(), []runtime.Object{kubelet, controller, other}...)}.start(t)
	var d jsonDetail
	get(t, a, "/api/clusters/homelab/r/core/v1/nodes/_/worker-01", 200, &d)
	if len(d.Events) != 2 || d.Events[0].Reason != "NodeHasDiskPressure" || d.Events[1].Reason != "RegisteredNode" {
		t.Fatalf("node events = %+v", d.Events)
	}
}
