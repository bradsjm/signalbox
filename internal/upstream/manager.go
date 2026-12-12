// Upstream connection supervision: one supervisor goroutine per enabled
// server with era detection, the TDS section 5.3.3 state machine, health
// checks, debounced capability refreshes, and Docker event restarts.
package upstream

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"signalbox/internal/docker"
	"signalbox/internal/store"
	"signalbox/internal/store/db"
	"signalbox/internal/tracing"
)

// Server states from TDS section 5.3.3. Ready carries a Healthy bool.
type State string

// Server states.
const (
	// StateDisabled parks a server until it is enabled.
	StateDisabled State = "Disabled"
	// StateStarting pulls the image and creates the container.
	StateStarting State = "Starting"
	// StateNeedsConfig waits for a missing secret or config fix.
	StateNeedsConfig State = "NeedsConfig"
	// StateConnecting runs the MCP handshake.
	StateConnecting State = "Connecting"
	// StateReady serves traffic; Healthy reports the health flag.
	StateReady State = "Ready"
	// StateNeedsAuth waits for credentials after an HTTP 401 from a remote.
	StateNeedsAuth State = "NeedsAuth"
	// StateFailed parks a server after consecutive failures until Retry.
	StateFailed State = "Failed"
	// StateStopping tears a connection down before Disabled.
	StateStopping State = "Stopping"
)

// Eras for the capability cache.
const (
	// EraModern is MCP 2026-07-28 and later.
	EraModern = "modern"
	// EraLegacy is MCP 2025-11-25 and earlier.
	EraLegacy = "legacy"
)

// Supervisor timing from TDS sections 5.3.3, 5.3.4, and 5.2.6.
const (
	// healthInterval spaces idle health checks; it stays below common 10 min proxy idle limits.
	healthInterval = 30 * time.Second
	// healthTimeout bounds one health check.
	healthTimeout = 10 * time.Second
	// debounceInterval coalesces list-changed bursts into one refresh.
	debounceInterval = 500 * time.Millisecond
	// maxConsecutiveFailures parks a server in Failed until Retry.
	maxConsecutiveFailures = 5
	// readyResetAfter clears the failure counter after a long stable Ready.
	readyResetAfter = 5 * time.Minute
	// maxLineLength caps one stdio JSON-RPC frame at 16 MiB.
	maxLineLength = 16 * 1024 * 1024
	// httpReadinessWindow bounds the container HTTP discovery attempts.
	httpReadinessWindow = 60 * time.Second
	// httpAttemptInterval spaces the HTTP discovery attempts.
	httpAttemptInterval = 500 * time.Millisecond
	// httpAttemptTimeout bounds one HTTP discovery attempt.
	httpAttemptTimeout = 5 * time.Second
	// packageHandshakeTimeout allows package runners to download on first start.
	packageHandshakeTimeout = 120 * time.Second
	// defaultHandshakeTimeout bounds other handshakes.
	defaultHandshakeTimeout = 20 * time.Second
)

// stateUpdate is one queued state notification for the dispatcher.
type stateUpdate struct {
	// id is the server ID.
	id string
	// st is the new state.
	st State
	// healthy is the health flag at the time of the change.
	healthy bool
}

// Status is a point-in-time snapshot of one supervised server.
type Status struct {
	// ServerID is the server row ID.
	ServerID string
	// Slug is the server slug.
	Slug string
	// State is the supervisor state.
	State State
	// Healthy is the health flag; meaningful only in Ready.
	Healthy bool
	// Reason is the last failure or wait reason.
	Reason string
	// Era is modern or legacy, set once Ready.
	Era string
	// ProtocolVersion is the negotiated MCP version, set once Ready.
	ProtocolVersion string
	// ChangedAt is the last state change time.
	ChangedAt time.Time
	// ContainerName is the name of the running container, empty for remote
	// servers and while no container runs.
	ContainerName string
}

// serverRow is one server row with its parsed spec for the supervisor loop.
type serverRow struct {
	// id is the server row ID.
	id string
	// slug is the server slug.
	slug string
	// enabled selects whether the supervisor runs the server.
	enabled bool
	// revision is the server configuration revision.
	revision int64
	// spec is the validated server spec with defaults applied.
	spec ServerSpec
	// callTimeout bounds one upstream call for slice 4.
	callTimeout time.Duration
	// probe is non-nil for a one-off wizard test: the dial reports steps
	// and pull progress and starts a test-labeled container.
	probe *probeRun
}

// dialResult is one established upstream connection with its teardown.
type dialResult struct {
	// session is the connected MCP session.
	session *mcp.ClientSession
	// modern selects server/discover health checks over ping.
	modern bool
	// era is modern or legacy.
	era string
	// protocolVersion is the negotiated MCP version.
	protocolVersion string
	// serverInfo is the upstream server info JSON.
	serverInfo string
	// instructions is the upstream server instructions text, empty when the server sends none.
	instructions string
	// listChanged reports declared list-changed notifications.
	listChanged bool
	// containerID is the unique Docker container ID that docker events match.
	containerID string
	// containerName is the container name shown in status and used by sweeps.
	containerName string
	// logs holds the container log lines, nil for remote servers.
	logs *docker.LogRing
	// statuses keeps the HTTP error status of the latest request of an HTTP
	// session, nil for stdio servers; a server test reads it for list failures.
	statuses *statusRecorder
	// done closes when the connection is lost.
	done <-chan struct{}
	// cleanup closes the session and stops the container.
	cleanup func(context.Context)
}

// callSecond groups call outcomes so memory use is independent of traffic.
type callSecond struct {
	// at identifies the second represented by this slot.
	at time.Time
	// balance is successful calls minus failures; negative means over 50% failed.
	balance int
}

// supervisor holds the mutable state of one supervised server.
// All fields are guarded by the manager mutex.
type supervisor struct {
	// id is the server row ID.
	id string
	// slug is the server slug for List ordering.
	slug string
	// revision is the last started configuration revision.
	revision int64
	// removed is true after the server row was deleted.
	removed bool
	// evicted is true after a docker die or oom event for the container.
	evicted bool
	// failures counts consecutive failures for backoff and the Failed latch.
	failures int
	// outages counts consecutive dials that failed because Docker was not
	// reachable; it sets their backoff and never latches.
	outages int
	// healthFails counts consecutive failed health checks.
	healthFails int
	// calls holds the last minute of outcomes for the live session.
	calls [60]callSecond
	// expiring reports a running expiry timer for this Ready session.
	expiring bool
	// restart is true after Restart until the Ready service tears down.
	restart bool
	// readySince marks the last Ready entry for the 5 min reset rule.
	readySince time.Time
	// lastActivity marks the last downstream call for idle health checks.
	lastActivity time.Time
	// status is the last published status.
	status Status
	// session is the live session, non-nil only in Ready.
	session *mcp.ClientSession
	// modern selects server/discover health checks over ping.
	modern bool
	// listChanged reports whether the upstream declares list-changed
	// notifications; without them the gateway refreshes every 60 s.
	listChanged bool
	// readyCtx ends with the current Ready service for fetch cancellation.
	readyCtx context.Context
	// readyCancel ends the current Ready service.
	readyCancel context.CancelFunc
	// containerID is the unique ID of the live container that docker events
	// match, empty without one. Names repeat across restarts of a revision.
	containerID string
	// containerName is the live container name for status and sweeps.
	containerName string
	// logs holds the log ring of the live container, nil without one.
	logs *docker.LogRing
	// cleanup closes the session and stops the container.
	cleanup func(context.Context)
	// lastCapsHash is the last stored capability hash for change detection.
	lastCapsHash string
	// refreshActive marks the one running capability refresh flight for this server.
	refreshActive bool
	// refreshPending marks a refresh request that arrived during the in-flight one; it runs once more after it.
	refreshPending bool
	// refreshRetry marks a Ready-entry refresh whose failures back off and repeat until one succeeds.
	refreshRetry bool
	// serverInfo is the upstream server info JSON for the capability row.
	serverInfo string
	// instructions is the upstream server instructions text for the capability row.
	instructions string
	// refreshGen debounces list-changed bursts into one refresh.
	refreshGen int
	// wake signals Apply, Retry, enable, and disable; buffered cap 1.
	wake chan struct{}
}

