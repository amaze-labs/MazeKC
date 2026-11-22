// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func ids(cols []Column) string {
	var s []string
	for _, c := range cols {
		s = append(s, c.ID)
	}
	return strings.Join(s, ",")
}

func TestAge(t *testing.T) {
	cases := map[time.Duration]string{
		-time.Minute: "0s", 5 * time.Second: "5s", 41 * time.Minute: "41m", 12 * time.Hour: "12h",
		3 * 24 * time.Hour: "3d", 27 * 24 * time.Hour: "27d", 364 * 24 * time.Hour: "364d",
		2*365*24*time.Hour + 24*time.Hour: "2y",
	}
	for d, want := range cases {
		if got := Age(testNow.Add(-d), testNow); got != want {
			t.Errorf("Age(%v) = %q, want %q", d, got, want)
		}
	}
	if Age(time.Time{}, testNow) != "—" {
		t.Errorf("zero time must render as a dash")
	}
}

func TestColumnsPod(t *testing.T) {
	if got := ids(Columns(schema.GroupKind{Kind: "Pod"})); got != "ready,restarts,node,age" {
		t.Errorf("got %s", got)
	}
}

func TestColumnsPerKind(t *testing.T) {
	want := map[schema.GroupKind]string{
		{Group: "apps", Kind: "Deployment"}:           "ready,image,age",
		{Group: "apps", Kind: "StatefulSet"}:          "ready,age",
		{Group: "apps", Kind: "DaemonSet"}:            "ready,age",
		{Group: "batch", Kind: "Job"}:                 "completions,duration,age",
		{Group: "batch", Kind: "CronJob"}:             "schedule,lastRun,age",
		{Kind: "Service"}:                             "type,clusterIP,ports,age",
		{Group: "networking.k8s.io", Kind: "Ingress"}: "hosts,class,age",
		{Kind: "PersistentVolumeClaim"}:               "capacity,class,volume,age",
		{Kind: "PersistentVolume"}:                    "capacity,claim,age",
		{Kind: "Node"}:                                "roles,version,age",
		{Kind: "Namespace"}:                           "age",
		{Kind: "ConfigMap"}:                           "keys,age",
		{Kind: "Secret"}:                              "keys,age",
		{Group: "example.com", Kind: "Widget"}:        "age",
	}
	for gk, w := range want {
		if got := ids(Columns(gk)); got != w {
			t.Errorf("%v: got %s want %s", gk, got, w)
		}
	}
}

func TestCellsPod(t *testing.T) {
	p := pod(corev1.PodRunning, corev1.ContainerStatus{Name: "app", RestartCount: 14, State: waiting("CrashLoopBackOff")})
	c := Cells(p, testNow)
	if c["ready"] != "0/1" || c["restarts"] != "14" || c["node"] != "gpu-01" || c["age"] != "41m" {
		t.Errorf("cells = %v", c)
	}
}

func TestCellsEveryColumnPresent(t *testing.T) {
	list := []struct {
		gk schema.GroupKind
		o  runtime.Object
	}{
		{schema.GroupKind{Kind: "Pod"}, &corev1.Pod{}},
		{schema.GroupKind{Group: "apps", Kind: "Deployment"}, &appsv1.Deployment{}},
		{schema.GroupKind{Group: "apps", Kind: "StatefulSet"}, &appsv1.StatefulSet{}},
		{schema.GroupKind{Group: "apps", Kind: "DaemonSet"}, &appsv1.DaemonSet{}},
		{schema.GroupKind{Group: "batch", Kind: "Job"}, &batchv1.Job{}},
		{schema.GroupKind{Group: "batch", Kind: "CronJob"}, &batchv1.CronJob{}},
		{schema.GroupKind{Kind: "Service"}, &corev1.Service{}},
		{schema.GroupKind{Group: "networking.k8s.io", Kind: "Ingress"}, &networkingv1.Ingress{}},
		{schema.GroupKind{Kind: "PersistentVolumeClaim"}, &corev1.PersistentVolumeClaim{}},
		{schema.GroupKind{Kind: "PersistentVolume"}, &corev1.PersistentVolume{}},
		{schema.GroupKind{Kind: "Node"}, &corev1.Node{}},
		{schema.GroupKind{Kind: "Namespace"}, &corev1.Namespace{}},
		{schema.GroupKind{Kind: "ConfigMap"}, &corev1.ConfigMap{}},
		{schema.GroupKind{Kind: "Secret"}, &corev1.Secret{}},
	}
	for _, l := range list {
		cells := Cells(l.o, testNow)
		for _, col := range Columns(l.gk) {
			if _, ok := cells[col.ID]; !ok {
				t.Errorf("%v: cell %q missing", l.gk, col.ID)
			}
		}
	}
}

func TestCellsWorkloads(t *testing.T) {
	d := deploy(3, 3, 3, 2, 2)
	d.CreationTimestamp = ago(3 * 24 * time.Hour)
	d.Spec.Template.Spec.Containers = []corev1.Container{{Image: "registry.example.com/photo-ml:1.2"}, {Image: "sidecar:1"}}
	c := Cells(d, testNow)
	if c["ready"] != "2/3" || c["image"] != "registry.example.com/photo-ml:1.2 +1" || c["age"] != "3d" {
		t.Errorf("deployment cells = %v", c)
	}
	if c := Cells(ds(3, 3, 2), testNow); c["ready"] != "2/3" {
		t.Errorf("ds cells = %v", c)
	}
	if c := Cells(sts(3, 1), testNow); c["ready"] != "1/3" {
		t.Errorf("sts cells = %v", c)
	}
}

