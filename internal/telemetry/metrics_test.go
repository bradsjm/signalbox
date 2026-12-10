// Contract: GET /metrics (Service.MetricsHandler) serves Prometheus text with
// signalbox_calls_total{client,server,outcome}, signalbox_call_duration_seconds{server},
// signalbox_upstream_state{server,state} (1 for the current state, 0 for the others),
// and signalbox_inflight_calls, with server slugs and client names as labels
// (the ID for an unknown ID, "signalbox" for the built-in server), and it
// answers 404 while the metrics setting is off.
//
// Defects that fail these tests: a label that holds a raw ID instead of the
// slug or name, a state gauge that stays 1 for an old state, an in-flight
// gauge that does not follow the deltas, a histogram that counts a call in
// the wrong bucket, two IDs with one name that produce a duplicate series
// (the scrape then fails), an endpoint that serves while the setting is off,
// and state series of a deleted server that stay until a restart.
//
// No stronger test covers this: the live tests do not touch the collector and
// no other test calls the handler.
package telemetry

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"signalbox/internal/store"
)

// scrape returns the status and body of one GET on the metrics handler.
func scrape(t *testing.T, s *Service) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.MetricsHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body, err := io.ReadAll(rec.Result().Body)
	if err != nil {
		t.Fatal(err)
	}
	return rec.Code, string(body)
}

// TestMetricsHandlerGatedBySetting checks the 404 while off and 200 while on.
func TestMetricsHandlerGatedBySetting(t *testing.T) {
	s, _ := newTestService(t, nil)
	if code, _ := scrape(t, s); code != http.StatusNotFound {
		t.Fatalf("unset setting status = %d, want 404", code)
	}
	if err := s.store.SetSetting(context.Background(), store.SettingMetricsEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	if code, _ := scrape(t, s); code != http.StatusOK {
		t.Fatalf("on status = %d, want 200", code)
	}
	if err := s.store.SetSetting(context.Background(), store.SettingMetricsEnabled, "false"); err != nil {
		t.Fatal(err)
	}
	if code, _ := scrape(t, s); code != http.StatusNotFound {
		t.Fatalf("off status = %d, want 404", code)
	}
}

// TestMetricsSeries checks every metric family after recorded calls, state
// changes, and in-flight deltas.
func TestMetricsSeries(t *testing.T) {
	s, _ := newTestService(t, nil, WithNames(func(context.Context) (map[string]string, map[string]string) {
		return map[string]string{"srv-1": "github", "srv-2": "files"},
			map[string]string{"cli-1": "claude", "cli-2": "claude"}
	}))
	if err := s.store.SetSetting(context.Background(), store.SettingMetricsEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	// Two client IDs share the name "claude": their series must merge.
	s.Record(Call{ClientID: "cli-1", ServerID: "srv-1", Kind: "tool", Name: "a", Outcome: "ok", Duration: 100 * time.Millisecond})
	s.Record(Call{ClientID: "cli-2", ServerID: "srv-1", Kind: "tool", Name: "a", Outcome: "ok", Duration: 3 * time.Second})
	s.Record(Call{ClientID: "cli-1", ServerID: "srv-2", Kind: "tool", Name: "b", Outcome: "tool_error", Duration: time.Millisecond})
	s.Record(Call{ClientID: "cli-1", ServerID: "signalbox", Kind: "tool", Name: "status", Outcome: "ok"})
	s.Record(Call{ClientID: "ghost", ServerID: "srv-gone", Kind: "tool", Name: "c", Outcome: "ok"})
	s.Record(Call{ClientID: "cli-1", Kind: "tool", Name: "x", Outcome: "denied"})
	s.ServerState("srv-1", "Starting", false)
	s.ServerState("srv-1", "Ready", true)
	s.ServerState("srv-2", "Failed", false)
	s.InFlight("cli-1", "srv-1", 1)
	s.InFlight("cli-1", "srv-1", 1)
	s.InFlight("cli-1", "srv-1", -1)

	code, body := scrape(t, s)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	for _, want := range []string{
		`signalbox_calls_total{client="claude",outcome="ok",server="github"} 2`,
		`signalbox_calls_total{client="claude",outcome="tool_error",server="files"} 1`,
		`signalbox_calls_total{client="claude",outcome="ok",server="signalbox"} 1`,
		`signalbox_calls_total{client="ghost",outcome="ok",server="srv-gone"} 1`,
		`signalbox_calls_total{client="claude",outcome="denied",server=""} 1`,
		`signalbox_call_duration_seconds_bucket{server="github",le="0.1"} 1`,
		`signalbox_call_duration_seconds_bucket{server="github",le="2.5"} 1`,
		`signalbox_call_duration_seconds_bucket{server="github",le="5"} 2`,
		`signalbox_call_duration_seconds_bucket{server="github",le="+Inf"} 2`,
		`signalbox_call_duration_seconds_sum{server="github"} 3.1`,
		`signalbox_call_duration_seconds_count{server="github"} 2`,
		`signalbox_upstream_state{server="github",state="Ready"} 1`,
		`signalbox_upstream_state{server="github",state="Starting"} 0`,
		`signalbox_upstream_state{server="files",state="Failed"} 1`,
		`signalbox_upstream_state{server="files",state="Ready"} 0`,
		`signalbox_inflight_calls 1`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("scrape lacks line %q\n%s", want, body)
		}
	}
	// A denied call has no server, so it has no duration series.
	if strings.Contains(body, `signalbox_call_duration_seconds_count{server=""}`) {
		t.Errorf("scrape has a duration series for a call without a server\n%s", body)
	}
}

// TestMetricsForgetServerDropsStateSeries checks that a deleted server loses
// its state series, also when a state report arrives after the delete.
func TestMetricsForgetServerDropsStateSeries(t *testing.T) {
	s, _ := newTestService(t, nil)
	if err := s.store.SetSetting(context.Background(), store.SettingMetricsEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	s.ServerState("srv-1", "Failed", false)
	s.ServerState("srv-2", "Ready", true)
	s.ForgetServer("srv-1")
	// The supervisor reports Stopping after the delete.
	s.ServerState("srv-1", "Stopping", false)
	_, body := scrape(t, s)
	if strings.Contains(body, `server="srv-1"`) {
		t.Errorf("scrape keeps series of the deleted server\n%s", body)
	}
	if !strings.Contains(body, `signalbox_upstream_state{server="srv-2",state="Ready"} 1`+"\n") {
		t.Errorf("scrape lacks the state of the remaining server\n%s", body)
	}
}
