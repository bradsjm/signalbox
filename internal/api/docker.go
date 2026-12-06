// Docker status and orphan cleanup operations of the admin API.
package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"signalbox/internal/docker"
)

// DockerStatus is the state of the container runtime.
type DockerStatus struct {
	// Mode is none, socket, socket-proxy, or dind.
	Mode string `json:"mode"`
	// Connected is true after a successful daemon ping.
	Connected bool `json:"connected"`
	// EngineVersion is the daemon version, empty until connected.
	EngineVersion string `json:"engineVersion"`
	// APIVersion is the negotiated API version, empty until connected.
	APIVersion string `json:"apiVersion"`
	// LastError is the most recent connection failure, empty when none.
	LastError string `json:"lastError"`
	// Containers counts the containers that carry the install label.
	Containers int `json:"containers"`
}

// DockerStatusOutput wraps the runtime status.
type DockerStatusOutput struct {
	// Body holds the status.
	Body DockerStatus
}

// PruneResult counts the objects that a prune removed.
type PruneResult struct {
	// Containers is the number of removed containers.
	Containers int `json:"containers"`
	// Networks is the number of removed networks.
	Networks int `json:"networks"`
}

// PruneOutput wraps the prune result.
type PruneOutput struct {
	// Body holds the counts.
	Body PruneResult
}

// registerDocker registers the /docker operations.
func (s *service) registerDocker(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-docker-status", Method: http.MethodGet, Path: "/docker",
		Summary: "Show the container runtime status", Tags: []string{"docker"}, Security: authed,
	}, s.dockerStatus)
	huma.Register(api, huma.Operation{
		OperationID: "prune-docker-orphans", Method: http.MethodPost, Path: "/docker/prune-orphans",
		Summary: "Remove exited containers, stale test containers, and empty networks", Tags: []string{"docker"}, Security: authed,
		Errors: []int{http.StatusConflict},
	}, s.pruneOrphans)
}

// dockerStatus returns the runtime status; without a runtime the mode is none.
func (s *service) dockerStatus(ctx context.Context, _ *struct{}) (*DockerStatusOutput, error) {
	if s.Docker == nil {
		return &DockerStatusOutput{Body: DockerStatus{Mode: string(docker.ModeNone)}}, nil
	}
	// st holds the runtime status snapshot.
	st := s.Docker.Status()
	// out holds the response under construction.
	out := DockerStatus{
		Mode: string(st.Mode), Connected: st.Connected,
		EngineVersion: st.EngineVersion, APIVersion: st.APIVersion,
	}
	if st.LastErr != nil {
		out.LastError = st.LastErr.Error()
	}
	if st.Connected {
		// count holds the labeled containers; a failed count shows as zero.
		count, err := s.Docker.CountContainers(ctx)
		if err == nil {
			out.Containers = count
		}
	}
	return &DockerStatusOutput{Body: out}, nil
}

// pruneOrphans sweeps the containers and networks that no server owns.
func (s *service) pruneOrphans(ctx context.Context, _ *struct{}) (*PruneOutput, error) {
	if s.Docker == nil || s.Docker.Mode() == docker.ModeNone {
		return nil, huma.Error409Conflict("docker is not configured")
	}
	if !s.Docker.Status().Connected {
		return nil, huma.Error409Conflict("docker is not connected")
	}
	// res counts what the sweep removed, also when it failed in part.
	res, err := s.Docker.Sweep(ctx, s.Upstream.OwnsContainer)
	if err != nil {
		return nil, huma.Error502BadGateway("sweep removed " + strconv.Itoa(res.Containers) + " containers and " + strconv.Itoa(res.Networks) + " networks, then failed: " + err.Error())
	}
	s.audit(ctx, "docker.pruned", "docker", "", "Docker orphans pruned")
	return &PruneOutput{Body: PruneResult{Containers: res.Containers, Networks: res.Networks}}, nil
}