// Manager supervises one connection per enabled server.
type Manager struct {
	// mu guards the supervisor map and every supervisor field.
	mu sync.Mutex
	// store loads server rows and stores capability lists.
	store *store.Store
	// rt runs containers; nil when Docker mode is none.
	rt *docker.Runtime
	// resolve decrypts secret values for environment and headers.
	resolve SecretResolver
	// onCaps fires when a server capability hash changes.
	onCaps func(serverID string)
	// onState fires on every supervisor state or health change. It runs on
	// the dispatcher goroutine and must not call back into the manager.
	onState func(serverID string, st State, healthy bool)
	// sups holds one supervisor per known server.
	sups map[string]*supervisor
	// emitCh carries state notifications to the dispatcher in order.
	emitCh chan stateUpdate
	// runCtx ends every supervisor on Stop.
	runCtx context.Context
	// runCancel ends every supervisor on Stop.
	runCancel context.CancelFunc
	// wg waits for supervisor goroutines on Stop.
	wg sync.WaitGroup
	// now returns the current time; tests inject a fake clock.
	now func() time.Time
	// after waits a duration; tests inject a fake clock.
	after func(time.Duration) <-chan time.Time
	// dialFn establishes one connection; tests script failures with it.
	dialFn func(context.Context, serverRow, *supervisor) (dialResult, error)
	// refreshFn stores capability lists; tests count calls with it.
	// Nil selects the single refresh flight of refreshFor.
	refreshFn func(string, *mcp.ClientSession)
	// fetchFn fetches and stores one capability list; tests script fetches with it.
	// Nil selects fetchAndStore.
	fetchFn func(context.Context, string, *mcp.ClientSession) error
	// healthFn runs one health check; tests script health outcomes with it.
	healthFn func(context.Context, *mcp.ClientSession, bool) error
	// progressFn relays upstream progress notifications to the gateway,
	// which maps the gateway-unique token back to the downstream request.
	progressFn func(serverID string, ctx context.Context, req *mcp.ProgressNotificationClientRequest)
	// elicitFn bridges an upstream elicitation/create request to the gateway,
	// which answers it through a downstream MRTR round; nil declares no
	// elicitation capability.
	elicitFn func(ctx context.Context, serverID string, params *mcp.ElicitParams) (*mcp.ElicitResult, error)
	// statsFn takes one container statistics sample; tests script samples
	// with it. Nil selects the Docker runtime.
	statsFn func(ctx context.Context, containerName string) (docker.Stats, error)
	// statsHandler receives the CPU and memory use of one Ready container.
	statsHandler func(serverID string, cpuPercent float64, memBytes, memLimit uint64)
	// statsPrev holds the previous sample per server for the CPU delta. Only
	// RunStats and sampleStats touch it, from one goroutine.
	statsPrev map[string]statsBaseline
	// activityFn records activity events of the manager, such as a finished
	// OAuth sign-in; nil records none.
	activityFn func(ctx context.Context, ev store.ActivityEvent) error
	// oauthMu serializes OAuth state saves and sign-outs and guards oauthGen.
	oauthMu sync.Mutex
	// oauthGen counts the sign-outs and sign-ins of each server; a token
	// source saves only while the count it started with is current.
	oauthGen map[string]uint64
	// flowsMu guards flows.
	flowsMu sync.Mutex
	// flows holds the started OAuth sign-ins by their state parameter.
	flows map[string]*signInFlow
}

// Option configures a Manager.
type Option func(*Manager)

// WithActivity records the activity events of the manager, such as
// server.signed_in after an OAuth sign-in, through fn.
func WithActivity(fn func(ctx context.Context, ev store.ActivityEvent) error) Option {
	// opt applies the activity recorder to the manager.
	return func(m *Manager) { m.activityFn = fn }
}

// WithProgressHandler relays upstream progress notifications to the gateway
// with the owning server ID. The gateway maps the gateway-unique token in
// each notification back to the downstream request and its own token.
func WithProgressHandler(fn func(serverID string, ctx context.Context, req *mcp.ProgressNotificationClientRequest)) Option {
	// opt applies the progress callback to the manager.
	return func(m *Manager) { m.progressFn = fn }
}

// WithElicitationBridge makes each upstream client declare elicitation and
// pass every upstream elicitation/create request to fn with the owning
// server ID. Legacy upstreams send these requests; the gateway bridges them
// to the downstream request that waits on the server (TDS section 5.2.5).
func WithElicitationBridge(fn func(ctx context.Context, serverID string, params *mcp.ElicitParams) (*mcp.ElicitResult, error)) Option {
	// opt applies the elicitation bridge to the manager.
	return func(m *Manager) { m.elicitFn = fn }
}

// WithStatsHandler receives the CPU percent and memory use of each Ready
// container once per sampling round of RunStats.
func WithStatsHandler(fn func(serverID string, cpuPercent float64, memBytes, memLimit uint64)) Option {
	// opt applies the statistics callback to the manager.
	return func(m *Manager) { m.statsHandler = fn }
}

// New creates an upstream manager. rt may be nil when Docker mode is none;
// container kinds then fail with a clear reason.
func New(st *store.Store, rt *docker.Runtime, resolve SecretResolver, onCaps func(string), onState func(string, State, bool), opts ...Option) *Manager {
	// m holds the manager under construction for option application.
	m := &Manager{
		store:   st,
		rt:      rt,
		resolve: resolve,
		onCaps:  onCaps,
		onState: onState,
		sups:    map[string]*supervisor{},
		emitCh:  make(chan stateUpdate, 256),
		now:     time.Now,
		after:   time.After,
		// oauthGen and flows hold the OAuth generations and started sign-ins.
		oauthGen: map[string]uint64{},
		flows:    map[string]*signInFlow{},
	}
	// opt holds one caller option for application.
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Start loads every server row, starts a supervisor for each enabled server,
// and subscribes to Docker events. Supervisors run until Stop. Starting
// twice reports an error instead of dispatching twice.
func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	if m.runCtx != nil {
		m.mu.Unlock()
		return errors.New("upstream: already started")
	}
	m.runCtx, m.runCancel = context.WithCancel(ctx)
	m.mu.Unlock()
	go m.dispatch()
	// rows holds every server row for supervisor startup.
	rows, err := m.store.ListServers(ctx)
	if err != nil {
		return err
	}
	// row holds one server row for supervisor startup.
	for _, row := range rows {
		if row.Enabled == 0 {
			continue
		}
		m.ensureSup(row.ID, row.Slug)
	}
	if m.rt != nil {
		go m.watchEvents()
	}
	return nil
}

// Stop ends every supervisor and stops every container, then waits for the
// goroutines or ctx. Serve calls docker StopAll after Stop returns.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	// cancel ends every supervisor loop.
	cancel := m.runCancel
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	// done closes when every supervisor goroutine exits.
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return nil
	}
}

// Apply reloads one server row after create, update, delete, enable, or
// disable, and restarts its supervisor as needed.
func (m *Manager) Apply(serverID string) {
	m.mu.Lock()
	// row holds the reloaded row; a missing row means deletion.
	row, err := m.loadRowLocked(serverID)
	if err != nil {
		// deleted reports that the row is gone; other errors may be transient.
		deleted := errors.Is(err, sql.ErrNoRows)
		if !deleted {
			slog.Warn("upstream apply load server", "server", serverID, "error", err)
		}
		// sup holds the supervisor to remove after a delete or to wake after
		// a load error, where the supervise loop reloads and handles it.
		if sup, ok := m.sups[serverID]; ok {
			// A later transient error must not undo a pending removal.
			if deleted {
				sup.removed = true
			}
			m.pokeLocked(sup)
		}
		m.mu.Unlock()
		return
	}
	// changed reports a spec revision change under the manager lock.
	changed := false
	if sup, ok := m.sups[serverID]; ok && sup.revision != row.revision {
		changed = true
	}
	m.mu.Unlock()
	m.ensureSup(row.id, row.slug)
	m.mu.Lock()
	// sup holds the supervisor to wake for the reload.
	if sup, ok := m.sups[serverID]; ok {
		if changed {
			// A new spec restarts the failure history with the container.
			sup.failures = 0
			sup.outages = 0
			sup.healthFails = 0
			sup.evicted = false
		}
		m.pokeLocked(sup)
	}
	m.mu.Unlock()
}

