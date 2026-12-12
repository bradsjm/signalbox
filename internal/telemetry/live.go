package telemetry

import (
	"slices"
	"sort"
	"sync"
	"time"

	"signalbox/internal/store/db"
)

// Live state sizing from TDS section 5.6.3.
const (
	// ringSlots is the slot count of both the per-second and per-minute rings.
	ringSlots = 60
	// durationSamples is the number of recent durations kept per edge for the p95.
	durationSamples = 64
	// topToolEdges is the number of tool edges in a snapshot.
	topToolEdges = 50
	// activeWindow is how recent a request must be for Active presence.
	activeWindow = 60 * time.Second
	// idleWindow is how recent a request must be for Idle presence.
	idleWindow = 24 * time.Hour
	// subscriberBuffer is the delta buffer of one subscriber; a full buffer drops deltas.
	subscriberBuffer = 8
	// deltaCallCap bounds the call summaries kept for one delta window.
	deltaCallCap = 1000
	// shortWindowMinutes is the length of the short edge window in one-minute slots.
	shortWindowMinutes = 5
	// kindTool is the Call.Kind value of a tool call.
	kindTool = "tool"
)

// Presence values of a client.
const (
	// PresenceActive means a request finished in the last 60 s.
	PresenceActive = "active"
	// PresenceIdle means the last request finished within 24 h.
	PresenceIdle = "idle"
	// PresenceOffline means no request finished within 24 h.
	PresenceOffline = "offline"
)

// ClientLive is one downstream client in the live state.
type ClientLive struct {
	// OpenSessions is the number of open legacy sessions of the client.
	OpenSessions int `json:"openSessions"`
	// ID is the client ID.
	ID string `json:"id"`
	// AgentName is the last seen clientInfo name.
	AgentName string `json:"agentName"`
	// AgentVersion is the last seen clientInfo version.
	AgentVersion string `json:"agentVersion"`
	// Era is the last seen protocol era.
	Era string `json:"era"`
	// ProtocolVersion is the last seen MCP protocol version, empty when unknown.
	ProtocolVersion string `json:"protocolVersion"`
	// SourceIP is the last seen remote address host of the client connection,
	// empty when unknown. Behind a reverse proxy it is the proxy address.
	SourceIP string `json:"sourceIp"`
	// Presence is active, idle, or offline.
	Presence string `json:"presence"`
	// LastSeen is the time of the last request.
	LastSeen time.Time `json:"lastSeen"`
}

// ServerLive is one upstream server in the live state.
type ServerLive struct {
	// ID is the server ID.
	ID string `json:"id"`
	// State is the supervisor state name.
	State string `json:"state"`
	// Healthy is the health flag, meaningful in the Ready state.
	Healthy bool `json:"healthy"`
	// CPUPercent is the container CPU use in percent of one CPU, absent for
	// remote servers, outside the Ready state, and before the second sample.
	CPUPercent *float64 `json:"cpuPercent,omitempty"`
	// MemoryBytes is the container memory use without reclaimable page cache, absent like CPUPercent.
	MemoryBytes *uint64 `json:"memoryBytes,omitempty"`
	// MemoryLimitBytes is the container memory limit, absent like CPUPercent.
	MemoryLimitBytes *uint64 `json:"memoryLimitBytes,omitempty"`
}

// EdgeStats holds the counters shared by edges and tool edges.
type EdgeStats struct {
	// Calls60s counts finished calls in the last 60 one-second slots.
	Calls60s int `json:"calls60s"`
	// Errors60s counts error outcomes in the last 60 one-second slots.
	Errors60s int `json:"errors60s"`
	// Calls60m counts finished calls in the last 60 one-minute slots.
	Calls60m int `json:"calls60m"`
	// Errors60m counts error outcomes in the last 60 one-minute slots.
	Errors60m int `json:"errors60m"`
	// Calls5m counts finished calls in the last 5 one-minute slots.
	Calls5m int `json:"calls5m"`
	// Errors5m counts error outcomes in the last 5 one-minute slots.
	Errors5m int `json:"errors5m"`
	// P95Ms is the 95th percentile of the last 64 durations, in milliseconds.
	P95Ms float64 `json:"p95Ms"`
	// LastTool is the exposed name of the last tool call.
	LastTool string `json:"lastTool"`
	// LastCallAt is the time of the last finished call.
	LastCallAt time.Time `json:"lastCallAt"`
}

