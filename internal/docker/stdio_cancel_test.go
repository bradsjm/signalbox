// Contract: StartStdio never creates a container after its context ended, so
// an abandoned dial cannot create or later discard a container by a name
// that a replacement dial now owns.
// Defect: the by-name remove ran, the context ended, and the create call
// still went out (and its failure force-removed the replacement by name).
// No stronger test covers this: the integration tests need a real daemon and
// never cancel between the remove and the create.
package docker

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/client"
)

// TestStartStdioCancelledDuringRemoveSkipsCreate cancels the context while
// the fake daemon answers the by-name remove and records every request.
func TestStartStdioCancelledDuringRemoveSkipsCreate(t *testing.T) {
	// ctx is cancelled by the fake daemon during the remove request.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// mu guards seen; seen records "METHOD path" for every daemon request.
	var mu sync.Mutex
	var seen []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.Method == http.MethodDelete {
			cancel()
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ts.Close()
	// cli talks to the fake daemon.
	cli, err := client.New(client.WithHost("tcp://"+strings.TrimPrefix(ts.URL, "http://")), client.WithAPIVersion("1.45"))
	if err != nil {
		t.Fatalf("client.New() error = %v", err)
	}
	defer cli.Close()
	r := New("install-1")
	r.cli, r.connected = cli, true
	_, err = r.StartStdio(ctx, ContainerSpec{Slug: "s", Revision: "1", Image: "img:1", CPUs: 1, MemoryMiB: 256, Network: "network"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("StartStdio() error = %v, want context.Canceled", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || !strings.HasPrefix(seen[0], "DELETE ") {
		t.Fatalf("daemon requests = %v, want only the by-name remove", seen)
	}
}