// Retry clears the failure counters of one server and wakes its supervisor,
// restarting it from Failed, NeedsConfig, or NeedsAuth.
func (m *Manager) Retry(serverID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup holds the supervisor to reset.
	sup, ok := m.sups[serverID]
	if !ok {
		return
	}
	sup.failures = 0
	sup.outages = 0
	sup.healthFails = 0
	sup.evicted = false
	m.pokeLocked(sup)
}

// Restart tears down the live connection or container of one server and
// starts it again through the normal path, so a running server picks up a
// changed secret value. It resets the failure counters like Retry.
func (m *Manager) Restart(serverID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup holds the supervisor to restart.
	sup, ok := m.sups[serverID]
	if !ok {
		return
	}
	sup.failures = 0
	sup.outages = 0
	sup.healthFails = 0
	sup.evicted = false
	sup.restart = true
	m.pokeLocked(sup)
}

// Status returns a copy of one server status, or false when unknown.
func (m *Manager) Status(serverID string) (Status, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup holds the supervisor for the status copy.
	sup, ok := m.sups[serverID]
	if !ok {
		return Status{}, false
	}
	return sup.snapshotLocked(), true
}

// snapshotLocked copies the status with the live container name; the caller
// holds m.mu.
func (sup *supervisor) snapshotLocked() Status {
	// st holds the copied status.
	st := sup.status
	st.ContainerName = sup.containerName
	return st
}

// List returns a copy of every known server status ordered by slug.
func (m *Manager) List() []Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	// out holds the copied statuses.
	out := make([]Status, 0, len(m.sups))
	// sup holds one supervisor for the status copy.
	for _, sup := range m.sups {
		out = append(out, sup.snapshotLocked())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Slug != out[j].Slug {
			return out[i].Slug < out[j].Slug
		}
		return out[i].ServerID < out[j].ServerID
	})
	return out
}

// Session returns the live session for one server, only when Ready.
func (m *Manager) Session(serverID string) (*mcp.ClientSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup holds the supervisor for the session check.
	sup, ok := m.sups[serverID]
	if !ok || sup.status.State != StateReady || sup.session == nil {
		return nil, false
	}
	return sup.session, true
}

// Logs returns the log ring of the live container of one server. It is
// nil for an unknown server, a remote server, and a server without a running
// container.
func (m *Manager) Logs(serverID string) *docker.LogRing {
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup holds the supervisor for the ring lookup; ok is false for an unknown server.
	if sup, ok := m.sups[serverID]; ok {
		return sup.logs
	}
	return nil
}

// OwnsContainer reports whether a supervisor tracks the named container, so
// a sweep keeps it.
func (m *Manager) OwnsContainer(name string) bool {
	return m.supForContainer(name) != nil
}

// MarkActivity records downstream traffic for one server so health checks
// skip busy servers. Slice 4 calls it on every forwarded request.
func (m *Manager) MarkActivity(serverID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup holds the supervisor for the activity timestamp.
	if sup, ok := m.sups[serverID]; ok {
		sup.lastActivity = m.now()
	}
}

// dispatch delivers state notifications in send order until Stop.
// Per-server order holds because each supervisor transitions sequentially.
func (m *Manager) dispatch() {
	for {
		select {
		case <-m.runCtx.Done():
			return
		// update holds one queued state notification in send order.
		case u := <-m.emitCh:
			if m.onState != nil {
				m.onState(u.id, u.st, u.healthy)
			}
		}
	}
}

// ensureSup creates and starts the supervisor goroutine for one server.
func (m *Manager) ensureSup(id, slug string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sups[id]; ok {
		return
	}
	// sup holds the new supervisor starting Disabled.
	sup := &supervisor{
		id:   id,
		slug: slug,
		wake: make(chan struct{}, 1),
		status: Status{
			ServerID:  id,
			Slug:      slug,
			State:     StateDisabled,
			ChangedAt: m.now(),
		},
	}
	m.sups[id] = sup
	m.wg.Add(1)
	go m.supervise(id)
}

// dropSup removes a deleted server supervisor from the map.
func (m *Manager) dropSup(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sups, id)
}

// pokeLocked wakes a supervisor without blocking; the caller holds m.mu.
func (m *Manager) pokeLocked(sup *supervisor) {
	select {
	case sup.wake <- struct{}{}:
	default:
	}
}

// drainWakeLocked empties a supervisor wake channel; the caller holds m.mu.
func (m *Manager) drainWakeLocked(sup *supervisor) {
	select {
	case <-sup.wake:
	default:
	}
}

