package docker

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// Stats is one container resource sample. The CPU fields are cumulative
// counters, so a caller needs two samples to compute a CPU percentage.
type Stats struct {
	// CPUTotal is the cumulative container CPU time in nanoseconds.
	CPUTotal uint64
	// SystemTotal is the cumulative host CPU time in nanoseconds.
	SystemTotal uint64
	// OnlineCPUs is the number of CPUs the host reports as online.
	OnlineCPUs uint32
	// MemoryUsage is the memory in use without reclaimable page cache, in bytes.
	MemoryUsage uint64
	// MemoryLimit is the container memory limit in bytes.
	MemoryLimit uint64
}

// statsOf converts one daemon statistics response to a Stats sample. Memory
// in use is the reported usage minus the inactive file cache, floored at 0.
func statsOf(resp container.StatsResponse) Stats {
	// usage holds the memory in use before the cache is subtracted.
	usage := resp.MemoryStats.Usage
	// inactive holds the reclaimable page cache that the daemon includes in usage.
	inactive := resp.MemoryStats.Stats["inactive_file"]
	if inactive > usage {
		inactive = usage
	}
	return Stats{
		CPUTotal:    resp.CPUStats.CPUUsage.TotalUsage,
		SystemTotal: resp.CPUStats.SystemUsage,
		OnlineCPUs:  resp.CPUStats.OnlineCPUs,
		MemoryUsage: usage - inactive,
		MemoryLimit: resp.MemoryStats.Limit,
	}
}

// CPUPercent returns the CPU use between two samples of one container in
// percent of one CPU (100 is one full CPU). It reports false when the host
// counter did not advance or went backwards, as after a container restart.
func CPUPercent(prev, cur Stats) (float64, bool) {
	if cur.SystemTotal <= prev.SystemTotal || cur.CPUTotal < prev.CPUTotal {
		return 0, false
	}
	// cpus holds the CPU count, at least one so a daemon without the field still yields a value.
	cpus := float64(max(cur.OnlineCPUs, 1))
	return float64(cur.CPUTotal-prev.CPUTotal) / float64(cur.SystemTotal-prev.SystemTotal) * cpus * 100, true
}

// ContainerStats takes one non-streaming resource sample of a container.
func (r *Runtime) ContainerStats(ctx context.Context, name string) (Stats, error) {
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return Stats{}, ErrNotConnected
	}
	// res carries the single JSON statistics record.
	res, err := cli.ContainerStats(ctx, name, client.ContainerStatsOptions{Stream: false})
	if err != nil {
		return Stats{}, fmt.Errorf("docker: stats %q: %w", name, err)
	}
	defer res.Body.Close()
	// resp holds the decoded statistics record.
	var resp container.StatsResponse
	if err := json.NewDecoder(res.Body).Decode(&resp); err != nil {
		return Stats{}, fmt.Errorf("docker: decode stats of %q: %w", name, err)
	}
	return statsOf(resp), nil
}