// EdgeLive is one client to server edge in the live state.
type EdgeLive struct {
	// ClientID is the calling client.
	ClientID string `json:"clientId"`
	// ServerID is the called server.
	ServerID string `json:"serverId"`
	// InFlight is the number of calls running on the edge.
	InFlight int `json:"inFlight"`
	// EdgeStats holds the edge counters, flattened in JSON.
	EdgeStats
}

// ToolEdgeLive is one client, server, and tool edge in the live state.
type ToolEdgeLive struct {
	// ClientID is the calling client.
	ClientID string `json:"clientId"`
	// ServerID is the called server.
	ServerID string `json:"serverId"`
	// Tool is the exposed tool name.
	Tool string `json:"tool"`
	// EdgeStats holds the tool edge counters, flattened in JSON.
	EdgeStats
}

// LiveSnapshot is the full live state for a new SSE connection.
type LiveSnapshot struct {
	// Seq is the Seq of the last delta emitted before this snapshot.
	// A subscriber applies deltas with a greater Seq.
	Seq uint64 `json:"seq"`
	// At is the snapshot time.
	At time.Time `json:"at"`
	// Clients lists all clients seen, ordered by ID.
	Clients []ClientLive `json:"clients"`
	// Servers lists all servers that reported a state, ordered by ID.
	Servers []ServerLive `json:"servers"`
	// Edges lists all client to server edges, ordered by client then server.
	Edges []EdgeLive `json:"edges"`
	// ToolEdges lists the top 50 tool edges by calls in the last 60 min.
	ToolEdges []ToolEdgeLive `json:"toolEdges"`
}

// CallSummary is one finished call in a delta. Its JSON fields equal those
// of api.CallRecord, so a streamed row and a stored row render the same.
type CallSummary struct {
	// ID is the call record ID.
	ID string `json:"id"`
	// Started is the time the request arrived.
	Started time.Time `json:"startedAt"`
	// DurationMs is the handler wall time in milliseconds.
	DurationMs int64 `json:"durationMs"`
	// ClientID is the calling client.
	ClientID string `json:"clientId"`
	// AgentName is the downstream clientInfo name.
	AgentName string `json:"agentName"`
	// AgentVersion is the downstream clientInfo version.
	AgentVersion string `json:"agentVersion"`
	// Era is modern or legacy.
	Era string `json:"era"`
	// ServerID is the owning server, empty for denied and unknown calls.
	ServerID string `json:"serverId"`
	// Kind is tool, prompt, or resource.
	Kind string `json:"kind"`
	// Name is the exposed tool, prompt, or resource URI.
	Name string `json:"name"`
	// Outcome is the call outcome code.
	Outcome string `json:"outcome"`
	// Error is the short error text.
	Error string `json:"error"`
	// HasPayload is true when the stored record has a captured payload.
	HasPayload bool `json:"hasPayload"`
}

// ActivityItem is one activity event in a delta. Its JSON fields equal those
// of api.ActivityEvent.
type ActivityItem struct {
	// ID is the event ID.
	ID string `json:"id"`
	// At is the event time.
	At time.Time `json:"at"`
	// Actor is admin, system, or client.
	Actor string `json:"actor"`
	// Type is the dotted event type, for example server.created.
	Type string `json:"type"`
	// SubjectType names the kind of the subject.
	SubjectType string `json:"subjectType"`
	// SubjectID is the ID of the subject row.
	SubjectID string `json:"subjectId"`
	// Summary is a short sentence without secret values.
	Summary string `json:"summary"`
}

