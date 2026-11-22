// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import corev1 "k8s.io/api/core/v1"

func nodeStatus(n *corev1.Node) Status {
	var ready *corev1.NodeCondition
	for i := range n.Status.Conditions {
		if n.Status.Conditions[i].Type == corev1.NodeReady {
			ready = &n.Status.Conditions[i]
		}
	}
	if ready == nil {
		return unknownStatus()
	}
	if ready.Status != corev1.ConditionTrue {
		return Status{State: Bad, Label: "NotReady", Reason: ready.Reason, Message: ready.Message}
	}
	for _, c := range n.Status.Conditions {
		if c.Status != corev1.ConditionTrue {
			continue
		}
		switch c.Type {
		case corev1.NodeMemoryPressure, corev1.NodeDiskPressure, corev1.NodePIDPressure, corev1.NodeNetworkUnavailable:
			return Status{State: Warn, Label: string(c.Type), Reason: c.Reason, Message: c.Message}
		}
	}
	if n.Spec.Unschedulable {
		return Status{State: Warn, Label: "SchedulingDisabled"}
	}
	return Status{State: OK, Label: "Ready"}
}

func namespaceStatus(n *corev1.Namespace) Status {
	if n.Status.Phase == corev1.NamespaceTerminating || n.DeletionTimestamp != nil {
		return Status{State: Progress, Label: "Terminating"}
	}
	return Status{State: OK, Label: "Active"}
}
