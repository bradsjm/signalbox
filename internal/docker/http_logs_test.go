// Contract: followLogs reopens a log stream that ends while the container
// still runs, starting after the disconnect time, and stops once the
// container no longer runs.
// Defect: the pump ended with the first stream, so a 10 min idle cut by the
// socket proxy silenced the container logs for the rest of its life.
// No stronger test covers this: the integration tests never idle a stream
// for the proxy timeout.
package docker

import (
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

// TestFollowLogsReopensAfterStreamEnds serves two log streams from a fake
// daemon; the container stops running after the second.
func TestFollowLogsReopensAfterStreamEnds(t *testing.T) {
	// mu guards opens and sinces.
	var mu sync.Mutex
	// opens counts log stream requests; sinces records their since values.
	opens := 0
	var sinces []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/logs") {
			opens++
			sinces = append(sinces, r.URL.Query().Get("since"))
			// payload holds one stdout line framed as the multiplexed stream.
			payload := []byte([]string{"first\n", "second\n"}[opens-1])
			// frame holds the 8-byte stdcopy header and the payload.
			frame := append([]byte{1, 0, 0, 0, 0, 0, 0, 0}, payload...)
			binary.BigEndian.PutUint32(frame[4:8], uint32(len(payload)))
			_, _ = w.Write(frame)
			return
		}
		// The container runs until the second stream has been opened.
		w.Header().Set("Content-Type", "application/json")
		if opens < 2 {
			_, _ = w.Write([]byte(`{"Id":"c1","State":{"Running":true}}`))
			return
		}
		_, _ = w.Write([]byte(`{"Id":"c1","State":{"Running":false}}`))
	}))
	defer ts.Close()
	// cli talks to the fake daemon.
	cli, err := client.New(client.WithHost("tcp://"+strings.TrimPrefix(ts.URL, "http://")), client.WithAPIVersion("1.45"))
	if err != nil {
		t.Fatalf("client.New() error = %v", err)
	}
	defer cli.Close()
	// orig saves the reconnect delay for restoration.
	orig := logReconnectDelay
	logReconnectDelay = time.Millisecond
	defer func() { logReconnectDelay = orig }()
	r := New("install-1")
	r.cli, r.connected = cli, true
	logs, done := NewLogRing(), make(chan struct{})
	go r.followLogs(context.Background(), "c1", logs, done)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("followLogs did not end after the container stopped")
	}
	if got := strings.Join(logs.Lines(), ","); got != "first,second" {
		t.Fatalf("lines = %q, want first,second", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sinces) != 2 || sinces[0] != "" || sinces[1] == "" {
		t.Fatalf("since values = %q, want empty then a disconnect time", sinces)
	}
}
