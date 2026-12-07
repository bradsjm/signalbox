// Contract: (1) Check makes Status follow the daemon: Connected goes false
// when the daemon stops answering and true again when it is back, and calls
// work again at once. (2) Connect builds the engine client inside its retry
// loop, so a construction failure that heals later ends with a connection.
// (3) The orphan sweep and the network sweep leave alone a container and a
// network whose start is in flight, also in the gap between the daemon
// creating the container and the runtime tracking it. (4) An unterminated
// last log line reaches the ring. (5) A base URL brackets an IPv6 host.
// (6) A pull error that arrives only as errorDetail fails the pull. (7)
// Container and network names differ between installations.
// Defects: (1) Status stayed Connected after one good ping, so the UI hid a
// dead daemon; (2) one failed client.New ended the late connect for good;
// (3) a concurrent sweep removed a just created container or network, and
// the start then failed or ran a container the supervisor lost; (4) a
// crash message without a newline was lost; (5) http://::1:8080 is not a
// URL; (6) a failed pull counted as success; (7) two installations on one
// daemon removed each other's objects by name.
// No stronger test covers this: the integration tests need one live daemon,
// run one installation, and never stop the daemon, break the environment,
// race a sweep against a start, or use IPv6.
package docker

import (
	"context"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"path"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

// newFakeDaemon serves h as a Docker daemon and returns a client pinned to
// API 1.45, so no ping runs.
func newFakeDaemon(t *testing.T, h http.HandlerFunc) *client.Client {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	cli, err := client.New(client.WithHost("tcp://"+strings.TrimPrefix(ts.URL, "http://")), client.WithAPIVersion("1.45"))
	if err != nil {
		t.Fatalf("client.New() error = %v", err)
	}
	t.Cleanup(func() { _ = cli.Close() })
	return cli
}

// servePing answers the ping and version requests of a healthy fake daemon
// and reports whether it handled the request.
func servePing(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case strings.HasSuffix(r.URL.Path, "/_ping"):
		w.Header().Set("Api-Version", "1.45")
		_, _ = w.Write([]byte("OK"))
	case strings.HasSuffix(r.URL.Path, "/version"):
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Version":"27.1.0"}`))
	default:
		return false
	}
	return true
}

func TestCheckFollowsDaemonAvailability(t *testing.T) {
	// up selects whether the fake daemon answers; a down daemon drops the connection.
	var up atomic.Bool
	up.Store(true)
	cli := newFakeDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			panic(http.ErrAbortHandler)
		}
		servePing(w, r)
	})
	r := New("check-test")
	r.cli, r.connected = cli, true
	ctx := context.Background()
	r.Check(ctx)
	if st := r.Status(); !st.Connected || st.LastErr != nil {
		t.Fatalf("Status() with a live daemon = %+v, want Connected and no error", st)
	}
	up.Store(false)
	r.Check(ctx)
	if st := r.Status(); st.Connected || st.LastErr == nil {
		t.Fatalf("Status() with a dead daemon = %+v, want disconnected with an error", st)
	}
	if _, ok := r.client(); !ok {
		t.Fatalf("client() = false after a failed ping, want the client kept so calls work when the daemon is back")
	}
	up.Store(true)
	r.Check(ctx)
	if st := r.Status(); !st.Connected || st.LastErr != nil || st.EngineVersion != "27.1.0" {
		t.Fatalf("Status() after recovery = %+v, want Connected, no error, engine 27.1.0", st)
	}
}

func TestConnectBuildsClientInsideRetryLoop(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { servePing(w, r) }))
	defer ts.Close()
	// An unparsable host makes client.New fail, as unreadable TLS files do.
	t.Setenv("DOCKER_HOST", "tcp://%zz")
	t.Setenv("DOCKER_TLS_VERIFY", "")
	t.Setenv("DOCKER_CERT_PATH", "")
	t.Setenv("DOCKER_API_VERSION", "")
	// orig saves the real sleeper for restoration.
	orig := connectSleep
	t.Cleanup(func() { connectSleep = orig })
	// sleeps counts the waits between attempts.
	sleeps := 0
	connectSleep = func(context.Context, time.Duration) bool {
		sleeps++
		// The environment heals before the next attempt.
		t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(ts.URL, "http://"))
		return true
	}
	r := New("connect-test")
	defer r.Close()
	if err := r.Connect(context.Background()); err != nil {
		t.Fatalf("Connect() = %v, want a connection once the environment healed", err)
	}
	if st := r.Status(); !st.Connected || sleeps != 1 {
		t.Fatalf("Status() = %+v after %d waits, want Connected after one wait", st, sleeps)
	}
}

// containerList builds the daemon container list body of one container.
func containerList(id, name string) string {
	return `[{"Id":"` + id + `","Names":["/` + name + `"]}]`
}