// loadRowLocked reads and parses one server row; the caller holds m.mu.
// The caller must not hold m.mu across slow calls; loadRowLocked only reads.
func (m *Manager) loadRowLocked(id string) (serverRow, error) {
	// row holds the raw server row.
	row, err := m.store.GetServer(m.runCtx, id)
	if err != nil {
		return serverRow{}, err
	}
	// spec holds the parsed server spec with defaults applied.
	var spec ServerSpec
	if err := json.Unmarshal([]byte(row.Spec), &spec); err != nil {
		return serverRow{}, fmt.Errorf("parse spec: %w", err)
	}
	spec.ApplyDefaults()
	// timeout holds the per-call bound, defaulting to 120 s.
	timeout := time.Duration(row.CallTimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	return serverRow{
		id: row.ID, slug: row.Slug, enabled: row.Enabled != 0,
		revision: row.Revision, spec: spec, callTimeout: timeout,
	}, nil
}

// setStateLocked records one state change and fires OnStateChanged outside
// the lock; the caller holds m.mu.
func (m *Manager) setStateLocked(sup *supervisor, st State, healthy bool, reason, era, version string) {
	if sup.status.State == st && sup.status.Healthy == healthy && sup.status.Reason == reason &&
		sup.status.Era == era && sup.status.ProtocolVersion == version {
		return
	}
	sup.status.State = st
	sup.status.Healthy = healthy
	sup.status.Reason = reason
	sup.status.Era = era
	sup.status.ProtocolVersion = version
	sup.status.ChangedAt = m.now()
	// Queue the notification for the dispatcher, which preserves per-server
	// order. The dispatcher never takes the manager lock, and the onState
	// callback must not either (it receives the health flag instead of
	// calling Status), so the blocking send below cannot deadlock; it drops
	// only on manager shutdown.
	select {
	case m.emitCh <- stateUpdate{id: sup.id, st: st, healthy: healthy}:
	case <-m.runCtx.Done():
	}
}

// supervise is the per-server supervisor loop: enable, backoff retries,
// Ready service, and teardown on disable, delete, or Stop.
func (m *Manager) supervise(id string) {
	defer m.wg.Done()
	// sup holds this loop supervisor, created by ensureSup.
	m.mu.Lock()
	sup, ok := m.sups[id]
	m.mu.Unlock()
	if !ok {
		return
	}
	for {
		m.mu.Lock()
		// done reports manager shutdown.
		done := m.runCtx.Err() != nil
		// removed reports server deletion.
		removed := sup.removed
		m.mu.Unlock()
		if done || removed {
			m.shutdownSup(sup)
			if removed {
				m.removeVolumes(sup)
				m.dropSup(id)
			}
			return
		}
		// drainWake discards a stale wake before the reload so a disable
		// or spec change that arrived earlier cannot be lost, while a
		// wake that arrives during or after the reload still aborts the
		// dial or restarts the loop below.
		m.mu.Lock()
		m.drainWakeLocked(sup)
		m.mu.Unlock()
		m.mu.Lock()
		// row holds the reloaded row; rowErr reports load failures.
		row, rowErr := m.loadRowLocked(id)
		m.mu.Unlock()
		if rowErr != nil {
			if errors.Is(rowErr, sql.ErrNoRows) {
				m.shutdownSup(sup)
				m.removeVolumes(sup)
				m.dropSup(id)
				return
			}
			slog.Warn("upstream load server", "server", id, "error", rowErr)
			if !m.sleepOrWake(sup, 5*time.Second) {
				m.shutdownSup(sup)
				return
			}
			continue
		}
		m.mu.Lock()
		sup.slug = row.slug
		sup.status.Slug = row.slug
		// disabled reports the enabled flag flip.
		disabled := !row.enabled
		// latched reports five consecutive failures.
		latched := sup.failures >= maxConsecutiveFailures
		m.mu.Unlock()
		if disabled {
			m.parkDisabled(sup)
			continue
		}
		if latched {
			m.waitWake(sup)
			continue
		}
		if err := row.spec.Validate(); err != nil {
			m.mu.Lock()
			m.setStateLocked(sup, StateFailed, false, "invalid spec: "+compactError(err), "", "")
			sup.failures = maxConsecutiveFailures
			m.mu.Unlock()
			m.waitWake(sup)
			continue
		}
		if m.attempt(row, sup) {
			m.shutdownSup(sup)
			return
		}
	}
}

// attempt runs one Starting to Connecting cycle and, on success, serves
// Ready until the connection ends. It reports true on manager shutdown.
func (m *Manager) attempt(row serverRow, sup *supervisor) (shutdown bool) {
	m.mu.Lock()
	m.setStateLocked(sup, StateStarting, false, "", "", "")
	sup.revision = row.revision
	// A stale eviction from the torn-down cycle must not restart the new
	// dial right away. Stale wakes drain at the top of the supervise
	// loop instead, before the row reload.
	sup.evicted = false
	// A Restart that arrived before this dial already restarts it.
	sup.restart = false
	m.mu.Unlock()
	// res holds the established connection; derr holds the dial failure;
	// aborted reports disable or Stop during the dial. Image pulls and
	// container operations run on the manager context; only the MCP
	// handshake carries a timeout (120 s for package, 20 s otherwise).
	res, derr, aborted := m.dialWatch(m.runCtx, row, sup)
	if aborted {
		return m.runCtx.Err() != nil
	}
	// err holds the dial failure for NeedsConfig, NeedsAuth, and backoff.
	err := derr
	if err != nil {
		// ncfg reports a missing or undecryptable secret.
		var ncfg *errNeedsConfig
		if errors.As(err, &ncfg) {
			m.mu.Lock()
			m.setStateLocked(sup, StateNeedsConfig, false, compactError(ncfg.err), "", "")
			m.mu.Unlock()
			return !m.waitWake(sup)
		}
		// unauth reports an HTTP 401 from a remote server.
		var unauth *errUnauthorized
		if errors.As(err, &unauth) {
			m.mu.Lock()
			m.setStateLocked(sup, StateNeedsAuth, false, compactError(err), "", "")
			m.mu.Unlock()
			return !m.waitWake(sup)
		}
		// An unreachable Docker daemon says nothing about the server, so
		// the server retries without counting toward the latch and recovers
		// on its own when Docker returns (TDS section 10).
		if docker.Unavailable(err) {
			m.mu.Lock()
			sup.outages++
			// wait holds the outage backoff, capped like the failure backoff.
			wait := backoffFor(sup.outages)
			m.setStateLocked(sup, StateFailed, false, compactError(err), "", "")
			m.mu.Unlock()
			return !m.sleepOrWake(sup, wait)
		}
		m.mu.Lock()
		sup.outages = 0
		m.mu.Unlock()
		m.recordFailure(sup, compactError(err))
		return !m.sleepOrWake(sup, backoffFor(m.failureCount(sup)))
	}
	m.mu.Lock()
	sup.outages = 0
	sup.session = res.session
	sup.modern = res.modern
	sup.containerID = res.containerID
	sup.containerName = res.containerName
	sup.logs = res.logs
	sup.cleanup = res.cleanup
	sup.serverInfo = res.serverInfo
	sup.instructions = res.instructions
	sup.listChanged = res.listChanged
	sup.lastCapsHash = m.storedCapsHashLocked(sup.id)
	sup.lastActivity = m.now()
	sup.readySince = m.now()
	sup.healthFails = 0
	clear(sup.calls[:])
	sup.expiring = false
	// readyCtx bounds capability fetches to this Ready service.
	readyCtx, readyCancel := context.WithCancel(m.runCtx)
	if sup.readyCancel != nil {
		sup.readyCancel()
	}
	sup.readyCtx = readyCtx
	sup.readyCancel = readyCancel
	m.setStateLocked(sup, StateReady, true, "", res.era, res.protocolVersion)
	m.mu.Unlock()
	m.refreshCapabilities(sup, true)
	return m.runReady(row, sup, res)
}

// runReady serves Ready until the connection ends, the config changes, or
// the manager stops. It reports true on manager shutdown.
func (m *Manager) runReady(row serverRow, sup *supervisor, res dialResult) (shutdown bool) {
	// healthWait re-arms the idle health check each loop pass.
	healthWait := m.after(healthInterval)
	// refreshTick re-arms the TTL refresh for upstreams without
	// list-changed notifications.
	refreshTick := m.after(ttlRefreshInterval)
	// rowRetry fires after a transient row load error to poke the wake again;
	// nil while no retry is pending.
	var rowRetry <-chan time.Time
	// cancelReady ends the Ready-scoped fetch context on every exit below.
	defer m.cancelReady(sup)
	for {
		// disconnected distinguishes connection loss from an ordinary wake.
		disconnected := false
		select {
		case <-m.runCtx.Done():
			m.mu.Lock()
			m.leaveReadyLocked(sup, res, StateStopping, "")
			m.mu.Unlock()
			m.teardownRes(res)
			m.mu.Lock()
			m.setStateLocked(sup, StateDisabled, false, "", "", "")
			m.mu.Unlock()
			return true
		case <-rowRetry:
			rowRetry = nil
			m.mu.Lock()
			m.pokeLocked(sup)
			m.mu.Unlock()
			continue
		case <-healthWait:
			healthWait = m.after(healthInterval)
			m.mu.Lock()
			// idle reports no downstream call in the last health interval.
			idle := m.now().Sub(sup.lastActivity) >= healthInterval
			// failing reports an earlier failed check; traffic must not
			// hide it, or a wedged upstream that clients keep calling
			// never reaches the restart.
			failing := sup.healthFails > 0
			// sess and modern select the live session and health check method.
			sess, modern := sup.session, sup.modern
			m.mu.Unlock()
			if (!idle && !failing) || sess == nil {
				continue
			}
			if m.checkHealth(sess, modern) {
				continue
			}
			m.mu.Lock()
			sup.healthFails++
			// fails holds the consecutive health failures.
			fails := sup.healthFails
			if fails >= 3 {
				m.noteReadyExitLocked(sup)
				m.leaveReadyLocked(sup, res, StateFailed, "3 consecutive failed health checks")
				m.mu.Unlock()
				// Cancel in-flight fetches before tearing down so a
				// hung fetch cannot stall the restart.
				m.cancelReady(sup)
				m.teardownRes(res)
				// Back off before the restart like any other Failed exit.
				if !m.sleepOrWake(sup, backoffFor(m.failureCount(sup))) {
					return true
				}
				return false
			}
			m.setStateLocked(sup, StateReady, false, sup.status.Reason, sup.status.Era, sup.status.ProtocolVersion)
			m.mu.Unlock()
			continue
		case <-refreshTick:
			refreshTick = m.after(ttlRefreshInterval)
			m.mu.Lock()
			// refreshSess holds the live session for the TTL refresh.
			refreshSess := sup.session
			// refreshNeeded reports a missing list-changed declaration.
			refreshNeeded := !sup.listChanged
			m.mu.Unlock()
			if !refreshNeeded || refreshSess == nil {
				continue
			}
			m.refreshFor(row.id, refreshSess, false)
			continue
		case <-res.done:
			disconnected = true
		case <-sup.wake:
		}

		m.mu.Lock()
		// nrow and nerr describe the current row. A disconnect alone needs
		// no reload, but a concurrent wake may include an edit or disable.
		nrow := row
		var nerr error
		if !disconnected || len(sup.wake) > 0 {
			// Drain duplicate Docker events so they cannot skip backoff.
			m.drainWakeLocked(sup)
			nrow, nerr = m.loadRowLocked(row.id)
		}
		// gone reports deletion or disable; a transient error is neither.
		gone := errors.Is(nerr, sql.ErrNoRows) || (nerr == nil && !nrow.enabled)
		// changed reports a spec revision change.
		changed := nerr == nil && nrow.enabled && nrow.revision != sup.revision
		// next holds the exit state and the reason if this exit latches.
		next, reason := StateStarting, ""
		// wait is nonzero only for a counted failure below the latch.
		var wait time.Duration
		switch {
		case gone || sup.restart:
			next = StateStopping
		case changed:
			// A new revision starts immediately with a fresh failure history.
		case disconnected || sup.evicted:
			m.noteReadyExitLocked(sup)
			if sup.failures >= maxConsecutiveFailures {
				next, reason = StateFailed, "connection lost"
				if sup.evicted {
					reason = "container exited"
				}
			} else if sup.failures > 0 {
				wait = backoffFor(sup.failures)
			}
		default:
			if nerr != nil {
				// A transient load error may have hidden a change or disable.
				rowRetry = m.after(rowLoadRetryDelay)
			}
			m.mu.Unlock()
			continue
		}
		sup.evicted, sup.restart = false, false
		m.leaveReadyLocked(sup, res, next, reason)
		m.mu.Unlock()
		// Cancel in-flight fetches before tearing down so a hung fetch
		// cannot stall the restart.
		m.cancelReady(sup)
		m.teardownRes(res)
		return wait > 0 && !m.sleepOrWake(sup, wait)
	}
}

// recordCall counts a completed upstream call only for its original live session.
func (m *Manager) recordCall(id string, sess mcp.Session, failed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup owns this call only until the session ends.
	sup := m.sups[id]
	if sup == nil || sup.session == nil || sup.session != sess || sup.status.State != StateReady {
		return
	}
	// now identifies the current second in the rolling minute.
	now := m.now().Truncate(time.Second)
	// slot holds only outcomes from this second.
	slot := &sup.calls[now.Unix()%60]
	if slot.at != now {
		*slot = callSecond{at: now}
	}
	if failed {
		slot.balance--
	} else {
		slot.balance++
	}
	// wait is the time until the oldest contributing second expires.
	wait := m.updateHealthLocked(sup)
	if !sup.expiring && wait > 0 {
		sup.expiring = true
		go m.expireCalls(sup, sup.readyCtx, wait)
	}
}

// expireCalls updates idle health as buckets expire, with one timer per active session.
func (m *Manager) expireCalls(sup *supervisor, ctx context.Context, wait time.Duration) {
	for wait > 0 && m.sleepCtx(ctx, wait) {
		m.mu.Lock()
		if sup.readyCtx != ctx || sup.session == nil {
			m.mu.Unlock()
			return
		}
		wait = m.updateHealthLocked(sup)
		sup.expiring = wait > 0
		m.mu.Unlock()
	}
}

// updateHealthLocked combines probe and call health and returns the next expiry.
func (m *Manager) updateHealthLocked(sup *supervisor) time.Duration {
	// now anchors the rolling window.
	now := m.now()
	// balance sums successful calls minus failures over the live buckets.
	balance := 0
	// wait is zero when no outcomes can change the balance on expiry.
	var wait time.Duration
	// i indexes one second in the window.
	for i := range sup.calls {
		// slot holds the net outcomes in this second.
		slot := &sup.calls[i]
		if slot.balance == 0 {
			continue
		}
		// remaining is positive for calls in the last minute.
		remaining := time.Minute - now.Sub(slot.at)
		if remaining > 0 {
			balance += slot.balance
			if wait == 0 || remaining < wait {
				wait = remaining
			}
		}
	}
	// healthy requires both a passing probe and at most half the calls failing.
	healthy := sup.healthFails == 0 && balance >= 0
	m.setStateLocked(sup, StateReady, healthy, sup.status.Reason, sup.status.Era, sup.status.ProtocolVersion)
	return wait
}

// checkHealth runs one health check with a 10 s timeout: server/discover
// for modern upstreams, ping for legacy ones. It reports success.
func (m *Manager) checkHealth(sess *mcp.ClientSession, modern bool) bool {
	// check holds the health function, overridden by unit tests.
	check := m.healthFn
	if check == nil {
		check = defaultHealthCheck
	}
	// ctx bounds one health check.
	ctx, cancel := context.WithTimeout(m.runCtx, healthTimeout)
	defer cancel()
	if err := check(ctx, sess, modern); err != nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup holds the supervisor that owns the checked session.
	for _, sup := range m.sups {
		if sup.session == sess {
			sup.healthFails = 0
			m.updateHealthLocked(sup)
			break
		}
	}
	return true
}

// defaultHealthCheck runs server/discover for modern upstreams and ping for
// legacy ones.
func defaultHealthCheck(ctx context.Context, sess *mcp.ClientSession, modern bool) error {
	if modern {
		_, err := sess.Discover(ctx, &mcp.DiscoverParams{})
		return err
	}
	return sess.Ping(ctx, &mcp.PingParams{})
}

// noteReadyExitLocked counts a Ready exit as a failure unless the server
// stayed Ready for 5 min; the caller holds m.mu.
func (m *Manager) noteReadyExitLocked(sup *supervisor) {
	if m.now().Sub(sup.readySince) >= readyResetAfter {
		sup.failures = 0
		return
	}
	sup.failures++
}

// recordFailure counts one dial failure, enters Failed, and keeps the last
// reason for the server page.
func (m *Manager) recordFailure(sup *supervisor, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sup.failures++
	m.setStateLocked(sup, StateFailed, false, reason, "", "")
}

// failureCount returns the consecutive failure count for backoff.
func (m *Manager) failureCount(sup *supervisor) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return sup.failures
}

