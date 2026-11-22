// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func node(conds ...corev1.NodeCondition) *corev1.Node {
	return &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "gpu-01"}, Status: corev1.NodeStatus{Conditions: conds}}
}

func nc(t corev1.NodeConditionType, s corev1.ConditionStatus) corev1.NodeCondition {
	return corev1.NodeCondition{Type: t, Status: s, Reason: "R"}
}

func TestNodeReady(t *testing.T) {
	expect(t, Of(node(nc(corev1.NodeReady, corev1.ConditionTrue), nc(corev1.NodeDiskPressure, corev1.ConditionFalse)), testNow), OK, "Ready")
}

func TestNodeNotReady(t *testing.T) {
	expect(t, Of(node(nc(corev1.NodeReady, corev1.ConditionFalse)), testNow), Bad, "NotReady")
	expect(t, Of(node(nc(corev1.NodeReady, corev1.ConditionUnknown)), testNow), Bad, "NotReady")
}

func TestNodePressure(t *testing.T) {
	expect(t, Of(node(nc(corev1.NodeReady, corev1.ConditionTrue), nc(corev1.NodeDiskPressure, corev1.ConditionTrue)), testNow), Warn, "DiskPressure")
}

func TestNodeCordoned(t *testing.T) {
	n := node(nc(corev1.NodeReady, corev1.ConditionTrue))
	n.Spec.Unschedulable = true
	expect(t, Of(n, testNow), Warn, "SchedulingDisabled")
}

func TestNodeNoConditions(t *testing.T) { expect(t, Of(node(), testNow), Unknown, "—") }
