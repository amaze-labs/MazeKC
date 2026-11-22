// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func deploy(desired, replicas, updated, ready, available int32) *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "photo-ml", Namespace: "media", Generation: 4},
		Spec:       appsv1.DeploymentSpec{Replicas: ptr(desired)},
		Status: appsv1.DeploymentStatus{
			ObservedGeneration: 4, Replicas: replicas, UpdatedReplicas: updated,
			ReadyReplicas: ready, AvailableReplicas: available,
		},
	}
}

func TestDeploymentAvailable(t *testing.T) {
	expect(t, Of(deploy(3, 3, 3, 3, 3), testNow), OK, "Available")
}

func TestDeploymentRollingOut(t *testing.T) {
	expect(t, Of(deploy(3, 4, 1, 3, 3), testNow), Progress, "Rolling out")
}

func TestDeploymentRollingOutUnavailableButProgressing(t *testing.T) {
	d := deploy(3, 3, 3, 1, 1)
	d.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionTrue, Reason: "ReplicaSetUpdated"}}
	expect(t, Of(d, testNow), Progress, "Rolling out")
}

func TestDeploymentUnavailable(t *testing.T) {
	d := deploy(3, 3, 3, 1, 1)
	d.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionTrue, Reason: "NewReplicaSetAvailable"}}
	expect(t, Of(d, testNow), Bad, "Unavailable")
}

func TestDeploymentDeadlineExceeded(t *testing.T) {
	d := deploy(3, 3, 3, 1, 1)
	d.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}
	s := Of(d, testNow)
	expect(t, s, Bad, "Unavailable")
	if s.Reason != "ProgressDeadlineExceeded" {
		t.Errorf("reason = %q", s.Reason)
	}
}

func TestDeploymentScaledToZero(t *testing.T) {
	expect(t, Of(deploy(0, 0, 0, 0, 0), testNow), Unknown, "Scaled to 0")
}

func sts(desired, ready int32) *appsv1.StatefulSet {
	return &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "db", Generation: 1},
		Spec:       appsv1.StatefulSetSpec{Replicas: ptr(desired)},
		Status: appsv1.StatefulSetStatus{ObservedGeneration: 1, Replicas: desired, ReadyReplicas: ready,
			UpdatedReplicas: desired, CurrentRevision: "r1", UpdateRevision: "r1"},
	}
}

func TestStatefulSetReady(t *testing.T) { expect(t, Of(sts(3, 3), testNow), OK, "Ready") }

func TestStatefulSetUnavailable(t *testing.T) { expect(t, Of(sts(3, 1), testNow), Bad, "Unavailable") }

func TestStatefulSetRollingOut(t *testing.T) {
	s := sts(3, 3)
	s.Status.UpdateRevision = "r2"
	s.Status.UpdatedReplicas = 1
	expect(t, Of(s, testNow), Progress, "Rolling out")
}

func TestStatefulSetScalingUp(t *testing.T) {
	s := sts(3, 1)
	s.Status.Replicas = 2
	expect(t, Of(s, testNow), Progress, "Rolling out")
}

func TestStatefulSetScaledToZero(t *testing.T) {
	expect(t, Of(sts(0, 0), testNow), Unknown, "Scaled to 0")
}

func ds(desired, updated, available int32) *appsv1.DaemonSet {
	return &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "agent", Generation: 1},
		Status: appsv1.DaemonSetStatus{ObservedGeneration: 1, DesiredNumberScheduled: desired,
			UpdatedNumberScheduled: updated, NumberAvailable: available, NumberReady: available},
	}
}

func TestDaemonSetReady(t *testing.T)   { expect(t, Of(ds(3, 3, 3), testNow), OK, "Ready") }
func TestDaemonSetMissing(t *testing.T) { expect(t, Of(ds(3, 3, 2), testNow), Bad, "Unavailable") }
func TestDaemonSetRollingOut(t *testing.T) {
	expect(t, Of(ds(3, 1, 2), testNow), Progress, "Rolling out")
}
func TestDaemonSetNoNodes(t *testing.T) { expect(t, Of(ds(0, 0, 0), testNow), Unknown, "No nodes") }

func TestReplicaSet(t *testing.T) {
	rs := &appsv1.ReplicaSet{Spec: appsv1.ReplicaSetSpec{Replicas: ptr(int32(0))}}
	expect(t, Of(rs, testNow), Unknown, "Scaled to 0")
	rs = &appsv1.ReplicaSet{Spec: appsv1.ReplicaSetSpec{Replicas: ptr(int32(2))}, Status: appsv1.ReplicaSetStatus{ReadyReplicas: 2}}
	expect(t, Of(rs, testNow), OK, "Ready")
	rs.Status.ReadyReplicas = 1
	expect(t, Of(rs, testNow), Progress, "Scaling")
}

