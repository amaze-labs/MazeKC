// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"encoding/base64"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// M10: a value that is not UTF-8 comes back base64-encoded and says so; a
// text value comes back as is, without an encoding.
func TestRevealBinaryValueIsBase64(t *testing.T) {
	binary := []byte{0x30, 0x82, 0xff, 0xfe, 0x00, 0x01} // a DER-ish blob, invented
	ks := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: "photo-ml", Name: "keystore", CreationTimestamp: ago(time.Hour)},
		Data:       map[string][]byte{"store.p12": binary, "note": []byte("plain text ✓")},
	}
	a, _ := fixture{reveal: true, dyn: append(seedDynamic(), []runtime.Object{ks}...)}.start(t)
	var v struct {
		Value    string  `json:"value"`
		Encoding *string `json:"encoding"`
	}
	get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/keystore/reveal?key=store.p12", 200, &v)
	if v.Encoding == nil || *v.Encoding != "base64" || v.Value != base64.StdEncoding.EncodeToString(binary) {
		t.Fatalf("binary reveal = %q, encoding %v", v.Value, v.Encoding)
	}
	v.Encoding = nil
	get(t, a, "/api/clusters/homelab/r/core/v1/secrets/photo-ml/keystore/reveal?key=note", 200, &v)
	if v.Encoding != nil || v.Value != "plain text ✓" {
		t.Fatalf("text reveal = %q, encoding %v", v.Value, v.Encoding)
	}
}
