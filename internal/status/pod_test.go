// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func waiting(reason string) corev1.ContainerState {
	return corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason, Message: "msg"}}
}

func pod(phase corev1.PodPhase, cs ...corev1.ContainerStatus) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "photo-ml-0", Namespace: "media", CreationTimestamp: ago(41 * time.Minute)},
		Spec:       corev1.PodSpec{NodeName: "gpu-01", Containers: []corev1.Container{{Name: "app", Image: "registry.example.com/photo-ml:1.2"}}},
		Status:     corev1.PodStatus{Phase: phase, ContainerStatuses: cs},
	}
}

func readyCond(status corev1.ConditionStatus, since time.Duration) corev1.PodCondition {
	return corev1.PodCondition{Type: corev1.PodReady, Status: status, LastTransitionTime: ago(since)}
}

func TestPodCrashLoop(t *testing.T) {
	p := pod(corev1.PodRunning, corev1.ContainerStatus{
		Name: "app", RestartCount: 14, State: waiting("CrashLoopBackOff"),
		LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Error", ExitCode: 1}},
	})
	s := Of(p, testNow)
	expect(t, s, Bad, "CrashLoopBackOff")
	if h := Hint(p, testNow); h != "14 restarts" {
		t.Errorf("hint = %q", h)
	}
}

func TestPodOOMWaiting(t *testing.T) {
	p := pod(corev1.PodRunning, corev1.ContainerStatus{
		Name: "app", RestartCount: 3, State: waiting("CrashLoopBackOff"),
		LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137}},
	})
	expect(t, Of(p, testNow), Bad, "OOMKilled")
}

func TestPodTerminatedBetweenRestarts(t *testing.T) {
	p := pod(corev1.PodRunning, corev1.ContainerStatus{
		Name: "app", RestartCount: 4,
		State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137}},
	})
	expect(t, Of(p, testNow), Bad, "OOMKilled")
	if h := Hint(p, testNow); h != "4 restarts" {
		t.Errorf("hint = %q", h)
	}
	// A clean exit of one container of a Running pod is not a failure.
	p = pod(corev1.PodRunning, corev1.ContainerStatus{
		Name: "app", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Completed", ExitCode: 0}},
	})
	if s := Of(p, testNow); s.State == Bad {
		t.Errorf("exit 0 flagged bad: %+v", s)
	}
}

func TestPodImagePull(t *testing.T) {
	for _, r := range []string{"ImagePullBackOff", "ErrImagePull", "CreateContainerConfigError"} {
		p := pod(corev1.PodPending, corev1.ContainerStatus{Name: "app", State: waiting(r)})
		expect(t, Of(p, testNow), Bad, r)
	}
}

func TestPodContainerCreating(t *testing.T) {
	p := pod(corev1.PodPending, corev1.ContainerStatus{Name: "app", State: waiting("ContainerCreating")})
	expect(t, Of(p, testNow), Progress, "ContainerCreating")
}

func TestPodInitRunning(t *testing.T) {
	p := pod(corev1.PodPending, corev1.ContainerStatus{Name: "app", State: waiting("PodInitializing")})
	p.Spec.InitContainers = []corev1.Container{{Name: "i1"}, {Name: "i2"}}
	p.Status.InitContainerStatuses = []corev1.ContainerStatus{
		{Name: "i1", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed"}}},
		{Name: "i2", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
	}
	expect(t, Of(p, testNow), Progress, "Init:1/2")
}

func TestPodInitSidecarStarted(t *testing.T) {
	// A native sidecar (an init container with restartPolicy Always) never
	// terminates: once started it no longer holds initialisation back.
	always := corev1.ContainerRestartPolicyAlways
	p := pod(corev1.PodPending, corev1.ContainerStatus{Name: "app", State: waiting("ContainerCreating")})
	p.Spec.InitContainers = []corev1.Container{{Name: "migrate"}, {Name: "proxy", RestartPolicy: &always}}
	p.Status.InitContainerStatuses = []corev1.ContainerStatus{
		{Name: "migrate", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed"}}},
		{Name: "proxy", Started: ptr(true), State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
	}
	expect(t, Of(p, testNow), Progress, "ContainerCreating")

	// Running but its startup probe has not passed yet: not done.
	p.Status.InitContainerStatuses[1].Started = ptr(false)
	expect(t, Of(p, testNow), Progress, "Init:1/2")

	// No started flag reported: running is enough.
	p.Status.InitContainerStatuses[1].Started = nil
	expect(t, Of(p, testNow), Progress, "ContainerCreating")

	// Still waiting to start: not done.
	p.Status.InitContainerStatuses[1].State = corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "PodInitializing"}}
	expect(t, Of(p, testNow), Progress, "Init:1/2")
}

func TestPodInitFailed(t *testing.T) {
	p := pod(corev1.PodPending)
	p.Spec.InitContainers = []corev1.Container{{Name: "i1"}}
	p.Status.InitContainerStatuses = []corev1.ContainerStatus{
		{Name: "i1", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 2, Reason: "Error"}}},
	}
	expect(t, Of(p, testNow), Bad, "Init:Error")
}

func TestPodNotReadyAfter2m(t *testing.T) {
	p := pod(corev1.PodRunning, corev1.ContainerStatus{Name: "app", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}})
	p.Status.Conditions = []corev1.PodCondition{readyCond(corev1.ConditionFalse, 3*time.Minute)}
	expect(t, Of(p, testNow), Bad, "Not ready")
}

