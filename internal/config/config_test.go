// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadValid(t *testing.T) {
	t.Setenv("KC_DIR", "/etc/mazekc/kubeconfigs")
	cfg, err := Load(writeConfig(t, `
clusters:
  - name: homelab
    kubeconfig: ${KC_DIR}/homelab.yaml
    context: homelab-admin
    color: "#7b61ff"
  - name: here
    inCluster: true
secrets:
  revealValues: true
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != ":8080" {
		t.Errorf("Listen = %q, want default :8080", cfg.Listen)
	}
	if len(cfg.Clusters) != 2 {
		t.Fatalf("got %d clusters, want 2", len(cfg.Clusters))
	}
	a, b := cfg.Clusters[0], cfg.Clusters[1]
	if a.Kubeconfig != "/etc/mazekc/kubeconfigs/homelab.yaml" || a.Context != "homelab-admin" || a.Color != "#7b61ff" {
		t.Errorf("cluster 0 = %+v", a)
	}
	if !b.InCluster || b.Color != "#8b93a7" {
		t.Errorf("cluster 1 = %+v, want inCluster with default color", b)
	}
	if !cfg.Secrets.RevealValues {
		t.Error("RevealValues = false, want true")
	}
}

func TestLoadSecretsDefaultOff(t *testing.T) {
	cfg, err := Load(writeConfig(t, "clusters:\n  - name: a\n    inCluster: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Secrets.RevealValues {
		t.Error("RevealValues must default to false")
	}
}

func TestLoadRejectsUnknownKey(t *testing.T) {
	_, err := Load(writeConfig(t, "clusterz:\n  - name: a\n"))
	if err == nil || !strings.Contains(err.Error(), "clusterz") {
		t.Fatalf("err = %v, want one naming clusterz", err)
	}
}

// A second YAML document would be ignored, unknown keys and all: refuse it.
func TestLoadRejectsSecondDocument(t *testing.T) {
	for name, second := range map[string]string{
		"unknown key": "clusterz: []\n",
		"reveal":      "secrets: {revealValues: true}\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeConfig(t, "---\nclusters:\n  - name: a\n    inCluster: true\n---\n"+second))
			if err == nil || !strings.Contains(err.Error(), "one YAML document") {
				t.Fatalf("err = %v, want a single-document error", err)
			}
		})
	}
}

func TestLoadRejectsBadName(t *testing.T) {
	_, err := Load(writeConfig(t, "clusters:\n  - name: Home\n    inCluster: true\n"))
	if err == nil || !strings.Contains(err.Error(), "Home") {
		t.Fatalf("err = %v, want one naming Home", err)
	}
}

func TestLoadRejectsDuplicateName(t *testing.T) {
	_, err := Load(writeConfig(t, "clusters:\n  - name: a\n    inCluster: true\n  - name: a\n    inCluster: true\n"))
	if err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("err = %v, want a duplicate error", err)
	}
}

func TestLoadRequiresNoClusters(t *testing.T) {
	if _, err := Load(writeConfig(t, "listen: ':9000'\n")); err == nil {
		t.Fatal("want an error when no cluster is defined")
	}
}

func TestLoadRequiresKubeconfigOrInCluster(t *testing.T) {
	for name, body := range map[string]string{
		"neither": "clusters:\n  - name: a\n",
		"both":    "clusters:\n  - name: a\n    kubeconfig: /k.yaml\n    inCluster: true\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeConfig(t, body))
			if err == nil || !strings.Contains(err.Error(), `"a"`) {
				t.Fatalf("err = %v, want one naming cluster a", err)
			}
		})
	}
}

func TestLoadMissingEnv(t *testing.T) {
	_, err := Load(writeConfig(t, "clusters:\n  - name: a\n    kubeconfig: ${NOPE}\n"))
	if err == nil || !strings.Contains(err.Error(), "NOPE") {
		t.Fatalf("err = %v, want one naming NOPE", err)
	}
}

// A value is pasted into the raw text: a line break in it could add keys
// (turn on revealValues). It is refused, naming the variable, never the value.
func TestLoadRejectsMultilineEnv(t *testing.T) {
	for name, val := range map[string]string{
		"newline": "/k.yaml\nsecrets:\n  revealValues: true",
		"return":  "/k.yaml\rsecrets-value",
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("KC_PATH", val)
			_, err := Load(writeConfig(t, "clusters:\n  - name: a\n    kubeconfig: ${KC_PATH}\n"))
			if err == nil || !strings.Contains(err.Error(), "KC_PATH") || !strings.Contains(err.Error(), "line break") {
				t.Fatalf("err = %v, want one naming KC_PATH and the line break", err)
			}
			if strings.Contains(err.Error(), "secrets") {
				t.Fatalf("err = %v carries the value", err)
			}
		})
	}
}

func TestLoadJoinsErrors(t *testing.T) {
	_, err := Load(writeConfig(t, "clusters:\n  - name: first\n  - name: second\n"))
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{"first", "second"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, missing %s", err, want)
		}
	}
}

func TestLoadMissingFile(t *testing.T) {
	if _, err := Load(filepath.Join(t.TempDir(), "nope.yaml")); err == nil {
		t.Fatal("want an error")
	}
}

func TestLoadRejectsBadColor(t *testing.T) {
	for _, c := range []string{"red", "#fff", "#12345g", "#7b61ff;}body{", "url(x)"} {
		_, err := Load(writeConfig(t, "clusters:\n  - name: a\n    inCluster: true\n    color: \""+c+"\"\n"))
		if err == nil || !strings.Contains(err.Error(), "color") {
			t.Errorf("color %q: err = %v, want a color error", c, err)
		}
	}
	if _, err := Load(writeConfig(t, "clusters:\n  - name: a\n    inCluster: true\n    color: \"#AaBb09\"\n")); err != nil {
		t.Errorf("valid mixed-case color rejected: %v", err)
	}
}

func TestLoadImagesDefaults(t *testing.T) {
	cfg, err := Load(writeConfig(t, "clusters:\n  - name: a\n    inCluster: true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Images.LookupsOn() {
		t.Error("registry lookups must be on by default")
	}
	if cfg.Images.Refresh.String() != "6h0m0s" {
		t.Errorf("Refresh = %s, want 6h", cfg.Images.Refresh)
	}
}

func TestLoadImages(t *testing.T) {
	cfg, err := Load(writeConfig(t, `
clusters:
  - name: a
    inCluster: true
images:
  enabled: false
  refresh: 12h
  mirrors:
    - host: mirror-ghcr.example.com
      upstream: ghcr.io
    - host: harbor.example.com:8443
      upstream: docker.io
      prefix: dockerhub
`))
	if err != nil {
		t.Fatal(err)
	}
	im := cfg.Images
	if im.LookupsOn() || im.Refresh.String() != "12h0m0s" || len(im.Mirrors) != 2 {
		t.Fatalf("images = %+v", im)
	}
	if m := im.Mirrors[1]; m.Host != "harbor.example.com:8443" || m.Upstream != "docker.io" || m.Prefix != "dockerhub" {
		t.Errorf("mirror = %+v", m)
	}
}

func TestLoadImagesInvalid(t *testing.T) {
	_, err := Load(writeConfig(t, `
clusters:
  - name: a
    inCluster: true
images:
  refresh: 5m
  mirrors:
    - host: https://mirror.example.com
      upstream: ghcr.io
    - host: mirror.example.com
      upstream: GHCR.io/x
    - host: same.example.com
      upstream: same.example.com
    - host: proxy.example.com
      upstream: docker.io
      prefix: /dockerhub/
    - host: proxy.example.com
      upstream: docker.io
      prefix: /dockerhub/
`))
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{
		"images.refresh 5m0s must be between",
		`host "https://mirror.example.com"`,
		`upstream "GHCR.io/x"`,
		`"same.example.com" is its own upstream`,
		`prefix "/dockerhub/"`,
		`lists host "proxy.example.com" with prefix "/dockerhub/" twice`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
}

func TestLoadImagesUnknownKey(t *testing.T) {
	_, err := Load(writeConfig(t, "clusters:\n  - name: a\n    inCluster: true\nimages:\n  refrsh: 6h\n"))
	if err == nil || !strings.Contains(err.Error(), "refrsh") {
		t.Errorf("an unknown images key must fail, got %v", err)
	}
}