func TestOrphanSweepSkipsContainerBeingStarted(t *testing.T) {
	r := New("orphan-start")
	// spec holds the stdio spec under start.
	spec := ContainerSpec{Slug: "s", Revision: "1", Image: "img:1", CPUs: 1, MemoryMiB: 256, Network: "network"}
	// mu guards removed; removed holds every container ID or name the daemon was asked to delete.
	var mu sync.Mutex
	var removed []string
	// orphanErr holds the outcome of the sweep that runs during the create.
	var orphanErr error
	cli := newFakeDaemon(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(containerList("listed-id", r.containerName(spec))))
		case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/networks"):
			_, _ = w.Write([]byte(`[]`))
		case req.Method == http.MethodDelete:
			mu.Lock()
			removed = append(removed, path.Base(req.URL.Path))
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/containers/create"):
			// The daemon created the container; the runtime has not tracked it yet.
			orphanErr = r.RemoveOrphans(context.Background())
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"created-id"}`))
		default:
			http.NotFound(w, req)
		}
	})
	r.cli, r.connected = cli, true
	r.SetPreStartHook(func(context.Context, *client.Client, string) error { return errors.New("stop after create") })
	if _, err := r.StartStdio(context.Background(), spec); err == nil {
		t.Fatalf("StartStdio() = nil, want the hook error")
	}
	if orphanErr != nil {
		t.Fatalf("RemoveOrphans() = %v", orphanErr)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, id := range removed {
		if id == "listed-id" {
			t.Fatalf("removed = %v, want the container that is being started left alone", removed)
		}
	}
}

func TestNetworkSweepSkipsNetworkBeingStarted(t *testing.T) {
	r := New("net-start")
	r.mode = ModeSocket
	// spec holds the HTTP spec under start.
	spec := ContainerSpec{Slug: "s", Revision: "1", Image: "img:1", CPUs: 1, MemoryMiB: 256, Network: "network", HTTPPort: 8080}
	// netName holds the server network that the sweep must keep.
	netName := r.networkName(spec.Slug)
	// swept holds the sweep result observed while the container is created.
	var swept SweepResult
	// sweepErr holds the sweep error observed while the container is created.
	var sweepErr error
	cli := newFakeDaemon(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/networks"):
			_, _ = w.Write([]byte(`[{"Id":"net-id","Name":"` + netName + `"}]`))
		case req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/networks/"):
			_, _ = w.Write([]byte(`{"Id":"net-id","Name":"` + netName + `","Containers":{}}`))
		case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[]`))
		case req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/volumes"):
			_, _ = w.Write([]byte(`{"Volumes":[]}`))
		case req.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/containers/create"):
			// The network exists and is empty; the container is not attached yet.
			swept, sweepErr = r.Sweep(context.Background(), nil, func(string) bool { return true })
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"created-id"}`))
		default:
			http.NotFound(w, req)
		}
	})
	r.cli, r.connected = cli, true
	r.SetPreStartHook(func(context.Context, *client.Client, string) error { return errors.New("stop after create") })
	if _, err := r.StartHTTP(context.Background(), spec); err == nil {
		t.Fatalf("StartHTTP() = nil, want the hook error")
	}
	if sweepErr != nil {
		t.Fatalf("Sweep() = %v", sweepErr)
	}
	if swept.Networks != 0 {
		t.Fatalf("Sweep() removed %d networks during the start, want 0", swept.Networks)
	}
}

func TestCopyLogsKeepsUnterminatedLastLine(t *testing.T) {
	// frame builds one multiplexed log frame of the given stream type.
	frame := func(stream byte, text string) []byte {
		out := append([]byte{stream, 0, 0, 0, 0, 0, 0, 0}, text...)
		binary.BigEndian.PutUint32(out[4:8], uint32(len(text)))
		return out
	}
	cli := newFakeDaemon(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(frame(1, "done\nout-tail"))
		_, _ = w.Write(frame(2, "err-tail"))
	})
	logs := NewLogRing()
	copyLogs(context.Background(), cli, "c1", logs, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true})
	if want := []string{"done", "out-tail", "err-tail"}; !reflect.DeepEqual(logs.Lines(), want) {
		t.Fatalf("lines = %q, want %q", logs.Lines(), want)
	}
}

func TestHTTPURLBracketsIPv6Host(t *testing.T) {
	t.Setenv("DOCKER_HOST", "tcp://[::1]:2376")
	cli := newFakeDaemon(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Id":"cid","NetworkSettings":{"Ports":{"8080/tcp":[{"HostIp":"0.0.0.0","HostPort":"32768"}]}}}`))
	})
	r := New("url-test")
	r.mode = ModeDind
	r.cli, r.connected = cli, true
	got, err := r.httpURL(context.Background(), "cid", "name", "net", 8080)
	if err != nil {
		t.Fatalf("httpURL() = %v", err)
	}
	if want := "http://[::1]:32768"; got != want {
		t.Fatalf("httpURL() = %q, want %q", got, want)
	}
}

func TestParsePullLineFailsOnErrorDetail(t *testing.T) {
	// cases lists pull lines with the failure shape of each daemon version.
	cases := []struct {
		name    string
		line    string
		wantErr bool
	}{
		{"error text", `{"error":"denied"}`, true},
		{"error detail only", `{"errorDetail":{"message":"denied"}}`, true},
		{"progress", `{"id":"abc","status":"Downloading","progressDetail":{"current":1,"total":2}}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := parsePullLine([]byte(tc.line)); (err != nil) != tc.wantErr {
				t.Fatalf("parsePullLine(%s) error = %v, want error %v", tc.line, err, tc.wantErr)
			}
		})
	}
}

func TestNamesCarryInstallTag(t *testing.T) {
	// spec holds the server whose names two installations derive.
	spec := ContainerSpec{Slug: "s", Revision: "1"}
	// first and second are ULID install IDs that share the time prefix.
	first, second := New("01ARZ3NDEKTSV4RRFFQ69G5FAV"), New("01ARZ3NDEKTSV4RRFFQ69G5ZZZ")
	if got, want := first.containerName(spec), "sb-9g5fav-s-1"; got != want {
		t.Fatalf("containerName() = %q, want %q", got, want)
	}
	if got, want := first.networkName("s"), "sb-net-9g5fav-s"; got != want {
		t.Fatalf("networkName() = %q, want %q", got, want)
	}
	if first.containerName(spec) == second.containerName(spec) || first.networkName("s") == second.networkName("s") {
		t.Fatalf("two installations derive the same container or network name")
	}
}