// LiveDelta is one batch of live changes. Edge, tool edge, client, and server
// entries carry absolute values, so applying a delta twice is harmless.
// Subscribers must not modify the slices.
type LiveDelta struct {
	// Seq increases by one for every non-empty delta. A subscriber never
	// sees a gap: one that falls behind is closed and must reconnect with
	// a fresh Snapshot, whose Seq orders it against later deltas.
	Seq uint64 `json:"seq"`
	// At is the time the delta was built.
	At time.Time `json:"at"`
	// Calls lists the calls finished in this window.
	Calls []CallSummary `json:"calls"`
	// CallsTruncated is true when the window held more calls than the cap.
	CallsTruncated bool `json:"callsTruncated"`
	// Edges lists the edges whose counters changed.
	Edges []EdgeLive `json:"edges"`
	// ToolEdges lists the tool edges whose counters changed.
	ToolEdges []ToolEdgeLive `json:"toolEdges"`
	// Activity lists the activity events recorded in this window.
	Activity []ActivityItem `json:"activity"`
	// Clients lists the clients whose data or presence changed.
	Clients []ClientLive `json:"clients"`
	// Servers lists the servers whose state changed.
	Servers []ServerLive `json:"servers"`
}

// slot is one ring slot; epoch tags which second or minute it holds.
type slot struct {
	// epoch is the Unix second or minute of the slot contents.
	epoch int64
	// calls counts finished calls in the slot.
	calls int
	// errors counts error outcomes in the slot.
	errors int
}

// bump adds one call to the slot, clearing stale contents first.
func (s *slot) bump(epoch int64, isErr bool) {
	if s.epoch != epoch {
		*s = slot{epoch: epoch}
	}
	s.calls++
	if isErr {
		s.errors++
	}
}

// sumSlots adds the slots whose epoch lies in the last window epochs up to nowEpoch.
func sumSlots(slots *[ringSlots]slot, nowEpoch, window int64) (calls, errs int) {
	// s holds one ring slot.
	for _, s := range slots {
		if s.epoch > nowEpoch-window && s.epoch <= nowEpoch {
			calls += s.calls
			errs += s.errors
		}
	}
	return calls, errs
}

// counts is the comparable counter part of EdgeStats used to detect changes.
type counts struct {
	// calls60s mirrors EdgeStats.Calls60s.
	calls60s int
	// errors60s mirrors EdgeStats.Errors60s.
	errors60s int
	// calls60m mirrors EdgeStats.Calls60m.
	calls60m int
	// errors60m mirrors EdgeStats.Errors60m.
	errors60m int
	// calls5m mirrors EdgeStats.Calls5m.
	calls5m int
	// errors5m mirrors EdgeStats.Errors5m.
	errors5m int
}

// edgeState holds the counters of one edge or tool edge.
type edgeState struct {
	// secs is the ring of one-second slots.
	secs [ringSlots]slot
	// mins is the ring of one-minute slots.
	mins [ringSlots]slot
	// durations is the ring of the last durations.
	durations [durationSamples]time.Duration
	// durCount is the number of valid entries in durations.
	durCount int
	// durPos is the next write index in durations.
	durPos int
	// lastTool is the exposed name of the last tool call.
	lastTool string
	// lastCall is the time of the last finished call.
	lastCall time.Time
	// inFlight is the number of calls running on the edge.
	inFlight int
	// dirty is true when a call finished or the in-flight count changed since the last delta.
	dirty bool
	// announced holds the counters sent in the last delta.
	announced counts
}

// observe records one finished call on the edge.
func (e *edgeState) observe(now time.Time, c Call, isErr bool) {
	e.secs[now.Unix()%ringSlots].bump(now.Unix(), isErr)
	e.mins[(now.Unix()/60)%ringSlots].bump(now.Unix()/60, isErr)
	e.durations[e.durPos] = c.Duration
	e.durPos = (e.durPos + 1) % durationSamples
	if e.durCount < durationSamples {
		e.durCount++
	}
	if c.Kind == kindTool {
		e.lastTool = c.Name
	}
	e.lastCall = now
	e.dirty = true
}

// counts returns the window counters at time now.
func (e *edgeState) counts(now time.Time) counts {
	// c holds the window sums.
	var c counts
	c.calls60s, c.errors60s = sumSlots(&e.secs, now.Unix(), ringSlots)
	c.calls60m, c.errors60m = sumSlots(&e.mins, now.Unix()/60, ringSlots)
	c.calls5m, c.errors5m = sumSlots(&e.mins, now.Unix()/60, shortWindowMinutes)
	return c
}

