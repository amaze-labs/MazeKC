// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
)

// The objects below are invented.

func owner(apiVersion, kind, name, uid string) []metav1.OwnerReference {
	return []metav1.OwnerReference{{APIVersion: apiVersion, Kind: kind, Name: name, UID: types.UID(uid), Controller: new(true)}}
}

func failedPod(ns, name string, owners []metav1.OwnerReference, labels map[string]string) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, UID: types.UID("uid-" + name), CreationTimestamp: ago(time.Hour),
			OwnerReferences: owners, Labels: labels},
		Spec:   corev1.PodSpec{Containers: []corev1.Container{{Name: "main", Image: "registry.example.com/tools/feed:1"}}},
		Status: corev1.PodStatus{Phase: corev1.PodFailed, Reason: "Error"},
	}
}

// feedSync is a CronJob whose newest Job failed, with its failed pod, plus a
// crash-looping Deployment pod, a StatefulSet stuck on a pod that never
// becomes ready, and a pending pod nobody owns.
func feedSync() []runtime.Object {
	cron := &batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{Namespace: "tools", Name: "feed-sync", UID: "uid-cron", CreationTimestamp: ago(48 * time.Hour)},
		Spec:       batchv1.CronJobSpec{Schedule: "* * * * *"},
		// Every minute: the schedule rule alone would say "Scheduled".
		Status: batchv1.CronJobStatus{LastScheduleTime: new(ago(20 * time.Second))},
	}
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Namespace: "tools", Name: "feed-sync-101", UID: "uid-job-101", CreationTimestamp: ago(time.Minute),
			OwnerReferences: owner("batch/v1", "CronJob", "feed-sync", "uid-cron")},
		Status: batchv1.JobStatus{StartTime: new(ago(time.Minute)), Conditions: []batchv1.JobCondition{
			{Type: batchv1.JobFailed, Status: corev1.ConditionTrue, Reason: "BackoffLimitExceeded", LastTransitionTime: ago(30 * time.Second)}}},
	}
	jobPod := failedPod("tools", "feed-sync-101-x7k2p", owner("batch/v1", "Job", "feed-sync-101", "uid-job-101"), nil)
	deploy := unavailableDeployment() // photo-ml/trainer
	rsPod := crashPod()               // owned by ReplicaSet trainer-7d9f
	rsPod.Labels = map[string]string{"app": "trainer", appsv1.DefaultDeploymentUniqueLabelKey: "7d9f"}
	sts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Namespace: "search", Name: "indexer", UID: "uid-sts", Generation: 1, CreationTimestamp: ago(2 * time.Hour)},
		Spec:       appsv1.StatefulSetSpec{Replicas: new(int32(2))},
		Status: appsv1.StatefulSetStatus{ObservedGeneration: 1, Replicas: 1, ReadyReplicas: 0, CurrentReplicas: 1,
			CurrentRevision: "indexer-1", UpdateRevision: "indexer-1"},
	}
	stsPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "search", Name: "indexer-0", UID: "uid-indexer-0", CreationTimestamp: ago(time.Hour),
			OwnerReferences: owner("apps/v1", "StatefulSet", "indexer", "uid-sts")},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "indexer", Image: "registry.example.com/search/indexer:2"}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, StartTime: new(ago(time.Hour)),
			Conditions:        []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionFalse, LastTransitionTime: ago(50 * time.Minute)}},
			ContainerStatuses: []corev1.ContainerStatus{{Name: "indexer", State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}}},
	}
	return []runtime.Object{cron, job, jobPod, deploy, rsPod, sts, stsPod, pendingPod()}
}

type jsonAttention struct {
	Items []struct {
		Cluster string     `json:"cluster"`
		Ref     jsonRef    `json:"ref"`
		Status  jsonStatus `json:"status"`
		Pods    int        `json:"pods"`
		Jobs    int        `json:"jobs"`
	} `json:"items"`
}

