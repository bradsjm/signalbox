package telemetry

import (
	"context"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"signalbox/internal/store"
)

// systemServerID is the server ID of the built-in Signalbox tools; metrics
// label it "signalbox".
const systemServerID = "signalbox"

// namesTimeout bounds the name lookup of one scrape.
const namesTimeout = 5 * time.Second

// upstreamStates lists every upstream state, so a server reports 1 for its
// current state and 0 for the others (TDS section 5.3.1).
var upstreamStates = []string{
	"Disabled", "Starting", "NeedsConfig", "Connecting", "Ready", "NeedsAuth", "Failed", "Stopping",
}

// WithNames sets the function that maps server IDs to slugs and client IDs
// to names for metric labels; IDs that the maps lack are used as labels.
func WithNames(fn func(ctx context.Context) (servers, clients map[string]string)) Option {
	return func(s *Service) { s.metrics.names = fn }
}

// callKey identifies one signalbox_calls_total series by raw IDs.
type callKey struct {
	// client is the client ID.
	client string
	// server is the server ID, empty for denied and unknown calls.
	server string
	// outcome is the call outcome code.
	outcome string
}

// histState holds the duration histogram of one server.
type histState struct {
	// buckets holds the non-cumulative observation count per bucket bound.
	buckets []uint64
	// count is the number of observations.
	count uint64
	// sum is the total observed seconds.
	sum float64
}

// metrics is a Prometheus collector over in-memory counters of the service.
type metrics struct {
	// mu guards every field below.
	mu sync.Mutex
	// calls counts finished calls by raw IDs and outcome.
	calls map[callKey]uint64
	// durations holds one histogram per server ID.
	durations map[string]*histState
	// states holds the current state of each server ID.
	states map[string]string
	// gone holds the IDs of deleted servers, whose late state reports are ignored.
	gone map[string]struct{}
	// inFlight is the number of running calls.
	inFlight int
	// names maps IDs to label values at collect time; nil uses the IDs.
	names func(ctx context.Context) (servers, clients map[string]string)
}

// newMetrics creates an empty collector.
func newMetrics() *metrics {
	return &metrics{
		calls:     map[callKey]uint64{},
		durations: map[string]*histState{},
		states:    map[string]string{},
		gone:      map[string]struct{}{},
	}
}

// observeCall counts one finished call and, for a call with a server, its duration.
func (m *metrics) observeCall(c Call) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls[callKey{c.ClientID, c.ServerID, c.Outcome}]++
	if c.ServerID == "" {
		return
	}
	// h holds the histogram of the server, created on first use.
	h := m.durations[c.ServerID]
	if h == nil {
		h = &histState{buckets: make([]uint64, len(prometheus.DefBuckets))}
		m.durations[c.ServerID] = h
	}
	// secs is the call duration in seconds.
	secs := c.Duration.Seconds()
	h.count++
	h.sum += secs
	// bound holds one bucket upper bound; the first bound that fits counts it.
	for i, bound := range prometheus.DefBuckets {
		if secs <= bound {
			h.buckets[i]++
			break
		}
	}
}

// setState records the current state of one server; a deleted server keeps
// no state series.
func (m *metrics) setState(serverID, state string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.gone[serverID]; ok {
		return
	}
	m.states[serverID] = state
}

// forgetServer drops the state series of a deleted server and ignores its
// later state reports. Its call counters stay, as counters must not go back.
func (m *metrics) forgetServer(serverID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.states, serverID)
	m.gone[serverID] = struct{}{}
}

// addInFlight changes the running call count, never below zero.
func (m *metrics) addInFlight(delta int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inFlight = max(0, m.inFlight+delta)
}

// Metric descriptors.
var (
	// callsDesc describes signalbox_calls_total.
	callsDesc = prometheus.NewDesc("signalbox_calls_total",
		"Finished downstream calls by client, server, and outcome.", []string{"client", "server", "outcome"}, nil)
	// durationDesc describes signalbox_call_duration_seconds.
	durationDesc = prometheus.NewDesc("signalbox_call_duration_seconds",
		"Downstream call duration in seconds by server.", []string{"server"}, nil)
	// stateDesc describes signalbox_upstream_state.
	stateDesc = prometheus.NewDesc("signalbox_upstream_state",
		"Upstream server state: 1 for the current state, 0 for the others.", []string{"server", "state"}, nil)
	// inFlightDesc describes signalbox_inflight_calls.
	inFlightDesc = prometheus.NewDesc("signalbox_inflight_calls",
		"Downstream calls that are running now.", nil, nil)
)

// Describe sends the metric descriptors.
func (m *metrics) Describe(ch chan<- *prometheus.Desc) {
	ch <- callsDesc
	ch <- durationDesc
	ch <- stateDesc
	ch <- inFlightDesc
}

