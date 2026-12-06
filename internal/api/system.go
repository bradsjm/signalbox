package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

// SystemOutput reports the gateway build and start time.
type SystemOutput struct {
	// Body holds the system information.
	Body struct {
		// Version is the gateway version, "dev" for a local build.
		Version string `json:"version"`
		// StartedAt is the time the gateway process started.
		StartedAt time.Time `json:"startedAt"`
	}
}

// registerSystem registers the /system operation.
func (s *service) registerSystem(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "get-system", Method: http.MethodGet, Path: "/system",
		Summary: "Get the gateway version and start time", Tags: []string{"system"}, Security: authed,
	}, s.getSystem)
}

// getSystem returns the version and start time that main passed in Deps.
func (s *service) getSystem(_ context.Context, _ *struct{}) (*SystemOutput, error) {
	// out holds the response.
	out := &SystemOutput{}
	out.Body.Version = s.Version
	out.Body.StartedAt = s.StartedAt.UTC()
	return out, nil
}