// stats combines the window sums with the last call and latency samples.
func (e *edgeState) stats(c counts) EdgeStats {
	return EdgeStats{
		Calls60s: c.calls60s, Errors60s: c.errors60s,
		Calls60m: c.calls60m, Errors60m: c.errors60m,
		Calls5m: c.calls5m, Errors5m: c.errors5m,
		P95Ms: e.p95Ms(), LastTool: e.lastTool, LastCallAt: e.lastCall,
	}
}

// p95Ms returns the nearest-rank 95th percentile of the kept durations in milliseconds.
func (e *edgeState) p95Ms() float64 {
	if e.durCount == 0 {
		return 0
	}
	// sorted holds a local copy so sorting cannot change the next sample to evict.
	sorted := e.durations
	slices.Sort(sorted[:e.durCount])
	// rank is the one-based nearest rank: ceil(0.95 * n).
	rank := (e.durCount*95 + 99) / 100
	return float64(sorted[rank-1]) / float64(time.Millisecond)
}

// clientState holds one client in the live state.
type clientState struct {
	// info holds the labels; Presence is computed on read.
	info ClientLive
	// dirty is true when the labels or last seen time changed since the last delta.
	dirty bool
	// announced is the presence sent in the last delta.
	announced string
	// announcedSessions is the open session count sent in the last delta.
	announcedSessions int
	// persist is true when the last seen data waits for the next database write.
	persist bool
}

// serverState holds one server in the live state.
type serverState struct {
	// info holds the state and health flag.
	info ServerLive
	// dirty is true when the state changed since the last delta.
	dirty bool
}

// edgeKey identifies a client to server edge.
type edgeKey struct {
	// client is the client ID.
	client string
	// server is the server ID.
	server string
}

// toolKey identifies a client, server, and tool edge.
type toolKey struct {
	// client is the client ID.
	client string
	// server is the server ID.
	server string
	// tool is the exposed tool name.
	tool string
}

// subscriber is one delta receiver.
type subscriber struct {
	// ch carries deltas; a full buffer drops them.
	ch chan LiveDelta
}

// live is the in-memory live state of TDS section 5.6.3.
type live struct {
	// now returns the current time; tests inject a fake clock.
	now func() time.Time
	// mu guards all fields below.
	mu sync.Mutex
	// clients maps client ID to its state.
	clients map[string]*clientState
	// servers maps server ID to its state.
	servers map[string]*serverState
	// edges maps client and server to the edge counters.
	edges map[edgeKey]*edgeState
	// tools maps client, server, and tool to the tool edge counters.
	tools map[toolKey]*edgeState
	// subs holds the active subscribers.
	subs map[*subscriber]struct{}
	// seq is the Seq of the last emitted delta.
	seq uint64
	// pending holds the calls finished since the last delta.
	pending []CallSummary
	// truncated is true when pending hit deltaCallCap.
	truncated bool
	// pendingActivity holds the activity events recorded since the last delta.
	pendingActivity []ActivityItem
	// sessions returns the open legacy session count per client ID, or is nil.
	sessions func() map[string]int
	// gone holds the IDs of deleted servers and clients. Calls and state
	// reports that finish after the delete skip them, so a deleted entry
	// never returns to the snapshots. IDs are ULIDs and are never reused.
	gone map[string]struct{}
}

// newLive creates an empty live state on the given clock.
func newLive(now func() time.Time) *live {
	return &live{
		now:     now,
		clients: map[string]*clientState{},
		servers: map[string]*serverState{},
		edges:   map[edgeKey]*edgeState{},
		tools:   map[toolKey]*edgeState{},
		subs:    map[*subscriber]struct{}{},
		gone:    map[string]struct{}{},
	}
}

// goneLocked reports whether a deleted server or client has the ID. The
// caller holds l.mu.
func (l *live) goneLocked(id string) bool {
	_, ok := l.gone[id]
	return ok
}

// IsErrorOutcome reports whether the outcome counts as an error:
// anything except ok, cancelled, and input_required.
func IsErrorOutcome(outcome string) bool {
	switch outcome {
	case "ok", "cancelled", "input_required":
		return false
	}
	return true
}

// sessionCounts returns the open session count per client ID. The caller
// must not hold l.mu, because the counter takes its own locks.
func (l *live) sessionCounts() map[string]int {
	if l.sessions == nil {
		return nil
	}
	return l.sessions()
}