func TestCellsJobAndCron(t *testing.T) {
	j := &batchv1.Job{Spec: batchv1.JobSpec{Completions: ptr(int32(3))},
		Status: batchv1.JobStatus{Succeeded: 1, StartTime: ptr(ago(5 * time.Minute)), CompletionTime: ptr(ago(2 * time.Minute))}}
	c := Cells(j, testNow)
	if c["completions"] != "1/3" || c["duration"] != "3m" {
		t.Errorf("job cells = %v", c)
	}
	cj := &batchv1.CronJob{Spec: batchv1.CronJobSpec{Schedule: "*/5 * * * *"}, Status: batchv1.CronJobStatus{LastScheduleTime: ptr(ago(4 * time.Minute))}}
	c = Cells(cj, testNow)
	if c["schedule"] != "*/5 * * * *" || c["lastRun"] != "4m" {
		t.Errorf("cron cells = %v", c)
	}
	if Cells(&batchv1.CronJob{}, testNow)["lastRun"] != "—" {
		t.Errorf("never run must be a dash")
	}
}

func TestCellsNetworkAndStorage(t *testing.T) {
	svc := &corev1.Service{Spec: corev1.ServiceSpec{Type: corev1.ServiceTypeNodePort, ClusterIP: "10.43.0.10",
		Ports: []corev1.ServicePort{{Port: 80, Protocol: corev1.ProtocolTCP, NodePort: 30080}, {Port: 53, Protocol: corev1.ProtocolUDP}}}}
	c := Cells(svc, testNow)
	if c["type"] != "NodePort" || c["clusterIP"] != "10.43.0.10" || c["ports"] != "80:30080/TCP,53/UDP" {
		t.Errorf("svc cells = %v", c)
	}
	ing := &networkingv1.Ingress{Spec: networkingv1.IngressSpec{IngressClassName: ptr("traefik"),
		Rules: []networkingv1.IngressRule{{Host: "photos.example.com"}, {Host: "img.example.com"}}}}
	c = Cells(ing, testNow)
	if c["hosts"] != "photos.example.com,img.example.com" || c["class"] != "traefik" {
		t.Errorf("ingress cells = %v", c)
	}
	pvc := &corev1.PersistentVolumeClaim{Spec: corev1.PersistentVolumeClaimSpec{StorageClassName: ptr("fast"), VolumeName: "pv-1"},
		Status: corev1.PersistentVolumeClaimStatus{Capacity: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")}}}
	c = Cells(pvc, testNow)
	if c["capacity"] != "10Gi" || c["class"] != "fast" || c["volume"] != "pv-1" {
		t.Errorf("pvc cells = %v", c)
	}
	pv := &corev1.PersistentVolume{Spec: corev1.PersistentVolumeSpec{
		Capacity: corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("10Gi")},
		ClaimRef: &corev1.ObjectReference{Namespace: "media", Name: "photos"}}}
	c = Cells(pv, testNow)
	if c["capacity"] != "10Gi" || c["claim"] != "media/photos" {
		t.Errorf("pv cells = %v", c)
	}
}

func TestCellsNodeAndConfig(t *testing.T) {
	n := node(nc(corev1.NodeReady, corev1.ConditionTrue))
	n.Labels = map[string]string{"node-role.kubernetes.io/worker": "", "node-role.kubernetes.io/control-plane": ""}
	n.Status.NodeInfo.KubeletVersion = "v1.36.3"
	c := Cells(n, testNow)
	if c["roles"] != "control-plane,worker" || c["version"] != "v1.36.3" {
		t.Errorf("node cells = %v", c)
	}
	cm := &corev1.ConfigMap{Data: map[string]string{"a": "1"}, BinaryData: map[string][]byte{"b": nil}}
	if Cells(cm, testNow)["keys"] != "2" {
		t.Errorf("configmap keys")
	}
	sec := &corev1.Secret{Data: map[string][]byte{"a": nil, "b": nil, "c": nil}}
	if Cells(sec, testNow)["keys"] != "3" {
		t.Errorf("secret keys")
	}
}

func TestCellsGenericAge(t *testing.T) {
	u := widget(nil)
	u.SetCreationTimestamp(metav1.NewTime(testNow.Add(-27 * 24 * time.Hour)))
	c := Cells(u, testNow)
	if len(c) != 1 || c["age"] != "27d" {
		t.Errorf("cells = %v", c)
	}
}

func TestHintNonPod(t *testing.T) {
	d := deploy(3, 3, 3, 1, 1)
	d.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing, Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}
	if h := Hint(d, testNow); h != "ProgressDeadlineExceeded" {
		t.Errorf("hint = %q", h)
	}
	if h := Hint(deploy(3, 3, 3, 3, 3), testNow); h != "" {
		t.Errorf("healthy hint = %q", h)
	}
	p := pod(corev1.PodRunning, corev1.ContainerStatus{RestartCount: 1, State: waiting("CrashLoopBackOff")})
	if h := Hint(p, testNow); h != "1 restart" {
		t.Errorf("hint = %q", h)
	}
}
