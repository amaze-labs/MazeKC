// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPVCPending(t *testing.T) {
	p := &corev1.PersistentVolumeClaim{Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimPending}}
	expect(t, Of(p, testNow), Warn, "Pending")
	p.Status.Phase = corev1.ClaimBound
	expect(t, Of(p, testNow), OK, "Bound")
	p.Status.Phase = corev1.ClaimLost
	expect(t, Of(p, testNow), Bad, "Lost")
}

func TestPV(t *testing.T) {
	cases := map[corev1.PersistentVolumePhase]State{
		corev1.VolumeBound: OK, corev1.VolumeAvailable: OK, corev1.VolumePending: Warn,
		corev1.VolumeReleased: Warn, corev1.VolumeFailed: Bad,
	}
	for ph, st := range cases {
		expect(t, Of(&corev1.PersistentVolume{Status: corev1.PersistentVolumeStatus{Phase: ph}}, testNow), st, string(ph))
	}
}

func TestNamespaceTerminating(t *testing.T) {
	n := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "media"}, Status: corev1.NamespaceStatus{Phase: corev1.NamespaceTerminating}}
	expect(t, Of(n, testNow), Progress, "Terminating")
	n.Status.Phase = corev1.NamespaceActive
	expect(t, Of(n, testNow), OK, "Active")
}