// presence derives the presence of a client from its last seen time and its
// open session count; an open session keeps the client active.
func presence(now, lastSeen time.Time, sessions int) string {
	// age is the time since the last request.
	age := now.Sub(lastSeen)
	switch {
	case sessions > 0 || age < activeWindow:
		return PresenceActive
	case age < idleWindow:
		return PresenceIdle
	}
	return PresenceOffline
}

// recordCall updates the clients, edges, and tool edges from one finished call.
// Calls without a server ID (unknown names; denied calls carry the owner
// server ID) update the client only, so arbitrary tool names from a client
// cannot grow the edge maps.
func (l *live) recordCall(c Call) {
	// now is the finish time used for slots and presence.
	now := l.now()
	// isErr is true for error outcomes.
	isErr := IsErrorOutcome(c.Outcome)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seenLocked(c.ClientID, c.AgentName, c.AgentVersion, c.Era, "", "", now)
	if c.ServerID != "" && !l.goneLocked(c.ClientID) && !l.goneLocked(c.ServerID) {
		// ek keys the client to server edge.
		ek := edgeKey{c.ClientID, c.ServerID}
		// edge holds the counters of the client to server edge.
		edge := l.edges[ek]
		if edge == nil {
			edge = &edgeState{}
			l.edges[ek] = edge
		}
		edge.observe(now, c, isErr)
		if c.Kind == kindTool {
			// tk keys the tool edge.
			tk := toolKey{c.ClientID, c.ServerID, c.Name}
			// tool holds the counters of the tool edge.
			tool := l.tools[tk]
			if tool == nil {
				tool = &edgeState{}
				l.tools[tk] = tool
			}
			tool.observe(now, c, isErr)
		}
	}
	if len(l.pending) < deltaCallCap {
		l.pending = append(l.pending, CallSummary{
			ID: c.ID, Started: c.Started, DurationMs: c.Duration.Milliseconds(),
			ClientID: c.ClientID, AgentName: c.AgentName, AgentVersion: c.AgentVersion,
			Era: c.Era, ServerID: c.ServerID, Kind: c.Kind,
			Name: c.Name, Outcome: c.Outcome, Error: c.Error,
			HasPayload: c.payload != "",
		})
	} else {
		l.truncated = true
	}
}

// seenLocked updates one client and queues it for the database write. An
// empty field keeps the stored value, so a request without clientInfo does
// not erase the label and a finished call does not erase the address. The
// caller holds l.mu.
func (l *live) seenLocked(clientID, agentName, agentVersion, era, sourceIP, protocolVersion string, now time.Time) {
	if clientID == "" || l.goneLocked(clientID) {
		return
	}
	// cs holds the client state, created on first sight.
	cs := l.clients[clientID]
	if cs == nil {
		cs = &clientState{info: ClientLive{ID: clientID}}
		l.clients[clientID] = cs
	}
	if agentName != "" {
		cs.info.AgentName = agentName
	}
	if agentVersion != "" {
		cs.info.AgentVersion = agentVersion
	}
	if era != "" {
		cs.info.Era = era
	}
	if sourceIP != "" {
		cs.info.SourceIP = sourceIP
	}
	if protocolVersion != "" {
		cs.info.ProtocolVersion = protocolVersion
	}
	cs.info.LastSeen = now
	cs.dirty = true
	cs.persist = true
}

// Seen marks one client as seen now, for requests that are not finished
// calls, such as initialize and tools/list.
func (l *live) Seen(clientID, agentName, agentVersion, era, sourceIP, protocolVersion string) {
	// now is the time of the request.
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seenLocked(clientID, agentName, agentVersion, era, sourceIP, protocolVersion, now)
}

// InFlight adds delta to the running call count of one edge, never below
// zero, and marks the edge changed.
func (l *live) InFlight(clientID, serverID string, delta int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.goneLocked(clientID) || l.goneLocked(serverID) {
		return
	}
	// ek keys the client to server edge.
	ek := edgeKey{clientID, serverID}
	// edge holds the counters of the edge, created on first use.
	edge := l.edges[ek]
	if edge == nil {
		edge = &edgeState{}
		l.edges[ek] = edge
	}
	edge.inFlight = max(0, edge.inFlight+delta)
	edge.dirty = true
}

