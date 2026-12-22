// SPDX-License-Identifier: AGPL-3.0-or-later

package status

import (
	"encoding/json"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

func factByLabel(fs []Fact, label string) *Fact {
	for i := range fs {
		if fs[i].Label == label {
			return &fs[i]
		}
	}
	return nil
}

func TestBuiltinRef(t *testing.T) {
	cases := []struct {
		kind, ns, name string
		want           Ref
	}{
		{"ReplicaSet", "media", "photo-ml-5d", Ref{"apps", "v1", "replicasets", "ReplicaSet", "media", "photo-ml-5d"}},
		{"Node", "ignored", "gpu-01", Ref{"", "v1", "nodes", "Node", "", "gpu-01"}},
		{"Pod", "media", "p", Ref{"", "v1", "pods", "Pod", "media", "p"}},
		{"CronJob", "media", "nightly", Ref{"batch", "v1", "cronjobs", "CronJob", "media", "nightly"}},
		{"Ingress", "media", "i", Ref{"networking.k8s.io", "v1", "ingresses", "Ingress", "media", "i"}},
		{"PersistentVolume", "", "pv-1", Ref{"", "v1", "persistentvolumes", "PersistentVolume", "", "pv-1"}},
	}
	for _, c := range cases {
		got, ok := BuiltinRef(c.kind, c.ns, c.name)
		if !ok || got != c.want {
			t.Errorf("%s: got %+v ok=%v, want %+v", c.kind, got, ok, c.want)
		}
	}
	if _, ok := BuiltinRef("Widget", "ns", "w"); ok {
		t.Errorf("custom kinds are not built in")
	}
}

func TestRefJSON(t *testing.T) {
	b, _ := json.Marshal(Ref{Group: "apps", Version: "v1", Resource: "deployments", Kind: "Deployment", Name: "x"})
	if string(b) != `{"group":"apps","version":"v1","resource":"deployments","kind":"Deployment","name":"x"}` {
		t.Errorf("json = %s", b)
	}
	b, _ = json.Marshal(Fact{Label: "a", Value: "b"})
	if string(b) != `{"label":"a","value":"b"}` {
		t.Errorf("fact json = %s", b)
	}
}

func TestFactsPod(t *testing.T) {
	p := pod(corev1.PodRunning)
	p.Status.PodIP = "10.42.0.7"
	p.OwnerReferences = []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "photo-ml-5d", Controller: ptr(true)}}
	fs := Facts(p)
	n := factByLabel(fs, "Node")
	if n == nil || n.Value != "gpu-01" || n.Ref == nil || n.Ref.Resource != "nodes" {
		t.Errorf("node fact = %+v", n)
	}
	if f := factByLabel(fs, "Pod IP"); f == nil || f.Value != "10.42.0.7" {
		t.Errorf("pod ip fact = %+v", f)
	}
	o := factByLabel(fs, "Controlled by")
	if o == nil || o.Value != "ReplicaSet/photo-ml-5d" || o.Ref == nil || o.Ref.Resource != "replicasets" || o.Ref.Namespace != "media" {
		t.Errorf("owner fact = %+v", o)
	}
}

func TestFactsCustomOwnerHasNoRef(t *testing.T) {
	p := pod(corev1.PodRunning)
	p.OwnerReferences = []metav1.OwnerReference{{Kind: "Widget", Name: "w", Controller: ptr(true)}}
	o := factByLabel(Facts(p), "Controlled by")
	if o == nil || o.Ref != nil || o.Value != "Widget/w" {
		t.Errorf("owner fact = %+v", o)
	}
}

func TestFactsNoEmptyValues(t *testing.T) {
	objs := []runtime.Object{pod(corev1.PodPending), deploy(1, 1, 1, 1, 1), sts(1, 1), ds(1, 1, 1), node(), &corev1.Service{}, &corev1.Secret{}}
	for _, o := range objs {
		for _, f := range Facts(o) {
			if strings.TrimSpace(f.Value) == "" {
				t.Errorf("%T: empty fact %q", o, f.Label)
			}
		}
	}
}

