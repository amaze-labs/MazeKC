// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/amaze-labs/KubeMaze/internal/cluster"
)

const (
	defaultTail   = 500
	maxTail       = 5000
	logLimitBytes = 2 << 20  // per JSON log request
	maxLineBytes  = 64 << 10 // longer lines are cut
	// defaultContainerAnnotation names the container kubectl picks by default.
	defaultContainerAnnotation = "kubectl.kubernetes.io/default-container"
)

// LogLine is one log line; TS is the RFC3339Nano timestamp the kubelet put
// in front of it ("" if there was none).
type LogLine struct {
	TS   string `json:"ts"`
	Text string `json:"text"`
}

// logTarget is the pod and container a log request is about.
type logTarget struct {
	c                  *cluster.Cluster
	ns, pod, container string
}

// target validates the path and the container query parameter and checks,
// against the cache, that the pod and the container exist. With no container
// it picks kubectl's: the default-container annotation, else the first.
func (a *API) target(w http.ResponseWriter, r *http.Request) (logTarget, bool) {
	c := a.clusterParam(w, r)
	if c == nil {
		return logTarget{}, false
	}
	t := logTarget{c: c, ns: r.PathValue("ns"), pod: r.PathValue("pod"), container: r.URL.Query().Get("container")}
	if !validNamespace(t.ns) || len(validation.IsDNS1123Subdomain(t.pod)) > 0 {
		writeError(w, http.StatusBadRequest, "invalid namespace or pod")
		return logTarget{}, false
	}
	if t.container != "" && len(validation.IsDNS1123Label(t.container)) > 0 {
		writeError(w, http.StatusBadRequest, "invalid container")
		return logTarget{}, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	obj, err := c.GetObject(ctx, gvrPods, t.ns, t.pod)
	if err != nil {
		a.fail(w, c, err)
		return logTarget{}, false
	}
	p, ok := typedAs[corev1.Pod](obj)
	if !ok {
		writeError(w, http.StatusBadGateway, "unexpected object")
		return logTarget{}, false
	}
	var names []string
	for _, ct := range p.Spec.Containers {
		names = append(names, ct.Name)
	}
	for _, ct := range p.Spec.InitContainers {
		names = append(names, ct.Name)
	}
	for _, ct := range p.Spec.EphemeralContainers {
		names = append(names, ct.Name)
	}
	switch {
	case t.container == "":
		if d := p.Annotations[defaultContainerAnnotation]; d != "" && slices.Contains(names, d) {
			t.container = d
		} else if len(p.Spec.Containers) > 0 {
			t.container = p.Spec.Containers[0].Name
		}
	case !slices.Contains(names, t.container):
		writeError(w, http.StatusNotFound, "no such container")
		return logTarget{}, false
	}
	if unreachable(c) {
		writeError(w, http.StatusServiceUnavailable, "cluster unreachable")
		return logTarget{}, false
	}
	return t, true
}

// tailParam reads ?tail= (def when absent), capped at maxTail.
func tailParam(w http.ResponseWriter, r *http.Request, def int64) (int64, bool) {
	s := r.URL.Query().Get("tail")
	if s == "" {
		return def, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		writeError(w, http.StatusBadRequest, "tail must be a non-negative number")
		return 0, false
	}
	return min(n, maxTail), true
}

// handleLogs: GET /api/clusters/{c}/logs/{ns}/{pod}?container=&previous=1&tail=500
func (a *API) handleLogs(w http.ResponseWriter, r *http.Request) {
	t, ok := a.target(w, r)
	if !ok {
		return
	}
	tail, ok := tailParam(w, r, defaultTail)
	if !ok {
		return
	}
	if tail == 0 {
		tail = defaultTail
	}
	prev := r.URL.Query().Get("previous")
	opts := &corev1.PodLogOptions{
		Container: t.container, Previous: prev == "1" || prev == "true", Timestamps: true,
		TailLines: new(tail), LimitBytes: new(int64(logLimitBytes)),
	}
	rc, err := t.c.PodLogs(r.Context(), t.ns, t.pod, opts)
	if err != nil {
		a.fail(w, t.c, err)
		return
	}
	defer rc.Close()
	br := bufio.NewReaderSize(rc, 32<<10)
	lines := []LogLine{}
	var read int
	for {
		line, n, err := readLine(br)
		read += n
		if n > 0 {
			lines = append(lines, splitTimestamp(line))
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				a.fail(w, t.c, err)
				return
			}
			break
		}
	}
	truncated := int64(len(lines)) >= tail || read >= logLimitBytes
	writeJSON(w, http.StatusOK, map[string]any{"lines": lines, "truncated": truncated})
}

// readLine reads one line without its line ending, cut at maxLineBytes. n is
// the number of bytes consumed (0 only at the end of the stream).
func readLine(br *bufio.Reader) (string, int, error) {
	var buf []byte
	n := 0
	for {
		chunk, err := br.ReadSlice('\n')
		n += len(chunk)
		if room := maxLineBytes - len(buf); room > 0 {
			buf = append(buf, chunk[:min(len(chunk), room)]...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		buf = bytes.TrimRight(buf, "\r\n")
		return strings.ToValidUTF8(string(buf), "�"), n, err
	}
}

// splitTimestamp separates the kubelet's RFC3339Nano prefix from the text.
func splitTimestamp(line string) LogLine {
	if i := strings.IndexByte(line, ' '); i > 0 {
		if _, err := time.Parse(time.RFC3339Nano, line[:i]); err == nil {
			return LogLine{TS: line[:i], Text: line[i+1:]}
		}
	}
	if _, err := time.Parse(time.RFC3339Nano, line); err == nil {
		return LogLine{TS: line}
	}
	return LogLine{Text: line}
}

// handleLogStream: GET /api/clusters/{c}/logs/{ns}/{pod}/stream?container=&tail=0
// follows the log as SSE "line" events with {ts, text}; "end" when the log
// ends; closed on client disconnect. tail (default 0) replays that many
// earlier lines first.
func (a *API) handleLogStream(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	t, ok := a.target(w, r)
	if !ok {
		return
	}
	tail, ok := tailParam(w, r, 0)
	if !ok {
		return
	}
	ctx := r.Context()
	opts := &corev1.PodLogOptions{Container: t.container, Follow: true, Timestamps: true, TailLines: new(tail)}
	rc, err := t.c.PodLogs(ctx, t.ns, t.pod, opts)
	if err != nil {
		a.fail(w, t.c, err)
		return
	}
	defer rc.Close()
	startSSE(w)
	if _, err := io.WriteString(w, ": ok\n\n"); err != nil {
		return
	}
	fl.Flush()

	lines := make(chan LogLine, 256)
	go func() {
		defer close(lines)
		br := bufio.NewReaderSize(rc, 32<<10)
		for {
			line, n, err := readLine(br)
			if n > 0 {
				select {
				case lines <- splitTimestamp(line):
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	hb := time.NewTicker(a.heartbeat)
	defer hb.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case l, open := <-lines:
			if !open {
				_, _ = io.WriteString(w, "event: end\ndata: {}\n\n")
				fl.Flush()
				return
			}
			data, _ := json.Marshal(l)
			if _, err := io.WriteString(w, "event: line\ndata: "+string(data)+"\n\n"); err != nil {
				return
			}
			if len(lines) == 0 {
				fl.Flush()
			}
		case <-hb.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

// startSSE writes the headers of an event stream.
func startSSE(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
}