// restoreClients loads stored clients that the live state does not know yet.
func (l *live) restoreClients(rows []db.Client) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// row holds one stored client.
	for _, row := range rows {
		if !row.LastSeenAt.Valid || l.clients[row.ID] != nil {
			continue
		}
		l.clients[row.ID] = &clientState{info: ClientLive{
			ID: row.ID, AgentName: row.AgentName, AgentVersion: row.AgentVersion,
			Era: row.Era, SourceIP: row.SourceIp, ProtocolVersion: row.ProtocolVersion,
			LastSeen: time.UnixMilli(row.LastSeenAt.Int64).UTC(),
		}, dirty: true}
	}
}

// takePersist returns the flagged clients and clears their flags.
func (l *live) takePersist() []ClientLive {
	l.mu.Lock()
	defer l.mu.Unlock()
	// out holds the clients to write.
	var out []ClientLive
	// cs holds one client state.
	for _, cs := range l.clients {
		if cs.persist {
			cs.persist = false
			out = append(out, cs.info)
		}
	}
	return out
}

// ServerState records the state and health flag of one upstream server.
func (l *live) ServerState(serverID, state string, healthy bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.goneLocked(serverID) {
		return
	}
	// ss holds the server state, created on first report.
	ss := l.servers[serverID]
	if ss == nil {
		ss = &serverState{info: ServerLive{ID: serverID}, dirty: true}
		l.servers[serverID] = ss
	} else if ss.info.State != state || ss.info.Healthy != healthy {
		ss.dirty = true
	}
	ss.info.State = state
	ss.info.Healthy = healthy
	// Container statistics only describe a Ready container, so any other state clears them.
	if state != "Ready" && ss.info.CPUPercent != nil {
		ss.info.CPUPercent, ss.info.MemoryBytes, ss.info.MemoryLimitBytes = nil, nil, nil
		ss.dirty = true
	}
}

// CapabilitiesChanged schedules a server delta even if the connection stayed Ready.
func (l *live) CapabilitiesChanged(serverID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// The UI refetches the cached lists of each server in the delta.
	if ss := l.servers[serverID]; ss != nil {
		ss.dirty = true
	}
}

// ServerStats records one container statistics sample of a Ready server and
// marks the server changed. Samples of unknown, deleted, or not Ready
// servers are ignored, so a late sample cannot outlive the state change that
// cleared the values.
func (l *live) ServerStats(serverID string, cpuPercent float64, memoryBytes, memoryLimitBytes uint64) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.goneLocked(serverID) {
		return
	}
	// ss holds the server state; statistics never create one.
	ss := l.servers[serverID]
	if ss == nil || ss.info.State != "Ready" {
		return
	}
	// Fresh pointers keep snapshots that copied the previous values unchanged.
	ss.info.CPUPercent, ss.info.MemoryBytes, ss.info.MemoryLimitBytes = &cpuPercent, &memoryBytes, &memoryLimitBytes
	ss.dirty = true
}

// ForgetServer drops a deleted server and every edge and tool edge that
// calls it, so later snapshots no longer list them. Later state reports and
// calls of the server are ignored.
func (l *live) ForgetServer(serverID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gone[serverID] = struct{}{}
	delete(l.servers, serverID)
	// ek holds one edge key.
	for ek := range l.edges {
		if ek.server == serverID {
			delete(l.edges, ek)
		}
	}
	// tk holds one tool edge key.
	for tk := range l.tools {
		if tk.server == serverID {
			delete(l.tools, tk)
		}
	}
}

// ForgetClient drops a deleted client and every edge and tool edge it owns,
// so later snapshots no longer list them. Later calls of the client are
// ignored.
func (l *live) ForgetClient(clientID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.gone[clientID] = struct{}{}
	delete(l.clients, clientID)
	// ek holds one edge key.
	for ek := range l.edges {
		if ek.client == clientID {
			delete(l.edges, ek)
		}
	}
	// tk holds one tool edge key.
	for tk := range l.tools {
		if tk.client == clientID {
			delete(l.tools, tk)
		}
	}
}