func jobWith(cond batchv1.JobConditionType, active int32) *batchv1.Job {
	j := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "nightly-1"}, Status: batchv1.JobStatus{Active: active}}
	if cond != "" {
		j.Status.Conditions = []batchv1.JobCondition{{Type: cond, Status: corev1.ConditionTrue, Reason: "BackoffLimitExceeded", Message: "too many failures"}}
	}
	return j
}

func TestJobRunning(t *testing.T) { expect(t, Of(jobWith("", 1), testNow), Progress, "Running") }
func TestJobComplete(t *testing.T) {
	expect(t, Of(jobWith(batchv1.JobComplete, 0), testNow), Done, "Completed")
}
func TestJobFailed(t *testing.T) {
	s := Of(jobWith(batchv1.JobFailed, 0), testNow)
	expect(t, s, Bad, "Failed")
	if s.Reason != "BackoffLimitExceeded" {
		t.Errorf("reason = %q", s.Reason)
	}
}
func TestJobSuspended(t *testing.T) {
	j := jobWith("", 0)
	j.Spec.Suspend = ptr(true)
	expect(t, Of(j, testNow), Unknown, "Suspended")
}

func TestCronJobSuspended(t *testing.T) {
	c := &batchv1.CronJob{Spec: batchv1.CronJobSpec{Suspend: ptr(true)}}
	expect(t, Of(c, testNow), Unknown, "Suspended")
}

func TestCronJobScheduled(t *testing.T) {
	c := &batchv1.CronJob{Status: batchv1.CronJobStatus{LastScheduleTime: ptr(ago(time.Hour)), LastSuccessfulTime: ptr(ago(59 * time.Minute))}}
	expect(t, Of(c, testNow), OK, "Scheduled")
	expect(t, Of(&batchv1.CronJob{}, testNow), OK, "Scheduled")
}

func TestCronJobLastRunFailed(t *testing.T) {
	c := &batchv1.CronJob{Status: batchv1.CronJobStatus{LastScheduleTime: ptr(ago(time.Hour)), LastSuccessfulTime: ptr(ago(25 * time.Hour))}}
	expect(t, Of(c, testNow), Bad, "Last run failed")
	c.Status.LastSuccessfulTime = nil
	expect(t, Of(c, testNow), Bad, "Last run failed")
}

func TestCronJobRunning(t *testing.T) {
	c := &batchv1.CronJob{Status: batchv1.CronJobStatus{LastScheduleTime: ptr(ago(time.Minute)), Active: []corev1.ObjectReference{{Name: "x"}}}}
	expect(t, Of(c, testNow), Progress, "Running")
}

func TestCronJobFailedGrace(t *testing.T) {
	c := &batchv1.CronJob{Status: batchv1.CronJobStatus{LastScheduleTime: ptr(ago(90 * time.Second)), LastSuccessfulTime: ptr(ago(25 * time.Hour))}}
	expect(t, Of(c, testNow), OK, "Scheduled")
	c.Status.LastScheduleTime = ptr(ago(3 * time.Minute))
	expect(t, Of(c, testNow), Bad, "Last run failed")
}

// An update the controller holds back on purpose (paused Deployment, OnDelete,
// a StatefulSet partition) is not a rollout: it never ends on its own, so a
// replica that does not become ready is bad, and a healthy workload with old
// replicas is warn "Update pending".

func TestDeploymentPausedUpdatePending(t *testing.T) {
	d := deploy(3, 3, 0, 3, 3)
	d.Spec.Paused = true
	s := Of(d, testNow)
	expect(t, s, Warn, "Update pending")
	if s.Message != "Paused: 0 of 3 replicas updated" {
		t.Errorf("message = %q", s.Message)
	}
}

func TestDeploymentPausedUnavailable(t *testing.T) {
	d := deploy(3, 3, 0, 2, 2)
	d.Spec.Paused = true
	d.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionUnknown, Reason: "DeploymentPaused"}}
	expect(t, Of(d, testNow), Bad, "Unavailable")
}

func TestDeploymentPausedUpToDate(t *testing.T) {
	d := deploy(3, 3, 3, 3, 3)
	d.Spec.Paused = true
	expect(t, Of(d, testNow), OK, "Available")
}

