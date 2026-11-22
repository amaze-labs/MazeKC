// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"fmt"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Owned is what the caller's caches hold about the objects a workload owns:
// the pods of a StatefulSet, the Jobs of a CronJob. The rules that use them
// live here, like every other rule; callers only gather them.
type Owned struct {
	Pods []*corev1.Pod
	Jobs []*batchv1.Job
}

// OfOwned is Of, refined with what obj owns:
//   - a StatefulSet whose scale-up is blocked (fewer replicas than desired,
//     no rollout, a replica not ready for more than the 2-minute grace pods
//     get) is bad "Unavailable" instead of forever "Rolling out";
//   - a CronJob is judged by its newest Job: failed is bad "Last run
//     failed", complete is "Scheduled", whatever the schedule's timing.
//
// Without owned objects it is Of.
func OfOwned(obj runtime.Object, owned Owned, now time.Time) Status {
	st := Of(obj, now)
	switch o := normalize(obj).(type) {
	case *appsv1.StatefulSet:
		if st.State == Progress {
			if s, ok := statefulSetBlocked(o, owned.Pods, now); ok {
				return s
			}
		}
	case *batchv1.CronJob:
		if st.State == Unknown || st.State == Progress { // suspended, running
			return st
		}
		if s, ok := cronJobFromJobs(owned.Jobs); ok {
			return s
		}
	}
	return st
}

// statefulSetBlocked reports a scale-up held back by a replica that does not
// become ready: with OrderedReady the next replica is never created.
func statefulSetBlocked(s *appsv1.StatefulSet, pods []*corev1.Pod, now time.Time) (Status, bool) {
	desired := desiredReplicas(s.Spec.Replicas)
	st := s.Status
	if st.Replicas >= desired || st.ReadyReplicas >= st.Replicas || st.ObservedGeneration < s.Generation ||
		st.UpdateRevision != st.CurrentRevision {
		return Status{}, false
	}
	var stuck *corev1.Pod
	var stuckSince time.Time
	for _, p := range pods {
		if p.DeletionTimestamp != nil || p.Status.Phase == corev1.PodSucceeded {
			continue
		}
		ready := podCondition(p, corev1.PodReady)
		if ready != nil && ready.Status == corev1.ConditionTrue {
			continue
		}
		since := p.CreationTimestamp.Time
		if ready != nil && !ready.LastTransitionTime.IsZero() {
			since = ready.LastTransitionTime.Time
		}
		if stuck == nil || since.Before(stuckSince) {
			stuck, stuckSince = p, since
		}
	}
	if stuck == nil || now.Sub(stuckSince) <= podReadyGrace {
		return Status{}, false
	}
	return Status{
		State: Bad, Label: "Unavailable", Reason: "ScaleUpBlocked",
		Message: fmt.Sprintf("%d of %d replicas exist; %s is not ready", st.Replicas, desired, stuck.Name),
	}, true
}

// cronJobFromJobs judges a CronJob by its newest Job, when it has one.
func cronJobFromJobs(jobs []*batchv1.Job) (Status, bool) {
	var newest *batchv1.Job
	started := func(j *batchv1.Job) time.Time {
		if j.Status.StartTime != nil {
			return j.Status.StartTime.Time
		}
		return j.CreationTimestamp.Time
	}
	for _, j := range jobs {
		if newest == nil || started(j).After(started(newest)) {
			newest = j
		}
	}
	if newest == nil {
		return Status{}, false
	}
	switch js := jobStatus(newest); js.State {
	case Bad:
		msg := js.Message
		if msg == "" {
			msg = js.Reason
		}
		if msg != "" {
			msg = newest.Name + ": " + msg
		} else {
			msg = newest.Name + " failed"
		}
		return Status{State: Bad, Label: "Last run failed", Reason: "LastJobFailed", Message: msg}, true
	case Done:
		return Status{State: OK, Label: "Scheduled"}, true
	case Progress:
		return Status{State: Progress, Label: "Running"}, true
	}
	return Status{}, false
}