// view returns the client with its presence at time now and its open session count.
func (cs *clientState) view(now time.Time, sessions int) ClientLive {
	// out holds the copy with computed presence.
	out := cs.info
	out.OpenSessions = sessions
	out.Presence = presence(now, cs.info.LastSeen, sessions)
	return out
}

// Snapshot returns the full live state at the current time.
func (l *live) Snapshot() LiveSnapshot {
	// sessions holds the open session counts, read before the lock.
	sessions := l.sessionCounts()
	l.mu.Lock()
	defer l.mu.Unlock()
	// now includes calls that finished while counting sessions.
	now := l.now()
	// snap holds the result; empty slices marshal as [].
	snap := LiveSnapshot{
		Seq: l.seq, At: now,
		Clients: []ClientLive{}, Servers: []ServerLive{},
		Edges: []EdgeLive{}, ToolEdges: []ToolEdgeLive{},
	}
	// cs holds one client state.
	for _, cs := range l.clients {
		snap.Clients = append(snap.Clients, cs.view(now, sessions[cs.info.ID]))
	}
	sort.Slice(snap.Clients, func(i, j int) bool { return snap.Clients[i].ID < snap.Clients[j].ID })
	// ss holds one server state.
	for _, ss := range l.servers {
		snap.Servers = append(snap.Servers, ss.info)
	}
	sort.Slice(snap.Servers, func(i, j int) bool { return snap.Servers[i].ID < snap.Servers[j].ID })
	snap.Edges = edgesLocked(now, l.edges, false)
	// tools holds the tool edges with calls in the last 60 min.
	var tools []ToolEdgeLive
	// tk and te hold one tool edge key and state.
	for tk, te := range l.tools {
		// c holds the tool window sums. Only active tools need a percentile.
		c := te.counts(now)
		if c.calls60m > 0 {
			tools = append(tools, ToolEdgeLive{ClientID: tk.client, ServerID: tk.server, Tool: tk.tool, EdgeStats: te.stats(c)})
		}
	}
	sort.Slice(tools, func(i, j int) bool {
		// a and b hold the two tool edges to compare.
		a, b := tools[i], tools[j]
		if a.Calls60m != b.Calls60m {
			return a.Calls60m > b.Calls60m
		}
		if a.ClientID != b.ClientID {
			return a.ClientID < b.ClientID
		}
		if a.ServerID != b.ServerID {
			return a.ServerID < b.ServerID
		}
		return a.Tool < b.Tool
	})
	if len(tools) > topToolEdges {
		tools = tools[:topToolEdges]
	}
	if tools != nil {
		snap.ToolEdges = tools
	}
	return snap
}