// parkDisabled moves a supervisor through Stopping to Disabled, clearing
// failure counters so a re-enable starts fresh, and waits.
func (m *Manager) parkDisabled(sup *supervisor) {
	m.mu.Lock()
	// stopping reports whether a teardown runs below.
	stopping := sup.status.State != StateDisabled
	if stopping {
		m.setStateLocked(sup, StateStopping, false, "", "", "")
	}
	m.forgetContainerLocked(sup)
	// cleanup holds the connection teardown.
	cleanup := sup.cleanup
	m.mu.Unlock()
	if stopping {
		// ctx bounds the container stop.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if cleanup != nil {
			cleanup(ctx)
		}
	}
	m.mu.Lock()
	sup.session = nil
	sup.cleanup = nil
	sup.failures = 0
	sup.outages = 0
	sup.healthFails = 0
	m.setStateLocked(sup, StateDisabled, false, "", "", "")
	m.mu.Unlock()
	m.waitWake(sup)
}

// shutdownSup tears a supervisor connection down on manager Stop or delete.
func (m *Manager) shutdownSup(sup *supervisor) {
	m.mu.Lock()
	// cleanup holds the connection teardown.
	cleanup := sup.cleanup
	m.setStateLocked(sup, StateStopping, false, "", "", "")
	m.forgetContainerLocked(sup)
	m.mu.Unlock()
	if cleanup != nil {
		// ctx bounds the container stop.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cleanup(ctx)
	}
	m.mu.Lock()
	sup.session = nil
	sup.cleanup = nil
	sup.containerID = ""
	sup.containerName = ""
	sup.logs = nil
	m.setStateLocked(sup, StateDisabled, false, "", "", "")
	m.mu.Unlock()
}

