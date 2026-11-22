// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

// cronJobGrace is how long after a run starts it cannot yet count as failed.
const cronJobGrace = 2 * time.Minute

func desiredReplicas(r *int32) int32 {
	if r == nil {
		return 1
	}
	return *r
}

func scaledToZero() Status { return Status{State: Unknown, Label: "Scaled to 0"} }

func deploymentStatus(d *appsv1.Deployment) Status {
	desired := desiredReplicas(d.Spec.Replicas)
	if desired == 0 {
		return scaledToZero()
	}
	var progressing *appsv1.DeploymentCondition
	for i := range d.Status.Conditions {
		if d.Status.Conditions[i].Type == appsv1.DeploymentProgressing {
			progressing = &d.Status.Conditions[i]
		}
	}
	if progressing != nil && progressing.Status == corev1.ConditionFalse && progressing.Reason == "ProgressDeadlineExceeded" {
		return Status{State: Bad, Label: "Unavailable", Reason: progressing.Reason, Message: progressing.Message}
	}
	st := d.Status
	rolling := st.ObservedGeneration < d.Generation || st.UpdatedReplicas < desired || st.Replicas > st.UpdatedReplicas
	if st.AvailableReplicas < desired {
		if rolling || (progressing != nil && progressing.Status == corev1.ConditionTrue && progressing.Reason != "NewReplicaSetAvailable") {
			return Status{State: Progress, Label: "Rolling out"}
		}
		s := Status{State: Bad, Label: "Unavailable"}
		for i := range d.Status.Conditions {
			if c := d.Status.Conditions[i]; c.Type == appsv1.DeploymentAvailable && c.Status == corev1.ConditionFalse {
				s.Reason, s.Message = c.Reason, c.Message
			}
		}
		return s
	}
	if rolling {
		return Status{State: Progress, Label: "Rolling out"}
	}
	return Status{State: OK, Label: "Available"}
}

func replicaSetStatus(r *appsv1.ReplicaSet) Status {
	desired := desiredReplicas(r.Spec.Replicas)
	switch {
	case desired == 0:
		return scaledToZero()
	case r.Status.ReadyReplicas < desired:
		return Status{State: Progress, Label: "Scaling"}
	}
	return Status{State: OK, Label: "Ready"}
}

func statefulSetStatus(s *appsv1.StatefulSet) Status {
	desired := desiredReplicas(s.Spec.Replicas)
	if desired == 0 {
		return scaledToZero()
	}
	st := s.Status
	revisionRolling := st.UpdateRevision != st.CurrentRevision && st.UpdatedReplicas < desired
	if revisionRolling || st.ObservedGeneration < s.Generation {
		return Status{State: Progress, Label: "Rolling out"}
	}
	if st.ReadyReplicas < desired {
		if st.Replicas < desired {
			return Status{State: Progress, Label: "Rolling out"}
		}
		return Status{State: Bad, Label: "Unavailable"}
	}
	return Status{State: OK, Label: "Ready"}
}

func daemonSetStatus(d *appsv1.DaemonSet) Status {
	st := d.Status
	if st.DesiredNumberScheduled == 0 {
		return Status{State: Unknown, Label: "No nodes"}
	}
	rolling := st.ObservedGeneration < d.Generation || st.UpdatedNumberScheduled < st.DesiredNumberScheduled
	if st.NumberAvailable < st.DesiredNumberScheduled {
		if rolling {
			return Status{State: Progress, Label: "Rolling out"}
		}
		return Status{State: Bad, Label: "Unavailable"}
	}
	if rolling {
		return Status{State: Progress, Label: "Rolling out"}
	}
	return Status{State: OK, Label: "Ready"}
}

func jobStatus(j *batchv1.Job) Status {
	for _, c := range j.Status.Conditions {
		if c.Status != corev1.ConditionTrue {
			continue
		}
		switch c.Type {
		case batchv1.JobFailed:
			return Status{State: Bad, Label: "Failed", Reason: c.Reason, Message: c.Message}
		case batchv1.JobComplete:
			return Status{State: Done, Label: "Completed"}
		}
	}
	if j.Spec.Suspend != nil && *j.Spec.Suspend {
		return Status{State: Unknown, Label: "Suspended"}
	}
	if j.Status.Active > 0 {
		return Status{State: Progress, Label: "Running"}
	}
	return Status{State: Progress, Label: "Pending"}
}

func cronJobStatus(c *batchv1.CronJob, now time.Time) Status {
	if c.Spec.Suspend != nil && *c.Spec.Suspend {
		return Status{State: Unknown, Label: "Suspended"}
	}
	if len(c.Status.Active) > 0 {
		return Status{State: Progress, Label: "Running"}
	}
	// The CronJob does not record job outcomes: a last run is failed when it
	// was scheduled after the last success (or there never was one).
	last, ok := c.Status.LastScheduleTime, c.Status.LastSuccessfulTime
	// A job scheduled moments ago may not have reported success yet.
	if last != nil && now.Sub(last.Time) > cronJobGrace && (ok == nil || ok.Before(last)) {
		return Status{State: Bad, Label: "Last run failed", Reason: "LastJobFailed"}
	}
	return Status{State: OK, Label: "Scheduled"}
}
