// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import corev1 "k8s.io/api/core/v1"

func pvcStatus(p *corev1.PersistentVolumeClaim) Status {
	switch p.Status.Phase {
	case corev1.ClaimBound:
		return Status{State: OK, Label: "Bound"}
	case corev1.ClaimPending:
		return Status{State: Warn, Label: "Pending"}
	case corev1.ClaimLost:
		return Status{State: Bad, Label: "Lost"}
	}
	return unknownStatus()
}

func pvStatus(p *corev1.PersistentVolume) Status {
	label := string(p.Status.Phase)
	switch p.Status.Phase {
	case corev1.VolumeBound, corev1.VolumeAvailable:
		return Status{State: OK, Label: label}
	case corev1.VolumePending, corev1.VolumeReleased:
		return Status{State: Warn, Label: label, Message: p.Status.Message}
	case corev1.VolumeFailed:
		return Status{State: Bad, Label: label, Reason: p.Status.Reason, Message: p.Status.Message}
	}
	return unknownStatus()
}
