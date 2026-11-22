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

	"github.com/amaze-labs/MazeKC/internal/auth"
	"github.com/amaze-labs/MazeKC/internal/cluster"
)

const (
	defaultTail   = 500
	maxTail       = 5000
	logLimitBytes = 2 << 20  // kept per JSON log request: the newest lines that fit
	maxLineBytes  = 64 << 10 // longer lines are cut
	// logReadLimit stops reading a JSON log request's stream, whatever the
	// tail: the kubelet sends at most tail lines, so this is reached only
	// with very long lines, or by a stream that does not stop.
	logReadLimit = 16 * logLimitBytes
	// defaultContainerAnnotation names the container kubectl picks by default.
	defaultContainerAnnotation = "kubectl.kubernetes.io/default-container"
)

// logConnectTimeout bounds opening a follow stream (a variable for tests).
var logConnectTimeout = requestTimeout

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
	// No LimitBytes: the kubelet seeks to the start of the last tail lines
	// and reads forward, so a byte limit would cut the newest lines. readLog
	// keeps the newest that fit instead.
	opts := &corev1.PodLogOptions{
		Container: t.container, Previous: prev == "1" || prev == "true", Timestamps: true,
		TailLines: new(tail),
	}
	rc, err := t.c.PodLogs(r.Context(), t.ns, t.pod, opts)
	if err != nil {
		a.fail(w, t.c, err)
		return
	}
	defer rc.Close()
	lines, truncated, err := readLog(rc, tail)
	if err != nil {
		// A read error can name the API server: never return it. What
		// arrived is still worth showing, marked incomplete.
		a.log.Debug("log read failed", "cluster", t.c.Name(), "err", err.Error())
	}
	writeJSON(w, http.StatusOK, map[string]any{"lines": lines, "truncated": truncated})
}

// readLog reads a log and keeps its newest lines: at most tail (≥ 1) of
// them and at most logLimitBytes in all, dropping the oldest. It stops after
// logReadLimit bytes. truncated means something is missing from what the
// stream held: lines dropped, a line cut at maxLineBytes, the read limit
// reached, or a read error (err is then set, with the lines kept so far).
func readLog(r io.Reader, tail int64) (lines []LogLine, truncated bool, err error) {
	br := bufio.NewReaderSize(r, 32<<10)
	lines = []LogLine{}
	start, size, read := 0, 0, 0 // the window is lines[start:]
	for {
		line, n, cut, rerr := readLine(br)
		read += n
		if n > 0 {
			l := splitTimestamp(line)
			lines = append(lines, l)
			size += lineSize(l)
			truncated = truncated || cut
			for int64(len(lines)-start) > tail || size > logLimitBytes {
				size -= lineSize(lines[start])
				lines[start] = LogLine{}
				start++
				truncated = true
			}
			if start > 1024 && start > len(lines)/2 {
				lines = append(lines[:0], lines[start:]...)
				start = 0
			}
		}
		if rerr != nil {
			if !errors.Is(rerr, io.EOF) {
				err = rerr
				truncated = true
			}
			break
		}
		if read >= logReadLimit {
			truncated = true
			break
		}
	}
	return lines[start:], truncated, err
}

// lineSize is what a kept line counts against logLimitBytes.
func lineSize(l LogLine) int { return len(l.TS) + len(l.Text) }

