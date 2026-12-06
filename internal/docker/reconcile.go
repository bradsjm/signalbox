package docker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/client"
)

// testContainerMaxAge bounds how long a wizard test container may linger.
const testContainerMaxAge = 10 * time.Minute

// Event is one container lifecycle event for the install label.
type Event struct {
	// Container is the container name the event belongs to.
	Container string
	// Action is the daemon action, die or oom.
	Action string
	// ExitCode is the container exit code for die events.
	ExitCode int
}

// RemoveOrphans force-removes all labeled containers of this installation.
func (r *Runtime) RemoveOrphans(ctx context.Context) error {
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return fmt.Errorf("docker: not connected")
	}
	// found holds every container with the install label.
	found, err := cli.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", LabelInstall+"="+r.installID),
	})
	if err != nil {
		return fmt.Errorf("docker: list orphans: %w", err)
	}
	// errs collects per-container removal failures.
	var errs []error
	for _, item := range found.Items {
		if _, err := cli.ContainerRemove(ctx, item.ID, client.ContainerRemoveOptions{Force: true}); err != nil && !isNotFound(err) {
			errs = append(errs, fmt.Errorf("docker: remove orphan %q: %w", item.ID, err))
		}
	}
	return errors.Join(errs...)
}

// Sweep removes exited labeled containers, stale test containers, and empty
// managed sb-net-* networks. live reports containers the caller still wants.
func (r *Runtime) Sweep(ctx context.Context, live func(name string) bool) error {
	// cli holds the connected engine client.
	cli, ok := r.client()
	if !ok {
		return fmt.Errorf("docker: not connected")
	}
	// found holds every container with the install label.
	found, err := cli.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", LabelInstall+"="+r.installID),
	})
	if err != nil {
		return fmt.Errorf("docker: list sweep: %w", err)
	}
	// errs collects per-object removal failures.
	var errs []error
	for _, item := range found.Items {
		// names holds the container names without the leading slash.
		names := make([]string, 0, len(item.Names))
		for _, n := range item.Names {
			names = append(names, strings.TrimPrefix(n, "/"))
		}
		// wanted stays true when the caller still owns any container name.
		wanted := false
		for _, n := range names {
			if live != nil && live(n) {
				wanted = true
				break
			}
		}
		if wanted {
			continue
		}
		// staleTest is true for test containers older than 10 min.
		staleTest := item.Labels[LabelRole] == LabelValueTest &&
			time.Since(time.Unix(item.Created, 0)) > testContainerMaxAge
		if string(item.State) == "exited" || string(item.State) == "dead" || string(item.State) == "created" || staleTest {
			if _, err := cli.ContainerRemove(ctx, item.ID, client.ContainerRemoveOptions{Force: true}); err != nil && !isNotFound(err) {
				errs = append(errs, fmt.Errorf("docker: sweep %q: %w", item.ID, err))
			}
		}
	}
	// nets holds every managed network for the empty-network check.
	nets, err := cli.NetworkList(ctx, client.NetworkListOptions{
		Filters: make(client.Filters).Add("label", LabelManaged+"="+LabelValueTrue),
	})
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("docker: list networks: %w", err))...)
	}
	for _, item := range nets.Items {
		if !strings.HasPrefix(item.Name, "sb-net-") {
			continue
		}
		// insp holds the network details for the emptiness check.
		insp, ierr := cli.NetworkInspect(ctx, item.ID, client.NetworkInspectOptions{})
		if ierr != nil {
			if !isNotFound(ierr) {
				errs = append(errs, fmt.Errorf("docker: inspect network %q: %w", item.Name, ierr))
			}
			continue
		}
		if len(insp.Network.Containers) != 0 {
			continue
		}
		if _, err := cli.NetworkRemove(ctx, item.ID, client.NetworkRemoveOptions{}); err != nil && !isNotFound(err) {
			errs = append(errs, fmt.Errorf("docker: sweep network %q: %w", item.Name, err))
		}
	}
	return errors.Join(errs...)
}

// StopAll stops and removes every container this Runtime started, in
// parallel within the ctx deadline.
func (r *Runtime) StopAll(ctx context.Context) error {
	// m guards the tracked snapshot read.
	r.mu.Lock()
	// pending holds the containers to stop.
	pending := make([]*trackedContainer, 0, len(r.tracked))
	for _, t := range r.tracked {
		pending = append(pending, t)
	}
	r.mu.Unlock()
	// errs collects per-container stop failures.
	var errs []error
	// errsMu guards the failure list across stop goroutines.
	var errsMu sync.Mutex
	// wg waits for every parallel stop.
	var wg sync.WaitGroup
	for _, t := range pending {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := t.stop(ctx); err != nil {
				// m guards the failure list append.
				errsMu.Lock()
				errs = append(errs, err)
				errsMu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// Events streams die and oom events of labeled containers, reconnecting.
func (r *Runtime) Events(ctx context.Context) <-chan Event {
	// out carries container lifecycle events to the caller.
	out := make(chan Event, 64)
	go func() {
		defer close(out)
		// backoff spaces event stream reconnects between 1 s and 30 s.
		backoff := time.Second
		for {
			if ctx.Err() != nil {
				return
			}
			// cli holds the connected engine client.
			cli, ok := r.client()
			if !ok {
				if !sleepOrDone(ctx, backoff) {
					return
				}
				backoff = nextBackoff(backoff)
				continue
			}
			// res carries the daemon event stream and its error.
			res := cli.Events(ctx, client.EventsListOptions{
				Filters: make(client.Filters).
					Add("label", LabelInstall+"="+r.installID).
					Add("type", "container").
					Add("event", "die", "oom"),
			})
			if !drainEvents(ctx, res, out) {
				return
			}
			backoff = time.Second
		}
	}()
	return out
}

// drainEvents forwards one event stream into out until it ends.
func drainEvents(ctx context.Context, res client.EventsResult, out chan<- Event) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case msg, ok := <-res.Messages:
			if !ok {
				return true
			}
			// ev holds the translated container event for die and oom.
			action := string(msg.Action)
			if action != "die" && action != "oom" {
				continue
			}
			// evName holds the container name from the event actor.
			evName := msg.Actor.Attributes["name"]
			// exitCode holds the parsed die exit code, defaulting to 0.
			exitCode := 0
			_, _ = fmt.Sscanf(msg.Actor.Attributes["exitCode"], "%d", &exitCode)
			select {
			case out <- Event{Container: evName, Action: action, ExitCode: exitCode}:
			case <-ctx.Done():
				return false
			}
		case <-res.Err:
			return true
		}
	}
}

// sleepOrDone waits for d or ctx cancellation, reporting whether to continue.
func sleepOrDone(ctx context.Context, d time.Duration) bool {
	// timer bounds the reconnect wait.
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// nextBackoff doubles d toward the 30 s reconnect cap.
func nextBackoff(d time.Duration) time.Duration {
	d *= 2
	if d > 30*time.Second {
		d = 30 * time.Second
	}
	return d
}
