// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"bytes"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"testing"
)

// client-go errors carry the request URL: a kubeconfig server with userinfo
// must not reach the log through klog.
func TestDemoteHandlerStripsUserinfo(t *testing.T) {
	var buf bytes.Buffer
	base := slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})
	log := slog.New(demoteHandler{base}).With("server", "https://u:p@api.example.com:6443")
	u, _ := url.Parse("https://u:p@api.example.com:6443/api")
	log.Error(`Get "https://u:p@api.example.com:6443/api/v1/pods" failed`,
		"err", errors.New(`Get "https://u:p@api.example.com:6443/api": dial tcp: refused`),
		"url", u,
		slog.Group("req", "target", "https://u:p@api.example.com:6443/version"),
		"count", 3,
	)
	log.WithGroup("g").Info("retrying", "host", "https://u:p@api.example.com")
	out := buf.String()
	if strings.Contains(out, "u:p@") {
		t.Fatalf("credentials logged:\n%s", out)
	}
	for _, want := range []string{"https://api.example.com:6443/api/v1/pods", "dial tcp: refused", "req.target=https://api.example.com:6443/version", "count=3", "level=DEBUG", "g.host=https://api.example.com"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lost %q:\n%s", want, out)
		}
	}
}
