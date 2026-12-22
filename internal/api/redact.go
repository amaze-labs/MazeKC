// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"
)

// lastApplied holds the whole object as last applied by kubectl: for a
// Secret, its data in clear.
const lastApplied = "kubectl.kubernetes.io/last-applied-configuration"

// wranglerApplied is the same for what k3s and Rancher apply, compressed.
const wranglerApplied = "objectset.rio.cattle.io/applied"

// holdsApplied reports whether a Secret's annotation keeps a copy of the
// Secret, values included: one of the known names, any tool's own
// "last-applied" one, or a JSON object with data or stringData.
func holdsApplied(name string, value any) bool {
	if name == wranglerApplied || strings.Contains(name, "last-applied") {
		return true
	}
	s, _ := value.(string)
	var copied struct {
		Data       json.RawMessage `json:"data"`
		StringData json.RawMessage `json:"stringData"`
	}
	return json.Unmarshal([]byte(s), &copied) == nil && (copied.Data != nil || copied.StringData != nil)
}

// redact prepares an object for a response, in place. It is the one place
// where objects are cleaned before they leave the server:
//   - managedFields are dropped from every object;
//   - for a Secret, every data and stringData value becomes
//     "<redacted: N bytes>" (N = decoded length for data, raw length for
//     stringData) and the annotations where kubectl and other tools keep
//     the object they applied, values included, are removed (holdsApplied).
//
// kind is the kind the caller resolved for the object; the object is a
// Secret when either kind or its own "kind" field says so, so an object
// whose map lacks the field is still redacted. Kinds named Secret in any API
// group are treated as Secrets.
func redact(obj map[string]any, kind string) {
	md, _ := obj["metadata"].(map[string]any)
	if md != nil {
		delete(md, "managedFields")
	}
	if own, _ := obj["kind"].(string); own != "Secret" && kind != "Secret" {
		return
	}
	if md != nil {
		if ann, ok := md["annotations"].(map[string]any); ok {
			maps.DeleteFunc(ann, holdsApplied)
		}
	}
	if data, ok := obj["data"].(map[string]any); ok {
		for k, v := range data {
			data[k] = redacted(dataBytes(v))
		}
	} else if _, present := obj["data"]; present && obj["data"] != nil {
		obj["data"] = "<redacted>"
	}
	if sd, ok := obj["stringData"].(map[string]any); ok {
		for k, v := range sd {
			s, _ := v.(string)
			sd[k] = redacted(len(s))
		}
	} else if _, present := obj["stringData"]; present && obj["stringData"] != nil {
		obj["stringData"] = "<redacted>"
	}
}

func redacted(n int) string { return fmt.Sprintf("<redacted: %d bytes>", n) }

// dataBytes is the decoded length of a Secret data value (base64 in JSON),
// or its raw length if it is not valid base64.
func dataBytes(v any) int {
	s, _ := v.(string)
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return len(b)
	}
	return len(s)
}

// SecretKey is one key of a Secret with the size of its value.
type SecretKey struct {
	Name  string `json:"name"`
	Bytes int    `json:"bytes"`
}

// SecretInfo is the detail's secret block.
type SecretInfo struct {
	Keys       []SecretKey `json:"keys"`
	Revealable bool        `json:"revealable"`
}

// secretKeys lists the keys of a Secret map (before redaction), sorted.
func secretKeys(obj map[string]any) []SecretKey {
	keys := []SecretKey{}
	seen := map[string]bool{}
	if data, ok := obj["data"].(map[string]any); ok {
		for k, v := range data {
			keys = append(keys, SecretKey{Name: k, Bytes: dataBytes(v)})
			seen[k] = true
		}
	}
	if sd, ok := obj["stringData"].(map[string]any); ok {
		for k, v := range sd {
			if !seen[k] {
				s, _ := v.(string)
				keys = append(keys, SecretKey{Name: k, Bytes: len(s)})
			}
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Name < keys[j].Name })
	return keys
}

// secretValue returns the value of key in a Secret map, as bytes.
func secretValue(obj map[string]any, key string) ([]byte, bool) {
	if sd, ok := obj["stringData"].(map[string]any); ok {
		if v, ok := sd[key].(string); ok {
			return []byte(v), true
		}
	}
	if data, ok := obj["data"].(map[string]any); ok {
		if v, ok := data[key].(string); ok {
			b, err := base64.StdEncoding.DecodeString(v)
			if err != nil {
				return nil, false
			}
			return b, true
		}
	}
	return nil, false
}

// Revealed is the reveal endpoint's answer. A value that is not valid UTF-8
// (a keystore, a DER certificate) is sent base64-encoded, with Encoding
// "base64", rather than mangled by the JSON encoder.
type Revealed struct {
	Value    string `json:"value"`
	Encoding string `json:"encoding,omitempty"`
}

func revealed(b []byte) Revealed {
	if utf8.Valid(b) {
		return Revealed{Value: string(b)}
	}
	return Revealed{Value: base64.StdEncoding.EncodeToString(b), Encoding: "base64"}
}

// handleReveal: GET /api/clusters/{c}/r/core/v1/secrets/{ns}/{name}/reveal?key=
// One value, only when secrets.revealValues is on, never cached.
func (a *API) handleReveal(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !a.secrets.RevealValues {
		writeError(w, http.StatusForbidden, "revealing secret values is disabled")
		return
	}
	c := a.clusterParam(w, r)
	if c == nil {
		return
	}
	ns, name, key := r.PathValue("ns"), r.PathValue("name"), r.URL.Query().Get("key")
	if !validNamespace(ns) || !validName(name) {
		writeError(w, http.StatusBadRequest, "invalid namespace or name")
		return
	}
	if !secretKeyRE.MatchString(key) {
		writeError(w, http.StatusBadRequest, "invalid key")
		return
	}
	obj, err := c.GetObject(r.Context(), gvrSecrets, ns, name)
	if err != nil {
		a.fail(w, c, err)
		return
	}
	m, err := objectMap(obj)
	if err != nil {
		a.fail(w, c, err)
		return
	}
	if kind, _ := m["kind"].(string); kind != "" && kind != "Secret" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	v, ok := secretValue(m, key)
	if !ok {
		writeError(w, http.StatusNotFound, "no such key")
		return
	}
	a.log.Info("secret value revealed", "cluster", c.Name(), "namespace", ns, "secret", name, "key", key)
	writeJSON(w, http.StatusOK, revealed(v))
}
