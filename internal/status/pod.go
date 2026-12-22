// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
)

func podStatus(p *corev1.Pod, now time.Time) Status {
	switch {
	case p.Status.Reason == "NodeLost" || p.Status.Phase == corev1.PodUnknown:
		reason := p.Status.Reason
		if reason == "" {
			reason = "NodeUnreachable"
		}
		return Status{State: Warn, Label: "Unknown", Reason: reason, Message: p.Status.Message}
	case p.DeletionTimestamp != nil:
		return Status{State: Progress, Label: "Terminating"}
	case p.Status.Phase == corev1.PodSucceeded:
		return Status{State: Done, Label: "Completed"}
	case p.Status.Phase == corev1.PodFailed:
		return podFailed(p)
	}

	// Init containers first: they gate everything else.
	for i := range p.Status.InitContainerStatuses {
		cs := &p.Status.InitContainerStatuses[i]
		if t := cs.State.Terminated; t != nil && t.ExitCode != 0 {
			return Status{State: Bad, Label: "Init:" + orDefault(t.Reason, "Error"), Reason: t.Reason,
				Message: fmt.Sprintf("init container %s exited with code %d", cs.Name, t.ExitCode)}
		}
		if w := cs.State.Waiting; w != nil && isBadWaiting(w.Reason) {
			return Status{State: Bad, Label: w.Reason, Reason: w.Reason, Message: w.Message}
		}
	}
	for i := range p.Status.ContainerStatuses {
		cs := &p.Status.ContainerStatuses[i]
		if w := cs.State.Waiting; w != nil && isBadWaiting(w.Reason) {
			if lt := cs.LastTerminationState.Terminated; lt != nil && lt.Reason == "OOMKilled" {
				return Status{State: Bad, Label: "OOMKilled", Reason: w.Reason,
					Message: fmt.Sprintf("container %s was killed for exceeding its memory limit", cs.Name)}
			}
			return Status{State: Bad, Label: w.Reason, Reason: w.Reason, Message: w.Message}
		}
		// Between a crash and the kubelet's switch to CrashLoopBackOff the
		// container sits in Terminated for as long as the back-off lasts; the
		// pod is still Running and restarting, so it is failing, not "not ready".
		if t := cs.State.Terminated; t != nil && t.ExitCode != 0 && p.Status.Phase == corev1.PodRunning {
			label := orDefault(t.Reason, "Error")
			return Status{State: Bad, Label: label, Reason: t.Reason,
				Message: fmt.Sprintf("container %s exited with code %d", cs.Name, t.ExitCode)}
		}
	}

	if p.Status.Phase == corev1.PodPending {
		if c := podCondition(p, corev1.PodScheduled); c != nil && c.Status == corev1.ConditionFalse {
			return Status{State: Warn, Label: "Pending", Reason: c.Reason, Message: c.Message}
		}
		if n := len(p.Spec.InitContainers); n > 0 {
			// A native sidecar (restartPolicy Always) never terminates: it is
			// done once started, as the kubelet then moves on to the next one.
			sidecar := sidecars(p)
			done := 0
			for i := range p.Status.InitContainerStatuses {
				cs := &p.Status.InitContainerStatuses[i]
				switch t := cs.State.Terminated; {
				case t != nil && t.ExitCode == 0:
					done++
				case sidecar[cs.Name] && (cs.Started != nil && *cs.Started || cs.Started == nil && cs.State.Running != nil):
					done++
				}
			}
			if done < n {
				return Status{State: Progress, Label: fmt.Sprintf("Init:%d/%d", done, n)}
			}
		}
		for i := range p.Status.ContainerStatuses {
			if w := p.Status.ContainerStatuses[i].State.Waiting; w != nil {
				return Status{State: Progress, Label: orDefault(w.Reason, "ContainerCreating"), Reason: w.Reason, Message: w.Message}
			}
		}
		if p.Spec.NodeName != "" {
			return Status{State: Progress, Label: "ContainerCreating"}
		}
		return Status{State: Warn, Label: "Pending"}
	}

	if p.Status.Phase == corev1.PodRunning {
		ready := podCondition(p, corev1.PodReady)
		if ready != nil && ready.Status == corev1.ConditionTrue {
			return Status{State: OK, Label: "Running"}
		}
		since := time.Time{}
		if ready != nil && !ready.LastTransitionTime.IsZero() {
			since = ready.LastTransitionTime.Time
		} else if p.Status.StartTime != nil {
			since = p.Status.StartTime.Time
		}
		s := Status{Label: "Not ready", Message: notReadyMessage(p)}
		if !since.IsZero() && now.Sub(since) > podReadyGrace {
			s.State = Bad
		} else {
			s.State = Progress
		}
		return s
	}
	return unknownStatus()
}

func podFailed(p *corev1.Pod) Status {
	reason := p.Status.Reason
	if reason == "" {
		for i := range p.Status.ContainerStatuses {
			if t := p.Status.ContainerStatuses[i].State.Terminated; t != nil && t.ExitCode != 0 && t.Reason != "" {
				reason = t.Reason
				break
			}
		}
	}
	return Status{State: Bad, Label: orDefault(reason, "Error"), Reason: reason, Message: p.Status.Message}
}