func TestFactsDeployment(t *testing.T) {
	d := deploy(3, 3, 3, 2, 2)
	d.Spec.Strategy.Type = appsv1.RollingUpdateDeploymentStrategyType
	fs := Facts(d)
	if f := factByLabel(fs, "Replicas"); f == nil || !strings.Contains(f.Value, "3 desired") || !strings.Contains(f.Value, "2 ready") {
		t.Errorf("replicas = %+v", f)
	}
	if f := factByLabel(fs, "Strategy"); f == nil || f.Value != "RollingUpdate" {
		t.Errorf("strategy = %+v", f)
	}
}

func TestFactsPVCLinksVolume(t *testing.T) {
	pvc := &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Namespace: "media"}, Spec: corev1.PersistentVolumeClaimSpec{VolumeName: "pv-1"}}
	f := factByLabel(Facts(pvc), "Volume")
	if f == nil || f.Ref == nil || f.Ref.Resource != "persistentvolumes" || f.Ref.Namespace != "" {
		t.Errorf("volume fact = %+v", f)
	}
}

func TestFactsNode(t *testing.T) {
	n := node()
	n.Status.NodeInfo = corev1.NodeSystemInfo{KubeletVersion: "v1.36.3", OSImage: "Debian", Architecture: "arm64"}
	n.Status.Addresses = []corev1.NodeAddress{{Type: corev1.NodeInternalIP, Address: "10.0.0.11"}}
	fs := Facts(n)
	if f := factByLabel(fs, "Kubelet"); f == nil || f.Value != "v1.36.3" {
		t.Errorf("kubelet = %+v", f)
	}
	if f := factByLabel(fs, "Internal IP"); f == nil || f.Value != "10.0.0.11" {
		t.Errorf("ip = %+v", f)
	}
}

func TestConditionsNodePressureGood(t *testing.T) {
	n := node(nc(corev1.NodeReady, corev1.ConditionTrue), nc(corev1.NodeDiskPressure, corev1.ConditionFalse),
		nc(corev1.NodeMemoryPressure, corev1.ConditionTrue), nc(corev1.NodeNetworkUnavailable, corev1.ConditionFalse))
	got := map[string]bool{}
	for _, c := range Conditions(n) {
		got[c.Type] = c.Good
	}
	want := map[string]bool{"Ready": true, "DiskPressure": true, "MemoryPressure": false, "NetworkUnavailable": true}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s good=%v want %v", k, got[k], v)
		}
	}
}

func TestConditionsPodAndUnstructured(t *testing.T) {
	p := pod(corev1.PodRunning)
	p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionFalse, Reason: "ContainersNotReady", Message: "x"}}
	cs := Conditions(p)
	if len(cs) != 1 || cs[0].Good || cs[0].Reason != "ContainersNotReady" || cs[0].Status != "False" {
		t.Errorf("conditions = %+v", cs)
	}
	u := widget(map[string]any{"conditions": []any{cond("Ready", "True", "")}})
	cs = Conditions(u)
	if len(cs) != 1 || !cs[0].Good {
		t.Errorf("unstructured conditions = %+v", cs)
	}
	if len(Conditions(&corev1.ConfigMap{})) != 0 || len(Conditions(&corev1.Secret{})) != 0 {
		t.Errorf("configmap has no conditions")
	}
}

func TestConditionsGoodWhenFalse(t *testing.T) {
	for typ, want := range map[string]struct{ whenTrue, whenFalse bool }{
		"Ready":                             {true, false},
		"NamespaceDeletionContentFailure":   {false, true},
		"NamespaceDeletionDiscoveryFailure": {false, true},
		"NamespaceContentRemaining":         {false, true},
		"NamespaceFinalizersRemaining":      {false, true},
		"DisruptionTarget":                  {false, true},
		"PodResizePending":                  {false, true},
		"ScalingLimited":                    {false, true},
		"NonStructuralSchema":               {false, true},
		"Terminating":                       {false, true},
		"Suspended":                         {true, true}, // a choice, not a fault
		"Issuing":                           {true, true},
		"PodResizeInProgress":               {true, true},
	} {
		cs := Conditions(widget(map[string]any{"conditions": []any{cond(typ, "True", ""), cond(typ, "False", ""), cond(typ, "Unknown", "")}}))
		if cs[0].Good != want.whenTrue || cs[1].Good != want.whenFalse || cs[2].Good {
			t.Errorf("%s: True good=%v, False good=%v, Unknown good=%v", typ, cs[0].Good, cs[1].Good, cs[2].Good)
		}
	}
}
