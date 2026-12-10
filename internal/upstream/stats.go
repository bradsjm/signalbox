package upstream

import (
	"context"
	"log/slog"
	"time"

	"signalbox/internal/docker"
)

// statsInterval is the time between two container statistics rounds.
const statsInterval = 10 * time.Second

// statsTimeout bounds one container statistics request.
const statsTimeout = 5 * time.Second

// statsTarget is one Ready container to sample.
type statsTarget struct {
	// name is the container name that the stats request uses.
	name string
	// containerID tells two containers with a repeated name apart.
	containerID string
}

// statsBaseline is the previous sample of one container.
type statsBaseline struct {
	// containerID is the container that the sample belongs to.
	containerID string
	// stats is the sample.
	stats docker.Stats
}

// RunStats samples the CPU and memory use of every Ready container every 10 s
// and reports it to the statistics handler, until ctx ends. It does nothing
// without a handler.
func (m *Manager) RunStats(ctx context.Context) {
	if m.statsHandler == nil {
		return
	}
	// ticker paces the sampling rounds.
	ticker := time.NewTicker(statsInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.sampleStats(ctx)
		}
	}
}

// sampleStats runs one sampling round. A server reports a CPU percentage from
// its second consecutive sample on; the first sample only stores the baseline.
// The baseline of a server that is not Ready, or whose container changed, is
// dropped, and a new container ID starts a new baseline, so a restart never
// mixes counters of two containers.
func (m *Manager) sampleStats(ctx context.Context) {
	// targets maps each Ready server ID to its container.
	targets := map[string]statsTarget{}
	m.mu.Lock()
	// sup holds one supervisor for the Ready check.
	for id, sup := range m.sups {
		if sup.status.State == StateReady && sup.containerName != "" {
			targets[id] = statsTarget{name: sup.containerName, containerID: sup.containerID}
		}
	}
	m.mu.Unlock()
	if m.statsPrev == nil {
		m.statsPrev = map[string]statsBaseline{}
	}
	// id holds one server ID with a stored baseline.
	for id := range m.statsPrev {
		if _, ok := targets[id]; !ok {
			delete(m.statsPrev, id)
		}
	}
	// sample takes one statistics sample, the Docker runtime unless a test replaced it.
	sample := m.statsFn
	if sample == nil {
		if m.rt == nil {
			return
		}
		sample = m.rt.ContainerStats
	}
	// target holds the container of one Ready server.
	for id, target := range targets {
		// callCtx bounds one request so a stuck daemon cannot stall the round.
		callCtx, cancel := context.WithTimeout(ctx, statsTimeout)
		cur, err := sample(callCtx, target.name)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				slog.Debug("container stats", "server", id, "container", target.name, "error", err)
			}
			delete(m.statsPrev, id)
			continue
		}
		// prev holds the previous sample of this server.
		prev, had := m.statsPrev[id]
		m.statsPrev[id] = statsBaseline{containerID: target.containerID, stats: cur}
		if !had || prev.containerID != target.containerID {
			continue
		}
		// cpu holds the CPU percent between the two samples.
		cpu, ok := docker.CPUPercent(prev.stats, cur)
		if !ok {
			continue
		}
		m.statsHandler(id, cpu, cur.MemoryUsage, cur.MemoryLimit)
	}
}