// isBadWaiting reports whether a container waiting reason is a failure rather
// than normal start-up.
func isBadWaiting(reason string) bool {
	switch reason {
	case "", "ContainerCreating", "PodInitializing":
		return false
	}
	return true
}

func podCondition(p *corev1.Pod, t corev1.PodConditionType) *corev1.PodCondition {
	for i := range p.Status.Conditions {
		if p.Status.Conditions[i].Type == t {
			return &p.Status.Conditions[i]
		}
	}
	return nil
}

func notReadyMessage(p *corev1.Pod) string {
	var names []string
	for i := range p.Status.ContainerStatuses {
		if !p.Status.ContainerStatuses[i].Ready {
			names = append(names, p.Status.ContainerStatuses[i].Name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return "containers not ready: " + join(names)
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// sidecars names p's native sidecars: init containers with restartPolicy
// Always, which run beside the containers for the pod's whole life.
func sidecars(p *corev1.Pod) map[string]bool {
	out := map[string]bool{}
	for _, c := range p.Spec.InitContainers {
		if c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			out[c.Name] = true
		}
	}
	return out
}

// podRestarts counts the restarts of p's containers and sidecars. An init
// container that had to be retried is not running trouble.
func podRestarts(p *corev1.Pod) int32 {
	var n int32
	sidecar := sidecars(p)
	for i := range p.Status.InitContainerStatuses {
		if cs := &p.Status.InitContainerStatuses[i]; sidecar[cs.Name] {
			n += cs.RestartCount
		}
	}
	for i := range p.Status.ContainerStatuses {
		n += p.Status.ContainerStatuses[i].RestartCount
	}
	return n
}

// Quantities holds the cpu and memory of a container requests or limits, as
// Kubernetes writes them ("500m", "2Gi").
type Quantities struct {
	CPU    string `json:"cpu,omitempty"`
	Memory string `json:"memory,omitempty"`
}

// Termination is the last terminated state of a container.
type Termination struct {
	Reason     string `json:"reason"`
	ExitCode   int32  `json:"exitCode"`
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt"`
}

// Container is one (init) container of a pod with its state.
type Container struct {
	Name string `json:"name"`
	Init bool   `json:"init"`
	// Sidecar: an init container that runs for the pod's whole life.
	Sidecar         bool         `json:"sidecar,omitempty"`
	Image           string       `json:"image"`
	State           Status       `json:"state"`
	Ready           bool         `json:"ready"`
	Restarts        int32        `json:"restarts"`
	LastTermination *Termination `json:"lastTermination,omitempty"`
	Requests        Quantities   `json:"requests"`
	Limits          Quantities   `json:"limits"`
}

// Containers lists the init containers, then the containers, of pod.
func Containers(pod *corev1.Pod, _ time.Time) []Container {
	var out []Container
	sidecar := sidecars(pod)
	add := func(specs []corev1.Container, statuses []corev1.ContainerStatus, init bool) {
		byName := make(map[string]*corev1.ContainerStatus, len(statuses))
		for i := range statuses {
			byName[statuses[i].Name] = &statuses[i]
		}
		for _, sp := range specs {
			c := Container{Name: sp.Name, Init: init, Sidecar: init && sidecar[sp.Name], Image: sp.Image, State: Status{State: Unknown, Label: "Waiting"},
				Requests: quantities(sp.Resources.Requests), Limits: quantities(sp.Resources.Limits)}
			if cs := byName[sp.Name]; cs != nil {
				c.Ready, c.Restarts = cs.Ready, cs.RestartCount
				c.State = containerState(cs)
				if t := cs.LastTerminationState.Terminated; t != nil {
					c.LastTermination = &Termination{Reason: t.Reason, ExitCode: t.ExitCode,
						StartedAt: rfc3339(t.StartedAt.Time), FinishedAt: rfc3339(t.FinishedAt.Time)}
				}
			}
			out = append(out, c)
		}
	}
	add(pod.Spec.InitContainers, pod.Status.InitContainerStatuses, true)
	add(pod.Spec.Containers, pod.Status.ContainerStatuses, false)
	return out
}

func containerState(cs *corev1.ContainerStatus) Status {
	switch {
	case cs.State.Running != nil:
		return Status{State: OK, Label: "Running"}
	case cs.State.Terminated != nil:
		t := cs.State.Terminated
		if t.ExitCode == 0 {
			return Status{State: Done, Label: "Completed", Reason: t.Reason}
		}
		return Status{State: Bad, Label: orDefault(t.Reason, "Error"), Reason: t.Reason,
			Message: fmt.Sprintf("exited with code %d", t.ExitCode)}
	case cs.State.Waiting != nil:
		w := cs.State.Waiting
		st := Progress
		if isBadWaiting(w.Reason) {
			st = Bad
		}
		return Status{State: st, Label: orDefault(w.Reason, "Waiting"), Reason: w.Reason, Message: w.Message}
	}
	return Status{State: Unknown, Label: "Waiting"}
}

func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func quantities(l corev1.ResourceList) Quantities {
	var q Quantities
	if v, ok := l[corev1.ResourceCPU]; ok {
		q.CPU = v.String()
	}
	if v, ok := l[corev1.ResourceMemory]; ok {
		q.Memory = v.String()
	}
	return q
}