func TestPodNotReadyFresh(t *testing.T) {
	p := pod(corev1.PodRunning, corev1.ContainerStatus{Name: "app", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}})
	p.Status.Conditions = []corev1.PodCondition{readyCond(corev1.ConditionFalse, 30*time.Second)}
	expect(t, Of(p, testNow), Progress, "Not ready")
}

func TestPodRunningReady(t *testing.T) {
	p := pod(corev1.PodRunning, corev1.ContainerStatus{Name: "app", Ready: true, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}})
	p.Status.Conditions = []corev1.PodCondition{readyCond(corev1.ConditionTrue, time.Hour)}
	expect(t, Of(p, testNow), OK, "Running")
}

func TestPodPendingUnschedulable(t *testing.T) {
	p := pod(corev1.PodPending)
	p.Spec.NodeName = ""
	p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: "Unschedulable", Message: "0/3 nodes are available"}}
	s := Of(p, testNow)
	expect(t, s, Warn, "Pending")
	if s.Reason != "Unschedulable" || s.Message == "" {
		t.Errorf("reason/message = %q/%q", s.Reason, s.Message)
	}
	if h := Hint(p, testNow); h != "Unschedulable" {
		t.Errorf("hint = %q", h)
	}
}

func TestPodSucceeded(t *testing.T) {
	expect(t, Of(pod(corev1.PodSucceeded), testNow), Done, "Completed")
}

func TestPodFailed(t *testing.T) {
	p := pod(corev1.PodFailed)
	p.Status.Reason = "Evicted"
	expect(t, Of(p, testNow), Bad, "Evicted")
	expect(t, Of(pod(corev1.PodFailed), testNow), Bad, "Error")
}

func TestPodTerminating(t *testing.T) {
	p := pod(corev1.PodRunning)
	p.DeletionTimestamp = ptr(ago(10 * time.Second))
	expect(t, Of(p, testNow), Progress, "Terminating")
}

func TestPodNodeLost(t *testing.T) {
	p := pod(corev1.PodRunning)
	p.Status.Reason = "NodeLost"
	s := Of(p, testNow)
	expect(t, s, Warn, "Unknown")
	if s.Reason != "NodeLost" {
		t.Errorf("reason = %q", s.Reason)
	}
}

func TestContainers(t *testing.T) {
	p := pod(corev1.PodRunning, corev1.ContainerStatus{
		Name: "app", Ready: false, RestartCount: 5, State: waiting("CrashLoopBackOff"),
		LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
			Reason: "OOMKilled", ExitCode: 137, StartedAt: ago(10 * time.Minute), FinishedAt: ago(9 * time.Minute),
		}},
	})
	p.Spec.Containers[0].Resources = corev1.ResourceRequirements{
		Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m")},
		Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("2Gi")},
	}
	p.Spec.InitContainers = []corev1.Container{{Name: "setup", Image: "busybox"}}
	p.Status.InitContainerStatuses = []corev1.ContainerStatus{{Name: "setup", Ready: true,
		State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Completed"}}}}

	cs := Containers(p, testNow)
	if len(cs) != 2 || cs[0].Name != "setup" || !cs[0].Init || cs[1].Init {
		t.Fatalf("containers = %+v", cs)
	}
	expect(t, Status{State: cs[0].State.State, Label: cs[0].State.Label}, Done, "Completed")
	c := cs[1]
	expect(t, c.State, Bad, "CrashLoopBackOff")
	if c.Restarts != 5 || c.Image != "registry.example.com/photo-ml:1.2" {
		t.Errorf("container = %+v", c)
	}
	if c.Requests.CPU != "500m" || c.Requests.Memory != "" || c.Limits.Memory != "2Gi" || c.Limits.CPU != "" {
		t.Errorf("quantities = %+v %+v", c.Requests, c.Limits)
	}
	lt := c.LastTermination
	if lt == nil || lt.Reason != "OOMKilled" || lt.ExitCode != 137 || lt.StartedAt == "" || lt.FinishedAt == "" {
		t.Errorf("lastTermination = %+v", lt)
	}
}

func TestPodUnschedulableWithInitContainers(t *testing.T) {
	p := pod(corev1.PodPending)
	p.Spec.NodeName = ""
	p.Spec.InitContainers = []corev1.Container{{Name: "i1"}, {Name: "i2"}}
	p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodScheduled, Status: corev1.ConditionFalse, Reason: "Unschedulable"}}
	s := Of(p, testNow)
	expect(t, s, Warn, "Pending")
	if s.Reason != "Unschedulable" {
		t.Errorf("reason = %q", s.Reason)
	}
}

func TestRestartsCountSidecars(t *testing.T) {
	always := corev1.ContainerRestartPolicyAlways
	p := &corev1.Pod{
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{Name: "migrate"}, {Name: "proxy", RestartPolicy: &always}},
			Containers:     []corev1.Container{{Name: "main"}},
		},
		Status: corev1.PodStatus{
			InitContainerStatuses: []corev1.ContainerStatus{{Name: "migrate", RestartCount: 1}, {Name: "proxy", RestartCount: 7}},
			ContainerStatuses:     []corev1.ContainerStatus{{Name: "main", RestartCount: 2}},
		},
	}
	if got := Cells(p, testNow)["restarts"]; got != "9" {
		t.Errorf("restarts = %s, want 9: the sidecar's and the container's, not the init container's", got)
	}
	cs := Containers(p, testNow)
	if cs[0].Sidecar || !cs[1].Sidecar || cs[2].Sidecar {
		t.Errorf("sidecar flags = %v %v %v", cs[0].Sidecar, cs[1].Sidecar, cs[2].Sidecar)
	}
}