// readLine reads one line without its line ending, cut at maxLineBytes. n is
// the number of bytes consumed (0 only at the end of the stream); cut says
// the line was longer than maxLineBytes.
func readLine(br *bufio.Reader) (line string, n int, cut bool, err error) {
	var buf []byte
	var last []byte
	for {
		chunk, rerr := br.ReadSlice('\n')
		n += len(chunk)
		if room := maxLineBytes - len(buf); room > 0 {
			buf = append(buf, chunk[:min(len(chunk), room)]...)
		}
		if errors.Is(rerr, bufio.ErrBufferFull) {
			continue
		}
		last, err = chunk, rerr
		break
	}
	content := n // without the line ending
	if bytes.HasSuffix(last, []byte("\r\n")) {
		content -= 2
	} else if bytes.HasSuffix(last, []byte("\n")) {
		content--
	}
	buf = bytes.TrimRight(buf, "\r\n")
	return strings.ToValidUTF8(string(buf), "�"), n, content > maxLineBytes, err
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
// ends (EOF), closed without it when the read breaks; closed on client
// disconnect and, at the next heartbeat, once the
// session has ended. tail (default 0) replays that many earlier lines first.
// At most maxLogFollows are open at once; beyond that, 429.
func (a *API) handleLogStream(w http.ResponseWriter, r *http.Request) {
	select {
	case a.follows <- struct{}{}:
		defer func() { <-a.follows }()
	default:
		writeError(w, http.StatusTooManyRequests, "too many log streams open")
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
	// The stream lives as long as the client; only connecting is bounded.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	connect := time.AfterFunc(logConnectTimeout, cancel)
	opts := &corev1.PodLogOptions{Container: t.container, Follow: true, Timestamps: true, TailLines: new(tail)}
	rc, err := t.c.PodLogs(ctx, t.ns, t.pod, opts)
	if !connect.Stop() {
		if rc != nil {
			_ = rc.Close()
		}
		if r.Context().Err() == nil {
			writeError(w, http.StatusGatewayTimeout, "timeout")
		}
		return
	}
	if err != nil {
		a.fail(w, t.c, err)
		return
	}
	defer rc.Close()
	a.followLog(ctx, w, r, rc)
}

// followLog relays an open follow stream rc as SSE until it ends, the client
// leaves or the session ends. ctx cancels the read (it is the request's, or
// derived from it).
func (a *API) followLog(ctx context.Context, w http.ResponseWriter, r *http.Request, rc io.Reader) {
	s := startSSE(w)
	if s.send(": ok\n\n") != nil || s.flush() != nil {
		return
	}

	lines := make(chan LogLine, 256)
	var readErr error // why reading stopped
	go func() {
		defer close(lines)
		br := bufio.NewReaderSize(rc, 32<<10)
		for {
			line, n, _, err := readLine(br)
			if n > 0 {
				select {
				case lines <- splitTimestamp(line):
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				readErr = err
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
				// readErr is set before lines is closed. Only the end of the
				// log is "end"; a broken read (a reset, the API server going
				// away) just closes the stream, which the PWA shows as broken
				// off. The error is not sent: it could name the API server.
				if errors.Is(readErr, io.EOF) {
					_ = s.send("event: end\ndata: {}\n\n")
					_ = s.flush()
				} else if readErr != nil {
					a.log.Debug("log follow broke off", "err", readErr.Error())
				}
				return
			}
			data, _ := json.Marshal(l)
			if s.send("event: line\ndata: "+string(data)+"\n\n") != nil {
				return
			}
			if len(lines) == 0 && s.flush() != nil {
				return
			}
		case <-hb.C:
			if a.sessionEnded(r) || s.send(": ping\n\n") != nil || s.flush() != nil {
				return
			}
		}
	}
}

// sessionEnded reports whether the session that opened a long-lived response
// has ended since (idle expiry, absolute lifetime, logout). The streams ask at
// each heartbeat and close when it has: the client reconnects and gets a 401.
// A request that did not pass auth.Require (tests) has no session to end.
func (a *API) sessionEnded(r *http.Request) bool {
	sess, ok := auth.FromContext(r.Context())
	return ok && !sess.Valid(a.now())
}

// sseWriteTimeout bounds each write to an event stream, so a client that
// stops reading cannot hold a handler forever.
const sseWriteTimeout = 30 * time.Second

// sseWriter writes an event stream with a deadline on every write.
type sseWriter struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func (s sseWriter) send(text string) error {
	_ = s.rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout)) // not supported by every writer
	_, err := io.WriteString(s.w, text)
	return err
}

func (s sseWriter) flush() error {
	_ = s.rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	return s.rc.Flush()
}

// startSSE writes the headers of an event stream and returns its writer.
func startSSE(w http.ResponseWriter) sseWriter {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	return sseWriter{w: w, rc: http.NewResponseController(w)}
}
