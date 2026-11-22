// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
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