// Collect sends the current metrics with slug and name labels. Series whose
// IDs map to the same label values are summed, so the output has no duplicates.
func (m *metrics) Collect(ch chan<- prometheus.Metric) {
	// servers and clients map IDs to label values.
	var servers, clients map[string]string
	if m.names != nil {
		ctx, cancel := context.WithTimeout(context.Background(), namesTimeout)
		servers, clients = m.names(ctx)
		cancel()
	}
	// server returns the label of a server ID.
	server := func(id string) string {
		if id == systemServerID {
			return systemServerID
		}
		if v, ok := servers[id]; ok {
			return v
		}
		return id
	}
	// client returns the label of a client ID.
	client := func(id string) string {
		if v, ok := clients[id]; ok {
			return v
		}
		return id
	}

	m.mu.Lock()
	// calls sums the counters by label values.
	calls := map[[3]string]uint64{}
	// key holds one raw series key.
	for key, n := range m.calls {
		calls[[3]string{client(key.client), server(key.server), key.outcome}] += n
	}
	// hists sums the histograms by server label.
	hists := map[string]*histState{}
	// id holds one server ID.
	for id, h := range m.durations {
		label := server(id)
		sum := hists[label]
		if sum == nil {
			sum = &histState{buckets: make([]uint64, len(h.buckets))}
			hists[label] = sum
		}
		for i, n := range h.buckets {
			sum.buckets[i] += n
		}
		sum.count += h.count
		sum.sum += h.sum
	}
	// states holds the current state by server label.
	states := map[string]string{}
	for id, st := range m.states {
		states[server(id)] = st
	}
	inFlight := m.inFlight
	m.mu.Unlock()

	// labels holds one series key in sorted order for stable output.
	for _, labels := range sortedKeys(calls) {
		ch <- prometheus.MustNewConstMetric(callsDesc, prometheus.CounterValue,
			float64(calls[labels]), labels[0], labels[1], labels[2])
	}
	// label holds one server label.
	for label, h := range hists {
		// cumulative holds the cumulative bucket counts by upper bound.
		cumulative := make(map[float64]uint64, len(h.buckets))
		// running is the cumulative count so far.
		var running uint64
		for i, bound := range prometheus.DefBuckets {
			running += h.buckets[i]
			cumulative[bound] = running
		}
		ch <- prometheus.MustNewConstHistogram(durationDesc, h.count, h.sum, cumulative, label)
	}
	for label, current := range states {
		for _, st := range upstreamStates {
			// value is 1 for the current state.
			value := 0.0
			if st == current {
				value = 1
			}
			ch <- prometheus.MustNewConstMetric(stateDesc, prometheus.GaugeValue, value, label, st)
		}
	}
	ch <- prometheus.MustNewConstMetric(inFlightDesc, prometheus.GaugeValue, float64(inFlight))
}

// sortedKeys returns the keys of m in lexical order.
func sortedKeys(m map[[3]string]uint64) [][3]string {
	// keys holds the map keys.
	keys := make([][3]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		for n := range keys[i] {
			if keys[i][n] != keys[j][n] {
				return keys[i][n] < keys[j][n]
			}
		}
		return false
	})
	return keys
}

// ServerState records the state of one upstream server in the live state
// and in the metrics.
func (s *Service) ServerState(serverID, state string, healthy bool) {
	s.metrics.setState(serverID, state)
	s.live.ServerState(serverID, state, healthy)
}

// ForgetServer drops a deleted server from the live state and its state
// series from the metrics, so scrapes no longer report it.
func (s *Service) ForgetServer(serverID string) {
	s.metrics.forgetServer(serverID)
	s.live.ForgetServer(serverID)
}

// InFlight changes the running call count of one edge in the live state and
// the total in the metrics.
func (s *Service) InFlight(clientID, serverID string, delta int) {
	s.metrics.addInFlight(delta)
	s.live.InFlight(clientID, serverID, delta)
}

// MetricsHandler serves the Prometheus text format of this service. It
// answers 404 while the metrics setting is off.
func (s *Service) MetricsHandler() http.Handler {
	// reg holds a registry with only the service collector.
	reg := prometheus.NewRegistry()
	reg.MustRegister(s.metrics)
	// inner serves the registry.
	inner := promhttp.HandlerFor(reg, promhttp.HandlerOpts{})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// raw holds the stored setting; an unset setting means off.
		raw, err := s.store.GetSetting(r.Context(), store.SettingMetricsEnabled)
		if err != nil || raw != "true" {
			http.NotFound(w, r)
			return
		}
		inner.ServeHTTP(w, r)
	})
}
