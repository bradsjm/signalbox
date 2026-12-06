// Test harness that reads SSE responses event by event; it holds no test.
// Contract: stream tests see each event as it arrives, so ordering and
// stream end are observed on the wire, and the request context deadline is
// the only bound on a wait.
// Defect: a harness that buffers the whole body would hide a stream that
// never flushes or never ends.
// No stronger existing test covers this: env_test.go reads whole bodies.
package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// sseEvent is one parsed SSE event or comment.
type sseEvent struct {
	// name is the event field, empty for a comment.
	name string
	// data is the joined data lines.
	data string
	// comment is the comment text, empty for an event.
	comment string
}

// decode unmarshals the event data into v.
func (ev sseEvent) decode(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(ev.data), v); err != nil {
		t.Fatalf("decode %q = %v", ev.data, err)
	}
}

// sseConn is one open SSE response.
type sseConn struct {
	// t reports read failures.
	t *testing.T
	// status is the HTTP status code of the response.
	status int
	// header holds the response headers.
	header http.Header
	// body is the response body reader.
	body *bufio.Reader
	// cancel drops the connection, like a browser tab closing.
	cancel context.CancelFunc
}

// sseDeadline bounds a stream of a unit test.
const sseDeadline = 5 * time.Second

// openSSE opens a stream with the unit test deadline.
func (e *env) openSSE(method, path string, body any, cookie string) *sseConn {
	e.t.Helper()
	return e.openSSEWithin(sseDeadline, method, path, body, cookie)
}

// openSSEWithin sends the request and returns once the response headers
// arrive. The connection closes at test end or when the deadline passes.
func (e *env) openSSEWithin(deadline time.Duration, method, path string, body any, cookie string) *sseConn {
	e.t.Helper()
	// reader holds the request body.
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			e.t.Fatalf("marshal body = %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	// ctx bounds every wait on the stream.
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	// req holds the request.
	req, err := http.NewRequestWithContext(ctx, method, e.srv.URL+path, reader)
	if err != nil {
		cancel()
		e.t.Fatalf("NewRequest = %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
	}
	// res holds the response headers and the open body.
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		e.t.Fatalf("%s %s = %v", method, path, err)
	}
	e.t.Cleanup(func() {
		cancel()
		_ = res.Body.Close()
	})
	return &sseConn{t: e.t, status: res.StatusCode, header: res.Header, body: bufio.NewReader(res.Body), cancel: cancel}
}

// next blocks until the next event or comment arrives. It returns io.EOF
// when the server ended the stream.
func (c *sseConn) next() (sseEvent, error) {
	// ev holds the event under construction.
	var ev sseEvent
	// dataLines holds the data lines of the event.
	var dataLines []string
	for {
		// line holds one raw line without its newline.
		line, err := c.body.ReadString('\n')
		if err != nil {
			return sseEvent{}, err
		}
		line = strings.TrimSuffix(line, "\n")
		switch {
		case line == "":
			ev.data = strings.Join(dataLines, "\n")
			if ev.name != "" || ev.data != "" || ev.comment != "" {
				return ev, nil
			}
		case strings.HasPrefix(line, ":"):
			ev.comment = strings.TrimPrefix(strings.TrimPrefix(line, ":"), " ")
		case strings.HasPrefix(line, "event:"):
			ev.name = strings.TrimPrefix(strings.TrimPrefix(line, "event:"), " ")
		case strings.HasPrefix(line, "data:"):
			dataLines = append(dataLines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
}

// mustNext returns the next event and fails the test on a read error.
func (c *sseConn) mustNext() sseEvent {
	c.t.Helper()
	ev, err := c.next()
	if err != nil {
		c.t.Fatalf("read SSE event = %v", err)
	}
	return ev
}

// drainToEnd reads and drops events until the server ends the stream, and
// fails when the deadline passes first.
func (c *sseConn) drainToEnd() {
	c.t.Helper()
	for {
		if _, err := c.next(); err == io.EOF {
			return
		} else if err != nil {
			c.t.Fatalf("stream never ended: %v", err)
		}
	}
}

// expectEnd fails unless the server ends the stream.
func (c *sseConn) expectEnd() {
	c.t.Helper()
	if ev, err := c.next(); err != io.EOF {
		c.t.Fatalf("stream continued: event %+v, err %v; want EOF", ev, err)
	}
}
