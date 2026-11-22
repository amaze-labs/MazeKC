// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	k8stesting "k8s.io/client-go/testing"
)

// refuseGet answers every get with 403, as the kubemaze-reader role does
// (it grants list and watch, and get only on pods/log).
func refuseGet(f interface {
	PrependReactor(verb, resource string, reaction k8stesting.ReactionFunc)
}) {
	f.PrependReactor("get", "*", func(a k8stesting.Action) (bool, runtime.Object, error) {
		if a.GetSubresource() == "log" {
			return false, nil, nil
		}
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: a.GetResource().Group, Resource: a.GetResource().Resource},
			"", errors.New("get is not granted"))
	})
}

// I1: every screen works with list and watch only: pod detail (owners walk
// Pod → ReplicaSet → Deployment), deployment, CRD and Secret details, and
// reveal.
func TestDetailsWorkWithoutGet(t *testing.T) {
	w := &unstructured.Unstructured{}
	w.SetAPIVersion("example.com/v1")
	w.SetKind("Widget")
	w.SetNamespace("photo-ml")
	w.SetName("gizmo-1")
	fx := fixture{
		reveal: true,
		dyn:    append(seedDynamic(), w),
		prep: func(f fakes) {
			refuseGet(f.kube)
			refuseGet(f.dyn)
		},
	}
	a, _ := fx.start(t)

	var d jsonDetail
	get(t, a, "/api/clusters/homelab/r/core/v1/pods/photo-ml/trainer-7d9f-abcde", 200, &d)
	if len(d.Owners) != 2 || d.Owners[0].Name != "trainer-7d9f" || d.Owners[1].Kind != "Deployment" || d.Owners[1].Name != "trainer" {
		t.Fatalf("owners without get = %+v", d.Owners)
	}
	get(t, a, "/api/clusters/homelab/r/apps/v1/deployments/photo-ml/trainer", 200, &d)
	if d.Ref.Kind != "Deployment" {
		t.Fatalf("deployment detail = %+v", d.Ref)
	}
	get(t, a, "/api/clusters/homelab/r/apps/v1/replicasets/photo-ml/trainer-7d9f", 200, &d)
	get(t, a, "/api/clusters/homelab/r/example.com/v1/widgets/photo-ml/gizmo-1", 200, &d)
	if d.Ref.Kind != "Widget" {
		t.Fatalf("widget detail = %+v", d.Ref)
	}
	get(t, a, "/api/clusters/homelab/r/example.com/v1/widgets/photo-ml/gizmo-2", 404, nil)
	rec := get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/trainer-token", 200, &d)
	if strings.Contains(rec.Body.String(), testSecretValue) || d.Secret == nil || len(d.Secret.Keys) != 2 {
		t.Fatalf("secret detail without get = %s", rec.Body.String())
	}
	var v struct {
		Value string `json:"value"`
	}
	get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/trainer-token/reveal?key=token", 200, &v)
	if v.Value != testSecretValue {
		t.Fatalf("reveal without get = %q", v.Value)
	}
}