// collectLocked returns one entry per edge state in m, built by build and
// ordered by less; with changedOnly it returns only the edges that changed
// since the last delta and marks them announced. It serves edges and tool
// edges alike. The caller holds l.mu.
func collectLocked[K comparable, T any](now time.Time, m map[K]*edgeState, changedOnly bool, build func(K, *edgeState, EdgeStats) T, less func(a, b T) bool) []T {
	// out holds the selected entries.
	out := []T{}
	// k and e hold one key and state.
	for k, e := range m {
		// Empty windows stay empty until observe or InFlight marks the edge dirty.
		if changedOnly && !e.dirty && e.announced == (counts{}) {
			continue
		}
		// c holds the current window counters.
		c := e.counts(now)
		if changedOnly {
			if !e.dirty && c == e.announced {
				continue
			}
			e.dirty = false
			e.announced = c
		}
		out = append(out, build(k, e, e.stats(c)))
	}
	sort.Slice(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

// edgesLocked returns the client to server edges ordered by client then
// server. The caller holds l.mu.
func edgesLocked(now time.Time, m map[edgeKey]*edgeState, changedOnly bool) []EdgeLive {
	return collectLocked(now, m, changedOnly,
		func(k edgeKey, e *edgeState, st EdgeStats) EdgeLive {
			return EdgeLive{ClientID: k.client, ServerID: k.server, InFlight: e.inFlight, EdgeStats: st}
		},
		func(a, b EdgeLive) bool {
			if a.ClientID != b.ClientID {
				return a.ClientID < b.ClientID
			}
			return a.ServerID < b.ServerID
		})
}

// toolEdgesLocked returns the tool edges ordered by client, server, then
// tool. The caller holds l.mu.
func toolEdgesLocked(now time.Time, m map[toolKey]*edgeState, changedOnly bool) []ToolEdgeLive {
	return collectLocked(now, m, changedOnly,
		func(k toolKey, _ *edgeState, st EdgeStats) ToolEdgeLive {
			return ToolEdgeLive{ClientID: k.client, ServerID: k.server, Tool: k.tool, EdgeStats: st}
		},
		func(a, b ToolEdgeLive) bool {
			if a.ClientID != b.ClientID {
				return a.ClientID < b.ClientID
			}
			if a.ServerID != b.ServerID {
				return a.ServerID < b.ServerID
			}
			return a.Tool < b.Tool
		})
}

// emitDelta sends one delta to every subscriber when anything changed.
// The send never blocks: a subscriber with a full buffer is removed and its
// channel closed, so its consumer reconnects and starts from a fresh Snapshot
// instead of holding stale state.
func (l *live) emitDelta() {
	// sessions holds the open session counts, read before the lock.
	sessions := l.sessionCounts()
	l.mu.Lock()
	defer l.mu.Unlock()
	// now includes calls that finished while counting sessions.
	now := l.now()
	// d holds the delta under construction.
	d := LiveDelta{
		At: now, Calls: l.pending, CallsTruncated: l.truncated,
		Edges: edgesLocked(now, l.edges, true), ToolEdges: toolEdgesLocked(now, l.tools, true),
		Activity: l.pendingActivity,
	}
	l.pending = nil
	l.truncated = false
	l.pendingActivity = nil
	// cs holds one client state.
	for _, cs := range l.clients {
		// n is the open session count; p is the current presence. A change of
		// either alone makes the client dirty.
		n := sessions[cs.info.ID]
		p := presence(now, cs.info.LastSeen, n)
		if cs.dirty || p != cs.announced || n != cs.announcedSessions {
			cs.dirty = false
			cs.announced = p
			cs.announcedSessions = n
			d.Clients = append(d.Clients, cs.view(now, n))
		}
	}
	sort.Slice(d.Clients, func(i, j int) bool { return d.Clients[i].ID < d.Clients[j].ID })
	// ss holds one server state.
	for _, ss := range l.servers {
		if ss.dirty {
			ss.dirty = false
			d.Servers = append(d.Servers, ss.info)
		}
	}
	sort.Slice(d.Servers, func(i, j int) bool { return d.Servers[i].ID < d.Servers[j].ID })
	if len(d.Calls) == 0 && len(d.Edges) == 0 && len(d.ToolEdges) == 0 && len(d.Activity) == 0 &&
		len(d.Clients) == 0 && len(d.Servers) == 0 {
		return
	}
	l.seq++
	d.Seq = l.seq
	// sub holds one subscriber.
	for sub := range l.subs {
		select {
		case sub.ch <- d:
		default:
			l.removeLocked(sub)
		}
	}
}

// removeLocked unsubscribes sub and closes its channel once; the caller holds l.mu.
func (l *live) removeLocked(sub *subscriber) {
	if _, ok := l.subs[sub]; ok {
		delete(l.subs, sub)
		close(sub.ch)
	}
}

// Subscribe returns a channel of live deltas and a cancel function that
// removes the subscription and closes the channel. The channel also closes
// when the subscriber falls behind; the consumer then resubscribes and calls
// Snapshot, ignoring deltas whose Seq is not above the snapshot's.
func (l *live) Subscribe() (<-chan LiveDelta, func()) {
	// sub holds the new subscriber.
	sub := &subscriber{ch: make(chan LiveDelta, subscriberBuffer)}
	l.mu.Lock()
	l.subs[sub] = struct{}{}
	l.mu.Unlock()
	return sub.ch, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.removeLocked(sub)
	}
}

// runDeltas emits a delta on every tick until done closes.
func (l *live) runDeltas(done <-chan struct{}, tick <-chan time.Time) {
	for {
		select {
		case <-done:
			return
		case <-tick:
			l.emitDelta()
		}
	}
}
