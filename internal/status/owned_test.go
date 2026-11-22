// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func notReadyPod(name string, since time.Duration) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, CreationTimestamp: ago(time.Hour)},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{
			{Type: corev1.PodReady, Status: corev1.ConditionFalse, LastTransitionTime: ago(since)}}},
	}
}

// M1: a StatefulSet whose scale-up waits on a replica that never becomes
// ready is bad once the replica has been not ready past the pod grace.
func TestStatefulSetScaleUpBlocked(t *testing.T) {
	s := sts(2, 0)
	s.Status.Replicas = 1
	expect(t, Of(s, testNow), Progress, "Rolling out")
	// Within the grace: still rolling out.
	expect(t, OfOwned(s, Owned{Pods: []*corev1.Pod{notReadyPod("db-0", time.Minute)}}, testNow), Progress, "Rolling out")
	st := OfOwned(s, Owned{Pods: []*corev1.Pod{notReadyPod("db-0", 10*time.Minute)}}, testNow)
	expect(t, st, Bad, "Unavailable")
	if st.Reason != "ScaleUpBlocked" || !strings.Contains(st.Message, "db-0") {
		t.Fatalf("status = %+v", st)
	}
	if h := HintFor(s, st); h != "ScaleUpBlocked" {
		t.Fatalf("hint = %q", h)
	}
	// Without its pods the rule cannot tell.
	expect(t, OfOwned(s, Owned{}, testNow), Progress, "Rolling out")
	// A rollout in progress is not a blocked scale-up.
	r := s.DeepCopy()
	r.Status.UpdateRevision = "r2"
	expect(t, OfOwned(r, Owned{Pods: []*corev1.Pod{notReadyPod("db-0", 10*time.Minute)}}, testNow), Progress, "Rolling out")
	// Every existing replica ready: scaling up normally.
	ok := s.DeepCopy()
	ok.Status.ReadyReplicas = 1
	ready := notReadyPod("db-0", 10*time.Minute)
	ready.Status.Conditions[0].Status = corev1.ConditionTrue
	expect(t, OfOwned(ok, Owned{Pods: []*corev1.Pod{ready}}, testNow), Progress, "Rolling out")
}

func cronJobRun(name string, started time.Duration, cond batchv1.JobConditionType) *batchv1.Job {
	j := jobWith(cond, 0)
	j.Name = name
	j.CreationTimestamp = ago(started)
	j.Status.StartTime = new(ago(started))
	return j
}

// M2: a CronJob is judged by its newest Job.
func TestCronJobFromNewestJob(t *testing.T) {
	// Runs every minute: the schedule heuristic always sees a fresh run.
	c := &batchv1.CronJob{Status: batchv1.CronJobStatus{LastScheduleTime: new(ago(30 * time.Second))}}
	expect(t, Of(c, testNow), OK, "Scheduled")
	failed := Owned{Jobs: []*batchv1.Job{
		cronJobRun("feed-sync-1", 3*time.Minute, batchv1.JobComplete),
		cronJobRun("feed-sync-2", time.Minute, batchv1.JobFailed),
	}}
	st := OfOwned(c, failed, testNow)
	expect(t, st, Bad, "Last run failed")
	if st.Reason != "LastJobFailed" || !strings.HasPrefix(st.Message, "feed-sync-2: ") {
		t.Fatalf("status = %+v", st)
	}
	// The newest run succeeded: fine, whatever the older ones did.
	recovered := Owned{Jobs: []*batchv1.Job{
		cronJobRun("feed-sync-1", 3*time.Minute, batchv1.JobFailed),
		cronJobRun("feed-sync-2", time.Minute, batchv1.JobComplete),
	}}
	old := &batchv1.CronJob{Status: batchv1.CronJobStatus{LastScheduleTime: new(ago(time.Hour)), LastSuccessfulTime: new(ago(25 * time.Hour))}}
	expect(t, OfOwned(old, recovered, testNow), OK, "Scheduled")
	// Suspended stays suspended; without Jobs the schedule rule applies.
	c.Spec.Suspend = new(true)
	expect(t, OfOwned(c, failed, testNow), Unknown, "Suspended")
	expect(t, OfOwned(old, Owned{}, testNow), Bad, "Last run failed")
}
