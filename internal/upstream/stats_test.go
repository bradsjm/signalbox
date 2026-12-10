// Contract: sampleStats reports the CPU percent from two consecutive samples
// of one container, skips the first sample, and starts again after the
// server left Ready or its container changed.
// Defects: a percentage computed from the first sample against zero shows a
// huge value; counters of a restarted container mixed with the old ones show
// a wrong value or a negative one; a stale baseline survives a restart.
// No stronger test covers this: the docker package tests the arithmetic of
// two samples, but not the per-server baseline handling of the manager.
package upstream

import (
	"context"
	"testing"

	"signalbox/internal/docker"
)

// statsReport is one call of the statistics handler.
type statsReport struct {
	// id is the reported server.
	id string
	// cpu is the reported CPU percent.
	cpu float64
	// mem and limit are the reported memory values.
	mem, limit uint64
}

func TestSampleStatsBaselines(t *testing.T) {
	fx := newTestFixture(t)
	m := fx.manager
	// reports collects the handler calls of each round.
	var reports []statsReport
	m.statsHandler = func(id string, cpu float64, mem, limit uint64) {
		reports = append(reports, statsReport{id, cpu, mem, limit})
	}
	// next is the sample that the scripted runtime returns.
	var next docker.Stats
	m.statsFn = func(_ context.Context, name string) (docker.Stats, error) {
		if name != "c-1" && name != "c-2" {
			t.Errorf("sampled container %q, want c-1 or c-2", name)
		}
		return next, nil
	}
	// setServer publishes the supervisor of server s1 as the test needs it.
	setServer := func(state State, name, id string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.sups["s1"] = &supervisor{id: "s1", status: Status{State: state}, containerName: name, containerID: id}
	}
	// round runs one sampling round with the given sample and returns the new reports.
	round := func(sample docker.Stats) []statsReport {
		next, reports = sample, nil
		m.sampleStats(context.Background())
		return reports
	}
	setServer(StateReady, "c-1", "id-1")
	if got := round(docker.Stats{CPUTotal: 1000, SystemTotal: 10000, OnlineCPUs: 2, MemoryUsage: 10, MemoryLimit: 100}); len(got) != 0 {
		t.Fatalf("first sample reports %v, want none", got)
	}
	// 500 / 4000 x 2 CPUs x 100 = 25 percent.
	got := round(docker.Stats{CPUTotal: 1500, SystemTotal: 14000, OnlineCPUs: 2, MemoryUsage: 20, MemoryLimit: 100})
	if len(got) != 1 || got[0] != (statsReport{"s1", 25, 20, 100}) {
		t.Fatalf("second sample reports %v, want s1 25%% 20/100", got)
	}

	// Leaving Ready drops the baseline: the next Ready sample is a first sample again.
	setServer(StateConnecting, "", "")
	if got := round(docker.Stats{CPUTotal: 1600, SystemTotal: 15000, OnlineCPUs: 2}); len(got) != 0 {
		t.Fatalf("sample while not Ready reports %v, want none", got)
	}
	setServer(StateReady, "c-2", "id-2")
	if got := round(docker.Stats{CPUTotal: 10, SystemTotal: 16000, OnlineCPUs: 2}); len(got) != 0 {
		t.Fatalf("first sample after restart reports %v, want none", got)
	}

	// A new container behind the same server starts a new baseline, even without a Ready gap.
	setServer(StateReady, "c-1", "id-3")
	if got := round(docker.Stats{CPUTotal: 20, SystemTotal: 17000, OnlineCPUs: 2}); len(got) != 0 {
		t.Fatalf("first sample of a new container reports %v, want none", got)
	}
	got = round(docker.Stats{CPUTotal: 120, SystemTotal: 18000, OnlineCPUs: 2})
	if len(got) != 1 || got[0].cpu != 20 {
		t.Fatalf("sample of the new container reports %v, want 20%%", got)
	}
}
