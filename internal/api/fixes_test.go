// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/amaze-labs/KubeMaze/internal/cluster"
)

func TestReadLogHidesReadErrors(t *testing.T) {
	leak := errors.New("read tcp 10.42.0.7:51234->10.42.0.1:6443: connection reset by peer")
	r := io.MultiReader(strings.NewReader("2026-11-22T10:00:00Z first\n2026-11-22T10:00:01Z second\n"), iotest.ErrReader(leak))
	lines, truncated, err := readLog(r, 500)
	if !errors.Is(err, leak) || !truncated || len(lines) != 2 || lines[1].Text != "second" {
		t.Fatalf("lines %+v, truncated %v, err %v", lines, truncated, err)
	}
	lines, truncated, err = readLog(strings.NewReader("only\n"), 500)
	if err != nil || truncated || len(lines) != 1 {
		t.Fatalf("clean read: %+v %v %v", lines, truncated, err)
	}
}

func TestLogStreamConnectTimeout(t *testing.T) {
	old := logConnectTimeout
	logConnectTimeout = 100 * time.Millisecond
	t.Cleanup(func() { logConnectTimeout = old })
	fx := fixture{prep: func(f fakes) {
		f.kube.PrependReactor("get", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
			if action.GetSubresource() != "log" {
				return false, nil, nil
			}
			time.Sleep(400 * time.Millisecond) // an API server slow to open the stream
			return true, &runtime.Unknown{Raw: []byte("late\n")}, nil
		})
	}}
	a, _ := fx.start(t)
	start := time.Now()
	get(t, a, "/api/clusters/homelab/logs/photo-ml/web-0/stream", 504, nil)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %s", d)
	}
}

func TestFailCanceledIs503(t *testing.T) {
	a, m := fixture{}.start(t)
	c, _ := m.Get("homelab")
	rec := httptest.NewRecorder()
	a.fail(rec, c, context.Canceled)
	if rec.Code != 503 || !strings.Contains(rec.Body.String(), "error") {
		t.Fatalf("canceled = %d %q", rec.Code, rec.Body.String())
	}
}

func TestUnreachableLastSeenAlwaysPresent(t *testing.T) {
	down := fixture{prep: func(f fakes) {
		f.disc.PrependReactor("get", "version", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("connection refused")
		})
	}}
	a, m := down.start(t)
	c, _ := m.Get("homelab")
	waitFor(t, 2*time.Second, "probe failure", func() bool { return c.Health().Error != "" })
	rec := get(t, a, "/api/attention", 200, nil)
	if !strings.Contains(rec.Body.String(), `"lastSeen":""`) {
		t.Fatalf("attention = %s", rec.Body.String())
	}
}

func TestPerClusterRunsConcurrentlyInOrder(t *testing.T) {
	var clusters []*cluster.Cluster
	for _, name := range []string{"homelab", "edge-pi", "cloud-arm"} {
		clusters = append(clusters, newCluster(t, name, nil, nil, nil))
	}
	// Every call waits for all three to have started: sequential calls
	// would never get there.
	var started sync.WaitGroup
	started.Add(len(clusters))
	done := make(chan []string, 1)
	go func() {
		done <- perCluster(clusters, func(c *cluster.Cluster) string {
			started.Done()
			started.Wait()
			return c.Name()
		})
	}()
	select {
	case got := <-done:
		if strings.Join(got, ",") != "homelab,edge-pi,cloud-arm" {
			t.Fatalf("order = %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("perCluster ran the clusters one after another")
	}
}
