package docker

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/moby/moby/client"
)

// PullProgress is one parsed image pull progress update.
type PullProgress struct {
	// ID is the layer or image ID the update belongs to.
	ID string
	// Status is the human-readable pull status text.
	Status string
	// Current is the downloaded byte count for progress updates.
	Current int64
	// Total is the total byte count for progress updates.
	Total int64
}

// pullLine is the NDJSON shape of one image pull stream line.
type pullLine struct {
	// ID is the layer or image ID.
	ID string `json:"id"`
	// Status is the human-readable status text.
	Status string `json:"status"`
	// Error is the pull failure message, if any.
	Error string `json:"error"`
	// ErrorDetail is the structured failure of the Docker JSON message stream;
	// a daemon can send it without the error text.
	ErrorDetail struct {
		// Message is the pull failure message.
		Message string `json:"message"`
	} `json:"errorDetail"`
	// ProgressDetail holds byte counts for progress updates.
	ProgressDetail struct {
		// Current is the downloaded byte count.
		Current int64 `json:"current"`
		// Total is the total byte count.
		Total int64 `json:"total"`
	} `json:"progressDetail"`
}

// parsePullLine parses one NDJSON pull stream line.
func parsePullLine(line []byte) (PullProgress, bool, error) {
	// pl holds the decoded pull stream line.
	var pl pullLine
	// unmarshalErr reports malformed pull stream JSON.
	if unmarshalErr := json.Unmarshal(line, &pl); unmarshalErr != nil {
		return PullProgress{}, false, fmt.Errorf("docker: parse pull progress: %w", unmarshalErr)
	}
	// failure holds the pull error text from either failure field.
	failure := pl.Error
	if failure == "" {
		failure = pl.ErrorDetail.Message
	}
	if failure != "" {
		return PullProgress{}, false, fmt.Errorf("docker: image pull failed: %s", failure)
	}
	if pl.Status == "" && pl.ID == "" {
		return PullProgress{}, false, nil
	}
	return PullProgress{ID: pl.ID, Status: pl.Status, Current: pl.ProgressDetail.Current, Total: pl.ProgressDetail.Total}, true, nil
}

// EnsureImage pulls ref only when it is missing locally, reporting progress.
// registryAuth returns the base64url X-Registry-Auth value for the pull, empty
// for an anonymous pull; EnsureImage calls it only before a pull, so a local
// image never needs its registry credential.
func (r *Runtime) EnsureImage(ctx context.Context, ref string, registryAuth func(context.Context) (string, error), progress func(PullProgress)) error {
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return ErrNotConnected
	}
	if _, err := cli.ImageInspect(ctx, ref); err == nil {
		return nil
	}
	// auth holds the registry credential of the pull, empty for an anonymous pull.
	auth, err := registryAuth(ctx)
	if err != nil {
		return err
	}
	// body carries the NDJSON pull progress stream.
	body, err := cli.ImagePull(ctx, ref, client.ImagePullOptions{RegistryAuth: auth})
	if err != nil {
		return fmt.Errorf("docker: pull %q: %w", ref, err)
	}
	defer body.Close()
	// scanner reads the pull stream line by line.
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		// update holds one parsed progress update.
		// report tells whether the line carries a progress update.
		// lineErr reports a pull error message from the daemon.
		update, report, lineErr := parsePullLine(scanner.Bytes())
		if lineErr != nil {
			return lineErr
		}
		if report && progress != nil {
			progress(update)
		}
	}
	// scanErr reports the pull stream read failure.
	if scanErr := scanner.Err(); scanErr != nil && scanErr != io.EOF {
		return fmt.Errorf("docker: read pull stream for %q: %w", ref, scanErr)
	}
	return nil
}