// removeVolumes removes the cache volumes of a deleted server after its
// container is gone. A failure is logged; the periodic sweep retries it.
func (m *Manager) removeVolumes(sup *supervisor) {
	if m.rt == nil {
		return
	}
	m.mu.Lock()
	// slug holds the server slug that labels its volumes.
	slug := sup.slug
	m.mu.Unlock()
	// ctx bounds the volume removal.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := m.rt.RemoveServerVolumes(ctx, slug); err != nil {
		slog.Warn("upstream remove server volumes", "server", sup.id, "slug", slug, "error", err)
	}
}

// teardownRes stops one connection without touching supervisor status.
func (m *Manager) teardownRes(res dialResult) {
	if res.cleanup == nil {
		return
	}
	// ctx bounds the container stop.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res.cleanup(ctx)
}

// leaveReadyLocked ends the published Ready service of one supervisor before
// its slow teardown: it forgets the container so a stale docker event cannot
// match, drops the live session so Session and Ready stop being served, and
// publishes the state the exit ends in. The caller holds m.mu.
func (m *Manager) leaveReadyLocked(sup *supervisor, res dialResult, st State, reason string) {
	m.forgetContainerLocked(sup)
	m.clearSessionLocked(sup, res)
	m.setStateLocked(sup, st, false, reason, "", "")
}

// clearSessionLocked drops an ended session; the caller holds m.mu.
func (m *Manager) clearSessionLocked(sup *supervisor, res dialResult) {
	if sup.session == res.session {
		sup.session = nil
		sup.cleanup = nil
		sup.containerID = ""
		sup.containerName = ""
		sup.logs = nil
	}
}

// forgetContainerLocked clears the container ID and name before its stop so a
// docker die or oom event for the dying container cannot match this
// supervisor afterwards. The caller holds m.mu.
func (m *Manager) forgetContainerLocked(sup *supervisor) {
	sup.containerID = ""
	sup.containerName = ""
	sup.logs = nil
}

// supForContainer returns the supervisor that owns a container name.
func (m *Manager) supForContainer(name string) *supervisor {
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup holds one supervisor for the ownership check.
	for _, sup := range m.sups {
		if sup.containerName != "" && sup.containerName == name {
			return sup
		}
	}
	return nil
}

// storedCapsHashLocked returns the last stored capability hash for change
// detection across restarts; the caller holds m.mu.
func (m *Manager) storedCapsHashLocked(id string) string {
	// row holds the cached capability row; a missing row means no lists yet.
	row, err := m.store.GetServerCapabilities(m.runCtx, id)
	if err != nil {
		return ""
	}
	return row.Hash
}

// sleepOrWake waits d or until Apply, Retry, or Stop; it reports false on Stop.
func (m *Manager) sleepOrWake(sup *supervisor, d time.Duration) bool {
	select {
	case <-m.runCtx.Done():
		return false
	case <-sup.wake:
		return true
	case <-m.after(d):
		return true
	}
}

// waitWake blocks until Apply, Retry, enable, or Stop; it reports false on Stop.
func (m *Manager) waitWake(sup *supervisor) bool {
	select {
	case <-m.runCtx.Done():
		return false
	case <-sup.wake:
		return true
	}
}

// backoffFor returns the wait after n consecutive failures: 1 s doubling to
// a 60 s cap.
func backoffFor(n int) time.Duration {
	if n < 1 {
		n = 1
	}
	// d holds 1 s shifted by the failure count.
	d := time.Second << (n - 1)
	if d > 60*time.Second || d <= 0 {
		return 60 * time.Second
	}
	return d
}

// compactError trims a status reason to readable text. Multi-line bodies
// survive (the stderr tail is already capped at 50 lines), so a dial
// failure keeps every stderr line; only surrounding whitespace and a total
// byte cap apply.
func compactError(err error) string {
	// text holds the trimmed reason.
	text := strings.TrimSpace(err.Error())
	if len(text) > maxReasonBytes {
		// half is the byte budget for each end; the start names the failed step and the end holds the newest stderr.
		half := maxReasonBytes/2 - 8
		text = strings.ToValidUTF8(text[:half], "") + "\n[...]\n" + strings.ToValidUTF8(text[len(text)-half:], "")
	}
	return text
}

// dialRes carries one completed dial from the dial goroutine.
type dialRes struct {
	// res holds the established connection.
	res dialResult
	// err holds the dial failure.
	err error
}

// dialWatch runs one dial, aborting it on disable, Apply, Retry, or Stop so
// that disable moves from any state to Stopping without waiting out the
// handshake. An abandoned success is torn down immediately to avoid leaks;
// the Docker StopAll sweep is the second guard on shutdown.
func (m *Manager) dialWatch(parentCtx context.Context, row serverRow, sup *supervisor) (dialResult, error, bool) {
	// dial holds the connection function, overridden by unit tests.
	dial := m.dialFn
	if dial == nil {
		dial = m.dialServer
	}
	// opCtx bounds image pulls and container operations; the dial
	// functions bound each handshake separately. Cancel on abort only:
	// the deferred cancel releases the context after a completed dial,
	// whose session no longer depends on it.
	opCtx, cancel := context.WithCancel(parentCtx)
	defer cancel()
	// ch carries the completed dial.
	ch := make(chan dialRes, 1)
	go func() {
		// res holds the established connection; err holds the dial failure.
		res, err := dial(opCtx, row, sup)
		ch <- dialRes{res: res, err: err}
	}()
	select {
	case <-m.runCtx.Done():
		cancel()
		m.abandonDial(ch)
		return dialResult{}, m.runCtx.Err(), true
	// A disable, Apply, or Retry during the dial aborts it; the loop
	// re-evaluates and restarts as needed.
	case <-sup.wake:
		cancel()
		m.abandonDial(ch)
		return dialResult{}, nil, true
	// out holds the completed dial on the fast path.
	case out := <-ch:
		return out.res, out.err, false
	}
}

// abandonDial tears down the result of an aborted dial. It waits up to 10 s
// so the supervisor is not blocked, then hands the wait to a goroutine: a
// dial that succeeds after the wait must still be torn down, or its session
// and container leak. The dial goroutine always sends on ch because the
// operation context is cancelled.
func (m *Manager) abandonDial(ch <-chan dialRes) {
	select {
	case out := <-ch:
		if out.err == nil {
			m.teardownRes(out.res)
		}
	case <-m.after(10 * time.Second):
		go func() {
			// out holds the late dial result for teardown on success.
			if out := <-ch; out.err == nil {
				m.teardownRes(out.res)
			}
		}()
	}
}

// setConnState records a handshake state change from inside dial. A
// wizard test dials without a supervisor and records nothing. A dial whose
// context ended was abandoned by dialWatch, and the supervisor owns the
// state from then on, so the change is dropped. The check runs under the
// manager lock, so it orders against the supervisor's own state changes
// after the abort.
func (m *Manager) setConnState(ctx context.Context, sup *supervisor, st State) {
	if sup == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	m.setStateLocked(sup, st, false, "", "", "")
}

// rowLoadRetryDelay spaces the wake retry after a transient row load error
// in the Ready service.
const rowLoadRetryDelay = 5 * time.Second

// ttlRefreshInterval spaces capability refreshes for upstreams that did
// not declare list-changed notifications (TDS 5.3.5, minimum 60 s).
const ttlRefreshInterval = 60 * time.Second