// M3 (with M1 and M2): one row per cause. The failed Job and its pod fold
// into the CronJob, the crash-looping pod into its Deployment, the stuck pod
// into its StatefulSet; the cluster's issue count counts causes.
func TestAttentionOneRowPerCause(t *testing.T) {
	a, _ := fixture{kube: feedSync()}.start(t)
	var body jsonAttention
	rec := get(t, a, "/api/attention", 200, &body)
	got := map[string]string{}
	for _, it := range body.Items {
		got[it.Ref.Kind+"/"+it.Ref.Name] = it.Status.State + " " + it.Status.Label
		switch it.Ref.Kind + "/" + it.Ref.Name {
		case "CronJob/feed-sync":
			if it.Jobs != 1 || it.Pods != 1 {
				t.Errorf("feed-sync folded %d jobs, %d pods; want 1, 1", it.Jobs, it.Pods)
			}
		case "Deployment/trainer", "StatefulSet/indexer":
			if it.Pods != 1 || it.Jobs != 0 {
				t.Errorf("%s folded %d pods, %d jobs; want 1, 0", it.Ref.Name, it.Pods, it.Jobs)
			}
		}
	}
	want := map[string]string{
		"CronJob/feed-sync":   "bad Last run failed",
		"Deployment/trainer":  "bad Unavailable",
		"StatefulSet/indexer": "bad Unavailable",
		"Pod/indexer-0":       "warn Pending", // photo-ml/indexer-0, owned by nobody
	}
	if len(got) != len(want) {
		t.Fatalf("attention = %v\nwant %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if strings.Contains(rec.Body.String(), `"pods":0`) || strings.Contains(rec.Body.String(), `"jobs":0`) {
		t.Errorf("zero counts sent: %s", rec.Body.String())
	}

	var clusters struct {
		Clusters []jsonSummary `json:"clusters"`
	}
	get(t, a, "/api/clusters", 200, &clusters)
	if n := clusters.Clusters[0].Issues; n != 4 {
		t.Fatalf("issues = %d, want 4 causes", n)
	}
	// Per-kind counts still count every object.
	var kinds struct {
		Kinds []struct {
			Resource string `json:"resource"`
			Issues   *int   `json:"issues"`
		} `json:"kinds"`
	}
	get(t, a, "/api/clusters/homelab/kinds", 200, &kinds)
	for _, k := range kinds.Kinds {
		if k.Resource == "pods" && (k.Issues == nil || *k.Issues != 4) {
			t.Fatalf("pods issues = %v, want 4", k.Issues)
		}
	}
}

// M1 and M2 reach the lists and details too.
func TestOwnedStatusInListsAndDetails(t *testing.T) {
	a, _ := fixture{kube: feedSync()}.start(t)
	var list struct {
		Items []struct {
			Name   string     `json:"name"`
			Status jsonStatus `json:"status"`
			Hint   string     `json:"hint"`
		} `json:"items"`
	}
	get(t, a, "/api/clusters/homelab/r/apps/v1/statefulsets?namespace=search", 200, &list)
	if len(list.Items) != 1 || list.Items[0].Status.State != "bad" || list.Items[0].Hint != "ScaleUpBlocked" {
		t.Fatalf("statefulsets = %+v", list.Items)
	}
	var d jsonDetail
	get(t, a, "/api/clusters/homelab/r/batch/v1/cronjobs/tools/feed-sync", 200, &d)
	if d.Status.State != "bad" || d.Status.Label != "Last run failed" {
		t.Fatalf("cronjob detail status = %+v", d.Status)
	}
}

// A StatefulSet or DaemonSet has no condition that dates its failure: its
// longest-failing pod does, not the age of the object.
func TestAttentionSinceFromTheFailingPods(t *testing.T) {
	ds := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Namespace: "tools", Name: "agent", UID: "uid-ds", Generation: 1, CreationTimestamp: ago(90 * 24 * time.Hour)},
		Status:     appsv1.DaemonSetStatus{ObservedGeneration: 1, DesiredNumberScheduled: 3, CurrentNumberScheduled: 3, UpdatedNumberScheduled: 3, NumberReady: 1},
	}
	pod := func(name string, ready corev1.ConditionStatus, since time.Duration) *corev1.Pod {
		return &corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Namespace: "tools", Name: name, UID: types.UID("uid-" + name), CreationTimestamp: ago(80 * 24 * time.Hour),
				OwnerReferences: owner("apps/v1", "DaemonSet", "agent", "uid-ds")},
			Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "agent", Image: "registry.example.com/tools/agent:1"}}},
			Status: corev1.PodStatus{Phase: corev1.PodRunning,
				Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: ready, LastTransitionTime: ago(since)}}},
		}
	}
	a, _ := fixture{kube: append(feedSync(), ds,
		pod("agent-a", corev1.ConditionTrue, 70*24*time.Hour), pod("agent-b", corev1.ConditionFalse, 20*time.Minute),
		pod("agent-c", corev1.ConditionFalse, 5*time.Minute))}.start(t)
	var body struct {
		Items []struct {
			Ref   jsonRef   `json:"ref"`
			Since time.Time `json:"since"`
		} `json:"items"`
	}
	get(t, a, "/api/attention", 200, &body)
	want := map[string]time.Time{"DaemonSet/agent": ago(20 * time.Minute).Time, "StatefulSet/indexer": ago(50 * time.Minute).Time}
	for _, it := range body.Items {
		if w, ok := want[it.Ref.Kind+"/"+it.Ref.Name]; ok {
			delete(want, it.Ref.Kind+"/"+it.Ref.Name)
			if d := it.Since.Sub(w).Abs(); d > time.Minute {
				t.Errorf("%s since %v, want %v", it.Ref.Name, it.Since, w)
			}
		}
	}
	if len(want) != 0 {
		t.Errorf("not listed: %v", want)
	}
}
