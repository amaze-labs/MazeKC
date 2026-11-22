// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/amaze-labs/MazeKC/internal/cluster"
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

// logText builds n log lines "line-<i> " padded with x to width bytes.
func logText(n, width int) string {
	var b strings.Builder
	for i := range n {
		l := fmt.Sprintf("line-%d ", i)
		b.WriteString(l + strings.Repeat("x", max(width-len(l), 0)) + "\n")
	}
	return b.String()
}

func TestReadLogKeepsTheNewestLines(t *testing.T) {
	// Exactly tail lines: nothing was dropped.
	lines, truncated, err := readLog(strings.NewReader(logText(3, 10)), 3)
	if err != nil || truncated || len(lines) != 3 {
		t.Fatalf("exactly tail: %d lines, truncated %v, err %v", len(lines), truncated, err)
	}

	// More than tail: the oldest go.
	lines, truncated, _ = readLog(strings.NewReader(logText(10, 10)), 3)
	if !truncated || len(lines) != 3 || !strings.HasPrefix(lines[0].Text, "line-7 ") || !strings.HasPrefix(lines[2].Text, "line-9 ") {
		t.Fatalf("over tail: truncated %v, lines %+v", truncated, lines)
	}

	// Long lines past the byte budget: still the newest, oldest dropped.
	const width = 60 << 10
	n := logLimitBytes/width + 10
	lines, truncated, _ = readLog(strings.NewReader(logText(n, width)), maxTail)
	size := 0
	for _, l := range lines {
		size += len(l.TS) + len(l.Text)
	}
	last := fmt.Sprintf("line-%d ", n-1)
	if !truncated || size > logLimitBytes || len(lines) == 0 || !strings.HasPrefix(lines[len(lines)-1].Text, last) {
		t.Fatalf("byte budget: truncated %v, %d lines, %d bytes, last %.12q", truncated, len(lines), size, lines[len(lines)-1].Text)
	}
	if len(lines) < logLimitBytes/width-1 {
		t.Fatalf("kept only %d lines of %d bytes", len(lines), width)
	}

	// A line longer than maxLineBytes is cut, and says so.
	lines, truncated, _ = readLog(strings.NewReader(strings.Repeat("y", maxLineBytes+10)+"\n"), 10)
	if !truncated || len(lines) != 1 || len(lines[0].Text) != maxLineBytes {
		t.Fatalf("long line: truncated %v, %d lines", truncated, len(lines))
	}
}

// endless is a log that never ends.
type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'z'
		if i%100 == 99 {
			p[i] = '\n'
		}
	}
	return len(p), nil
}

func TestReadLogStopsAtTheReadLimit(t *testing.T) {
	lines, truncated, err := readLog(endless{}, maxTail)
	if err != nil || !truncated || len(lines) == 0 || len(lines) > maxTail {
		t.Fatalf("endless log: %d lines, truncated %v, err %v", len(lines), truncated, err)
	}
}

func TestLogFollowEndOnlyAtEOF(t *testing.T) {
	a, _ := fixture{}.start(t)
	follow := func(r io.Reader) string {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/follow", nil)
		a.followLog(req.Context(), rec, req, r)
		return rec.Body.String()
	}
	body := follow(strings.NewReader("2026-11-22T10:00:00Z done\n"))
	if !strings.Contains(body, "event: line\n") || !strings.Contains(body, "event: end\n") {
		t.Fatalf("clean end: %q", body)
	}
	// A broken connection is not the container finishing: no "end", and
	// nothing about the error (it could name the API server).
	leak := errors.New("read tcp 10.42.0.7:51234->10.42.0.1:6443: connection reset by peer")
	body = follow(io.MultiReader(strings.NewReader("2026-11-22T10:00:00Z serving\n"), iotest.ErrReader(leak)))
	if !strings.Contains(body, "event: line\n") || strings.Contains(body, "event: end") || strings.Contains(body, "10.42.0.1") {
		t.Fatalf("broken read: %q", body)
	}
	body = follow(iotest.ErrReader(io.ErrUnexpectedEOF))
	if strings.Contains(body, "event: end") {
		t.Fatalf("unexpected EOF reported as end: %q", body)
	}
}

func TestLogFollowsCapped(t *testing.T) {
	a, _ := fixture{}.start(t)
	for range maxLogFollows {
		a.follows <- struct{}{} // every slot taken
	}
	get(t, a, "/api/clusters/homelab/logs/photo-ml/web-0/stream", 429, nil)
	<-a.follows // one free
	// Every way out gives the slot back: an error before the stream, and
	// a stream that ran to its end.
	get(t, a, "/api/clusters/homelab/logs/photo-ml/nobody/stream", 404, nil)
	get(t, a, "/api/clusters/homelab/logs/photo-ml/web-0/stream?tail=x", 400, nil)
	get(t, a, "/api/clusters/homelab/logs/photo-ml/web-0/stream", 200, nil)
	if n := len(a.follows); n != maxLogFollows-1 {
		t.Fatalf("%d slots taken, want %d", n, maxLogFollows-1)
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