// scheduleRefresh debounces list-changed bursts into one capability refresh
// 500 ms after the last notification of a server.
func (m *Manager) scheduleRefresh(id string) {
	m.mu.Lock()
	// sup holds the supervisor for the generation bump.
	sup, ok := m.sups[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	sup.refreshGen++
	// gen holds this notification generation.
	gen := sup.refreshGen
	m.mu.Unlock()
	go func() {
		select {
		case <-m.runCtx.Done():
			return
		case <-m.after(debounceInterval):
		}
		m.mu.Lock()
		// cur holds the supervisor for the staleness check.
		cur, ok := m.sups[id]
		// fresh reports the latest generation on a Ready server.
		fresh := ok && cur.refreshGen == gen && cur.status.State == StateReady
		// sess holds the live session for the refresh.
		var sess *mcp.ClientSession
		if ok {
			sess = cur.session
		}
		m.mu.Unlock()
		if !fresh {
			return
		}
		m.refreshFor(id, sess, false)
	}()
}

// refreshCapabilities fetches and stores one server capability list: with
// retry at Ready entry or when there is no periodic refresh.
func (m *Manager) refreshCapabilities(sup *supervisor, retry bool) {
	m.mu.Lock()
	// sess holds the live session for the fetch.
	sess := sup.session
	m.mu.Unlock()
	m.refreshFor(sup.id, sess, retry)
}

// refreshFor requests one capability refresh of the live session sess. It
// stores through the test seam when set. A request for a session that is no
// longer live is dropped. A request that arrives while a flight runs marks
// it pending, so the flight fetches once more on the then-live session. With
// retry, a failed fetch backs off and repeats until it succeeds or Ready
// ends.
func (m *Manager) refreshFor(id string, sess *mcp.ClientSession, retry bool) {
	if m.refreshFn != nil {
		m.refreshFn(id, sess)
		return
	}
	if sess == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup holds the supervisor that owns the flight.
	sup, ok := m.sups[id]
	if !ok || sup.session != sess || sup.readyCtx == nil || sup.readyCtx.Err() != nil {
		return
	}
	if retry {
		sup.refreshRetry = true
	}
	if sup.refreshActive {
		sup.refreshPending = true
		return
	}
	sup.refreshActive = true
	sup.refreshPending = false
	go m.runRefreshFlight(id)
}

// runRefreshFlight is the single capability fetcher of one server, so
// fetches never overlap and stored lists keep request order. Each pass reads
// the live session and Ready context fresh, so a request made for a new
// session after a reconnect runs on that session. A pending mark triggers one
// more fetch. A retry backs off on the Ready context, never
// on the supervisor wake channel, and repeats until it succeeds. The flight
// clears its flags on every exit path.
func (m *Manager) runRefreshFlight(id string) {
	// attempt counts consecutive failed fetches of lastCtx.
	attempt := 0
	// lastCtx is the Ready context that attempt counts for.
	var lastCtx context.Context
	for {
		m.mu.Lock()
		// sup holds the supervisor, if it still exists, for this pass.
		sup, ok := m.sups[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		// sess and readyCtx hold the live session and its Ready lifetime.
		sess, readyCtx := sup.session, sup.readyCtx
		if sess == nil || readyCtx == nil || readyCtx.Err() != nil {
			sup.refreshActive, sup.refreshPending, sup.refreshRetry = false, false, false
			m.mu.Unlock()
			return
		}
		sup.refreshPending = false
		// fetch stores one capability fetch; tests replace it.
		fetch := m.fetchFn
		if fetch == nil {
			fetch = m.fetchAndStore
		}
		m.mu.Unlock()
		if readyCtx != lastCtx {
			attempt, lastCtx = 0, readyCtx
		}
		// ctx bounds one fetch to the Ready service and 60 s.
		ctx, cancel := context.WithTimeout(readyCtx, 60*time.Second)
		// span groups the list requests of this fetch.
		ctx, span := tracer().Start(ctx, "upstream.refresh_capabilities", trace.WithAttributes(
			tracing.KeyServerID.String(id), attribute.Int("signalbox.refresh.attempt", attempt+1)))
		err := fetch(ctx, id, sess)
		if err != nil {
			tracing.SetError(span, err)
		}
		span.End()
		cancel()
		if err != nil && readyCtx.Err() == nil {
			slog.WarnContext(ctx, "upstream refresh capabilities", "server", id, "error", err)
		}
		m.mu.Lock()
		// cur holds the supervisor after the fetch.
		cur, ok := m.sups[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		// sameGen reports the fetch ran for the still-live Ready generation.
		sameGen := cur.session == sess && cur.readyCtx == readyCtx && readyCtx.Err() == nil
		// live reports any live Ready generation, possibly a newer one.
		live := cur.session != nil && cur.readyCtx != nil && cur.readyCtx.Err() == nil
		if err == nil && sameGen {
			cur.refreshRetry = false
			attempt = 0
		}
		if !live {
			cur.refreshActive, cur.refreshPending, cur.refreshRetry = false, false, false
			m.mu.Unlock()
			return
		}
		// settled skips backoff only if no retry is due. With no TTL refresh,
		// a notification needs its own retry even after a prior fetch succeeded.
		settled := err == nil || !sameGen || (!cur.refreshRetry && !cur.listChanged)
		if settled {
			if cur.refreshPending {
				m.mu.Unlock()
				continue
			}
			cur.refreshActive = false
			m.mu.Unlock()
			return
		}
		m.mu.Unlock()
		attempt++
		if m.sleepCtx(readyCtx, backoffFor(attempt)) {
			continue
		}
		// The Ready context ended during backoff. Continue only when a newer
		// generation already handed its refresh to this flight.
		m.mu.Lock()
		cur, ok = m.sups[id]
		if !ok {
			m.mu.Unlock()
			return
		}
		if cur.refreshPending && cur.session != nil && cur.readyCtx != nil && cur.readyCtx.Err() == nil {
			m.mu.Unlock()
			continue
		}
		cur.refreshActive, cur.refreshPending, cur.refreshRetry = false, false, false
		m.mu.Unlock()
		return
	}
}

// sleepCtx waits d or until ctx ends, without touching the supervisor
// wake channel.
func (m *Manager) sleepCtx(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-m.after(d):
		return true
	}
}

// cancelReady ends the Ready-scoped fetch context of one supervisor.
func (m *Manager) cancelReady(sup *supervisor) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if sup.readyCancel != nil {
		sup.readyCancel()
		sup.readyCancel = nil
	}
	sup.readyCtx = nil
	sup.refreshPending = false
	sup.refreshRetry = false
}

// fetchAndStore fetches all list pages and stores them with a content
// hash, era, protocol version, and server info. Era and metadata update
// even when the lists are unchanged; the callback fires only on hash
// change. The caller logs the returned error.
// declaredLists reports which list methods the server declares in its
// capabilities, so undeclared lists are skipped instead of fetched. A
// tools-only upstream would otherwise fail prompts/list with -32601 and
// never cache anything. Templates ride on the resources capability.
func declaredLists(ctx context.Context, sess *mcp.ClientSession) (tools, prompts, resources bool) {
	// init holds the legacy initialize result when present.
	if init := sess.InitializeResult(); init != nil && init.Capabilities != nil {
		// caps holds the declared server capabilities.
		caps := init.Capabilities
		return caps.Tools != nil, caps.Prompts != nil, caps.Resources != nil
	}
	// Modern sessions discover capabilities once per fetch; on failure
	// fall back to fetching everything, as before.
	discovered, err := sess.Discover(ctx, &mcp.DiscoverParams{})
	if err != nil || discovered.Capabilities == nil {
		return true, true, true
	}
	// caps holds the discovered server capabilities.
	caps := discovered.Capabilities
	return caps.Tools != nil, caps.Prompts != nil, caps.Resources != nil
}

func (m *Manager) fetchAndStore(ctx context.Context, id string, sess *mcp.ClientSession) error {
	// wantTools, wantPrompts and wantResources select the declared lists.
	wantTools, wantPrompts, wantResources := declaredLists(ctx, sess)
	// tools holds every tool page.
	var tools []*mcp.Tool
	if wantTools {
		// err holds the tool list failure.
		var err error
		tools, err = fetchAllTools(ctx, sess)
		if err != nil {
			return err
		}
	}
	// prompts holds every prompt page.
	var prompts []*mcp.Prompt
	if wantPrompts {
		// err holds the prompt list failure.
		var err error
		prompts, err = fetchAllPrompts(ctx, sess)
		if err != nil {
			return err
		}
	}
	// resources holds every resource page.
	var resources []*mcp.Resource
	if wantResources {
		// err holds the resource list failure.
		var err error
		resources, err = fetchAllResources(ctx, sess)
		if err != nil {
			return err
		}
	}
	// templates holds every template page.
	var templates []*mcp.ResourceTemplate
	if wantResources {
		// err holds the template list failure.
		var err error
		templates, err = fetchAllTemplates(ctx, sess)
		if err != nil {
			return err
		}
	}
	// Sort the lists so the content hash ignores upstream list order.
	sort.Slice(tools, func(i, j int) bool { return toolName(tools[i]) < toolName(tools[j]) })
	sort.Slice(prompts, func(i, j int) bool { return promptName(prompts[i]) < promptName(prompts[j]) })
	sort.Slice(resources, func(i, j int) bool { return resourceURI(resources[i]) < resourceURI(resources[j]) })
	sort.Slice(templates, func(i, j int) bool { return templateURI(templates[i]) < templateURI(templates[j]) })
	// toolsJSON and friends hold the encoded capability columns.
	toolsJSON, promptsJSON, resourcesJSON, templatesJSON, hash, err := store.MarshalLists(tools, prompts, resources, templates)
	if err != nil {
		return err
	}
	m.mu.Lock()
	// sup holds the supervisor for the change check.
	sup, ok := m.sups[id]
	// current reports the fetch still belongs to the live session; a
	// concurrent restart must not store stale lists.
	current := ok && (sess == nil || sup.session == sess)
	// instructions holds the upstream server instructions for the store row.
	instructions := ""
	if ok {
		instructions = sup.instructions
	}
	// The hash covers the instructions too, so a changed text resyncs the
	// gateway. A server without instructions keeps its list-only hash.
	if instructions != "" {
		// sum holds the digest over the list hash and the instructions.
		sum := sha256.Sum256([]byte(hash + "\n" + instructions))
		hash = hex.EncodeToString(sum[:])
	}
	// changed reports a new hash since the last store.
	changed := current && hash != sup.lastCapsHash
	// era holds the cached era for the store row.
	era := ""
	// version holds the cached protocol version for the store row.
	version := ""
	// info holds the cached server info JSON.
	info := "{}"
	if ok {
		era = sup.status.Era
		version = sup.status.ProtocolVersion
		if sup.serverInfo != "" {
			info = sup.serverInfo
		}
	}
	m.mu.Unlock()
	if !current {
		return nil
	}
	if err := m.store.UpsertServerCapabilities(ctx, db.UpsertServerCapabilitiesParams{
		ServerID: id, Tools: toolsJSON, Prompts: promptsJSON,
		Resources: resourcesJSON, Templates: templatesJSON, Hash: hash,
		Era: era, ProtocolVersion: version, ServerInfo: info,
		Instructions: instructions, FetchedAt: m.now().UnixMilli(),
	}); err != nil {
		return err
	}
	m.mu.Lock()
	// sup holds the supervisor for the hash update.
	if sup, ok := m.sups[id]; ok && (sess == nil || sup.session == sess) {
		sup.lastCapsHash = hash
	}
	// cb holds the capability callback fired outside the lock.
	cb := m.onCaps
	m.mu.Unlock()
	if changed && cb != nil {
		cb(id)
	}
	return nil
}

// toolName returns the tool name, empty for a nil entry.
func toolName(tool *mcp.Tool) string {
	if tool == nil {
		return ""
	}
	return tool.Name
}

// promptName returns the prompt name, empty for a nil entry.
func promptName(prompt *mcp.Prompt) string {
	if prompt == nil {
		return ""
	}
	return prompt.Name
}

// resourceURI returns the resource URI, empty for a nil entry.
func resourceURI(resource *mcp.Resource) string {
	if resource == nil {
		return ""
	}
	return resource.URI
}

// templateURI returns the template string, empty for a nil entry.
func templateURI(template *mcp.ResourceTemplate) string {
	if template == nil {
		return ""
	}
	return template.URITemplate
}

// maxListPages bounds the list pages fetched from one upstream, so a server
// that never ends its cursor chain cannot loop the refresh forever.
const maxListPages = 100

// fetchPages collects every item across list pages and stops with an error
// after maxListPages pages.
func fetchPages[T any](ctx context.Context, page func(ctx context.Context, cursor string) ([]T, string, error)) ([]T, error) {
	// out holds the accumulated items.
	var out []T
	// cursor holds the pagination position.
	cursor := ""
	for range maxListPages {
		// items holds one page and next the cursor of the following page.
		items, next, err := page(ctx, cursor)
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
		if next == "" {
			return out, nil
		}
		cursor = next
	}
	return nil, fmt.Errorf("upstream: list has more than %d pages", maxListPages)
}

// fetchAllTools returns every tool across list pages.
func fetchAllTools(ctx context.Context, sess *mcp.ClientSession) ([]*mcp.Tool, error) {
	return fetchPages(ctx, func(ctx context.Context, cursor string) ([]*mcp.Tool, string, error) {
		// page holds one tool list page.
		page, err := sess.ListTools(ctx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, "", err
		}
		return page.Tools, page.NextCursor, nil
	})
}

// fetchAllPrompts returns every prompt across list pages.
func fetchAllPrompts(ctx context.Context, sess *mcp.ClientSession) ([]*mcp.Prompt, error) {
	return fetchPages(ctx, func(ctx context.Context, cursor string) ([]*mcp.Prompt, string, error) {
		// page holds one prompt list page.
		page, err := sess.ListPrompts(ctx, &mcp.ListPromptsParams{Cursor: cursor})
		if err != nil {
			return nil, "", err
		}
		return page.Prompts, page.NextCursor, nil
	})
}

// fetchAllResources returns every resource across list pages.
func fetchAllResources(ctx context.Context, sess *mcp.ClientSession) ([]*mcp.Resource, error) {
	return fetchPages(ctx, func(ctx context.Context, cursor string) ([]*mcp.Resource, string, error) {
		// page holds one resource list page.
		page, err := sess.ListResources(ctx, &mcp.ListResourcesParams{Cursor: cursor})
		if err != nil {
			return nil, "", err
		}
		return page.Resources, page.NextCursor, nil
	})
}

// fetchAllTemplates returns every resource template across list pages, and
// none for an upstream that answers method not found.
func fetchAllTemplates(ctx context.Context, sess *mcp.ClientSession) ([]*mcp.ResourceTemplate, error) {
	return fetchPages(ctx, func(ctx context.Context, cursor string) ([]*mcp.ResourceTemplate, string, error) {
		// page holds one template list page.
		page, err := sess.ListResourceTemplates(ctx, &mcp.ListResourceTemplatesParams{Cursor: cursor})
		// rpcErr holds the JSON-RPC error of the list call.
		var rpcErr *jsonrpc.Error
		if errors.As(err, &rpcErr) && rpcErr.Code == jsonrpc.CodeMethodNotFound {
			// Templates are optional under the resources capability, so an
			// upstream that does not implement the method has none.
			return nil, "", nil
		}
		if err != nil {
			return nil, "", err
		}
		return page.ResourceTemplates, page.NextCursor, nil
	})
}

// watchEvents restarts servers whose containers die or run out of memory.
func (m *Manager) watchEvents() {
	if m.rt == nil {
		return
	}
	// events carries die and oom events for this installation.
	events := m.rt.Events(m.runCtx)
	for {
		select {
		case <-m.runCtx.Done():
			return
		case ev, ok := <-events:
			if !ok {
				return
			}
			m.handleDockerEvent(ev.ContainerID)
		}
	}
}

// handleDockerEvent marks the owner of a dead container for restart. It
// matches the unique container ID, so a late event for a replaced container
// that reused the same name cannot evict its replacement. Empty, unknown, or
// already-forgotten IDs are ignored. Lookup and eviction share one lock hold.
func (m *Manager) handleDockerEvent(containerID string) {
	if containerID == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// sup holds one supervisor for the container ID match.
	for _, sup := range m.sups {
		if sup.containerID == containerID {
			sup.evicted = true
			m.pokeLocked(sup)
			return
		}
	}
}