func stsStrategy(s *appsv1.StatefulSet, typ appsv1.StatefulSetUpdateStrategyType, partition *int32) *appsv1.StatefulSet {
	s.Spec.UpdateStrategy.Type = typ
	if partition != nil {
		s.Spec.UpdateStrategy.RollingUpdate = &appsv1.RollingUpdateStatefulSetStrategy{Partition: partition}
	}
	return s
}

func TestStatefulSetOnDeleteUpdatePending(t *testing.T) {
	s := stsStrategy(sts(3, 3), appsv1.OnDeleteStatefulSetStrategyType, nil)
	s.Status.UpdateRevision, s.Status.UpdatedReplicas = "r2", 1
	st := Of(s, testNow)
	expect(t, st, Warn, "Update pending")
	if st.Message != "OnDelete: 1 of 3 replicas updated" {
		t.Errorf("message = %q", st.Message)
	}
}

func TestStatefulSetOnDeleteUnavailable(t *testing.T) {
	s := stsStrategy(sts(3, 2), appsv1.OnDeleteStatefulSetStrategyType, nil)
	s.Status.UpdateRevision, s.Status.UpdatedReplicas = "r2", 1
	expect(t, Of(s, testNow), Bad, "Unavailable")
}

func TestStatefulSetOnDeleteAllUpdated(t *testing.T) {
	// With OnDelete the controller never moves currentRevision forward.
	s := stsStrategy(sts(3, 3), appsv1.OnDeleteStatefulSetStrategyType, nil)
	s.Status.UpdateRevision = "r2"
	expect(t, Of(s, testNow), OK, "Ready")
}

func TestStatefulSetPartitionRollingOut(t *testing.T) {
	// Partition 1 of 3: ordinals 1 and 2 roll, ordinal 0 stays.
	s := stsStrategy(sts(3, 3), appsv1.RollingUpdateStatefulSetStrategyType, ptr(int32(1)))
	s.Status.UpdateRevision, s.Status.UpdatedReplicas = "r2", 1
	expect(t, Of(s, testNow), Progress, "Rolling out")
}

func TestStatefulSetPartitionUpdatePending(t *testing.T) {
	s := stsStrategy(sts(3, 3), appsv1.RollingUpdateStatefulSetStrategyType, ptr(int32(1)))
	s.Status.UpdateRevision, s.Status.UpdatedReplicas = "r2", 2
	st := Of(s, testNow)
	expect(t, st, Warn, "Update pending")
	if st.Message != "Partition 1: 2 of 3 replicas updated" {
		t.Errorf("message = %q", st.Message)
	}
}

func TestStatefulSetPartitionUnavailable(t *testing.T) {
	s := stsStrategy(sts(3, 2), appsv1.RollingUpdateStatefulSetStrategyType, ptr(int32(1)))
	s.Status.UpdateRevision, s.Status.UpdatedReplicas = "r2", 2
	expect(t, Of(s, testNow), Bad, "Unavailable")
}

func TestStatefulSetPartitionAboveReplicas(t *testing.T) {
	// A partition at or above the replica count holds every ordinal back.
	s := stsStrategy(sts(3, 3), appsv1.RollingUpdateStatefulSetStrategyType, ptr(int32(5)))
	s.Status.UpdateRevision, s.Status.UpdatedReplicas = "r2", 0
	expect(t, Of(s, testNow), Warn, "Update pending")
}

func TestStatefulSetPartitionZeroIsARollout(t *testing.T) {
	s := stsStrategy(sts(3, 3), appsv1.RollingUpdateStatefulSetStrategyType, ptr(int32(0)))
	s.Status.UpdateRevision, s.Status.UpdatedReplicas = "r2", 2
	expect(t, Of(s, testNow), Progress, "Rolling out")
}

func TestDaemonSetOnDeleteUpdatePending(t *testing.T) {
	d := ds(3, 1, 3)
	d.Spec.UpdateStrategy.Type = appsv1.OnDeleteDaemonSetStrategyType
	s := Of(d, testNow)
	expect(t, s, Warn, "Update pending")
	if s.Message != "OnDelete: 1 of 3 pods updated" {
		t.Errorf("message = %q", s.Message)
	}
}

func TestDaemonSetOnDeleteUnavailable(t *testing.T) {
	d := ds(3, 1, 2)
	d.Spec.UpdateStrategy.Type = appsv1.OnDeleteDaemonSetStrategyType
	expect(t, Of(d, testNow), Bad, "Unavailable")
}

func TestDaemonSetOnDeleteUpToDate(t *testing.T) {
	d := ds(3, 3, 3)
	d.Spec.UpdateStrategy.Type = appsv1.OnDeleteDaemonSetStrategyType
	expect(t, Of(d, testNow), OK, "Ready")
}
