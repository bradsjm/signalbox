package docker

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// testContainerMaxAge bounds how long a wizard test container may linger.
const testContainerMaxAge = 10 * time.Minute

// Event is one container lifecycle event for the install label.
type Event struct {
	// ContainerID is the unique daemon container ID the event belongs to.
	ContainerID string
	// Container is the container name the event belongs to; names repeat
	// across restarts of one revision, so match on ContainerID.
	Container string
	// Action is the daemon action, die or oom.
	Action string
	// ExitCode is the container exit code for die events.
	ExitCode int
}

// RemoveOrphans force-removes the labeled containers of this installation
// that this runtime does not own. A late Connect can run RemoveOrphans
// after supervisors have already started their containers.
func (r *Runtime) RemoveOrphans(ctx context.Context) error {
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return ErrNotConnected
	}
	// found holds every container with the install label.
	// listErr reports the daemon container list failure.
	found, listErr := cli.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", LabelInstall+"="+r.installID),
	})
	if listErr != nil {
		return fmt.Errorf("docker: list orphans: %w", listErr)
	}
	// errs collects per-container removal failures.
	var errs []error
	// item holds one listed container for the orphan removal.
	for _, item := range found.Items {
		if r.owned(item.ID, item.Names, false) {
			continue
		}
		// removeErr reports the per-container force-remove failure.
		if _, removeErr := r.removeOrphan(ctx, cli, item.ID); removeErr != nil {
			errs = append(errs, fmt.Errorf("docker: remove orphan %q: %w", item.ID, removeErr))
		}
	}
	// Networks emptied by the removals above, or left by an older version
	// under another name, go now: each holds an address pool that a new
	// server network needs, and the periodic sweep runs only after 5 min.
	if _, netErr := r.removeEmptyNetworks(ctx, cli); netErr != nil {
		errs = append(errs, netErr)
	}
	return errors.Join(errs...)
}

// removeEmptyNetworks removes the managed sb-net-* networks of this
// installation that no container uses, skipping networks that a start just
// created or reused. It returns the number of removed networks.
func (r *Runtime) removeEmptyNetworks(ctx context.Context, cli *client.Client) (int, error) {
	// nets holds every managed network of this installation for the empty check.
	// netsErr reports the daemon network list failure.
	nets, netsErr := cli.NetworkList(ctx, client.NetworkListOptions{
		Filters: make(client.Filters).
			Add("label", LabelManaged+"="+LabelValueTrue).
			Add("label", LabelInstall+"="+r.installID),
	})
	if netsErr != nil {
		return 0, fmt.Errorf("docker: list networks: %w", netsErr)
	}
	// removed counts the removed networks.
	removed := 0
	// errs collects per-network failures.
	var errs []error
	// ownID holds the gateway container ID, empty outside a container.
	ownID, _ := r.ownContainerID(ctx)
	// item holds one listed network for the empty-network check.
	for _, item := range nets.Items {
		// A network that a start just created or reused has no container yet.
		if !strings.HasPrefix(item.Name, "sb-net-") || r.startInFlight(item.Name) {
			continue
		}
		// gone reports whether the network was removed.
		// netErr reports the inspect, disconnect, or remove failure for this network.
		gone, netErr := removeNetworkIfOnlySelf(ctx, cli, item.ID, ownID)
		if netErr != nil {
			errs = append(errs, fmt.Errorf("docker: sweep network %q: %w", item.Name, netErr))
		} else if gone {
			removed++
		}
	}
	return removed, errors.Join(errs...)
}

// removeOrphan removes one abandoned container by ID and reports whether it
// was still present. A failed Stop can leave the handle tracked for StopAll.
func (r *Runtime) removeOrphan(ctx context.Context, cli *client.Client, id string) (bool, error) {
	// err reports whether the daemon removed the container.
	_, err := cli.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true})
	if err != nil && !errdefs.IsNotFound(err) {
		return false, err
	}
	r.finishStop(id, nil)
	return err == nil, nil
}

// owned protects tracked containers until a stop fails or a wizard test expires.
// The name mark covers starts that have not yet registered their container ID.
func (r *Runtime) owned(id string, names []string, expiredTest bool) bool {
	// mu guards the tracked and starting map reads.
	r.mu.Lock()
	defer r.mu.Unlock()
	// tracked holds the stop outcome for a container this runtime started.
	if tracked := r.tracked[id]; tracked != nil && !tracked.stopFailed && !expiredTest {
		return true
	}
	// n holds one raw daemon container name for the in-flight check.
	for _, n := range names {
		if r.starting[strings.TrimPrefix(n, "/")] > 0 {
			return true
		}
	}
	return false
}

// startInFlight reports whether a start of the container or network name is
// still running.
func (r *Runtime) startInFlight(name string) bool {
	// mu guards the starting map read.
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.starting[name] > 0
}

// SweepResult counts the objects that one Sweep removed.
type SweepResult struct {
	// Containers is the number of removed containers.
	Containers int
	// Networks is the number of removed networks.
	Networks int
	// Volumes is the number of removed cache volumes.
	Volumes int
}

// Sweep removes abandoned containers of this install, even if still running.
// Running wizard tests get 10 min. Sweep also removes empty managed sb-net-*
// networks and cache volumes older than 10 min whose server no longer exists.
// live reports containers the caller still wants; keepServer reports server
// slugs that still exist. The result includes removals before a failure.
func (r *Runtime) Sweep(ctx context.Context, live func(name string) bool, keepServer func(slug string) bool) (SweepResult, error) {
	// res counts the removed containers and networks.
	var res SweepResult
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return res, ErrNotConnected
	}
	// found holds every container with the install label.
	// listErr reports the daemon container list failure.
	found, listErr := cli.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("label", LabelInstall+"="+r.installID),
	})
	if listErr != nil {
		return res, fmt.Errorf("docker: list sweep: %w", listErr)
	}
	// errs collects per-object removal failures.
	var errs []error
	// item holds one listed container for the sweep decision.
	for _, item := range found.Items {
		if item.Labels[LabelInstall] != r.installID {
			continue
		}
		// test containers have a fixed lifetime even if their Stop is stuck.
		test := item.Labels[LabelRole] == LabelValueTest
		// expiredTest permits removal of a tracked test, but not of a start in flight.
		expiredTest := test && time.Since(time.Unix(item.Created, 0)) > testContainerMaxAge
		if test && !expiredTest && item.State != "exited" && item.State != "dead" {
			continue
		}
		if r.owned(item.ID, item.Names, expiredTest) {
			continue
		}
		// wanted stays true when the caller still owns any container name.
		wanted := false
		// n holds one daemon container name for the liveness check.
		for _, n := range item.Names {
			if live != nil && live(strings.TrimPrefix(n, "/")) {
				wanted = true
				break
			}
		}
		if wanted {
			continue
		}
		// removed reports a successful removal; removeErr reports a daemon failure.
		removed, removeErr := r.removeOrphan(ctx, cli, item.ID)
		if removeErr != nil {
			errs = append(errs, fmt.Errorf("docker: sweep %q: %w", item.ID, removeErr))
		} else if removed {
			res.Containers++
		}
	}
	// removedNets counts the removed empty networks; netErr reports the failures.
	removedNets, netErr := r.removeEmptyNetworks(ctx, cli)
	res.Networks += removedNets
	if netErr != nil {
		errs = append(errs, netErr)
	}
	// volErr reports the volume list or removal failures.
	var volErr error
	res.Volumes, volErr = r.sweepVolumes(ctx, cli, keepServer)
	if volErr != nil {
		errs = append(errs, volErr)
	}
	return res, errors.Join(errs...)
}

// StopAll stops and removes every container this Runtime started, in
// parallel within the ctx deadline.
func (r *Runtime) StopAll(ctx context.Context) error {
	// mu guards the tracked snapshot read.
	r.mu.Lock()
	// pending holds the containers to stop.
	pending := make([]*trackedContainer, 0, len(r.tracked))
	// t holds one tracked container for the stop snapshot.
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
	// t holds one pending container for its stop goroutine.
	for _, t := range pending {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// stopErr reports the per-container stop failure.
			if stopErr := t.stop(ctx); stopErr != nil {
				// errsMu guards the failure list append.
				errsMu.Lock()
				errs = append(errs, stopErr)
				errsMu.Unlock()
			}
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// eventsSleep waits between event stream reconnects; a variable so unit
// tests can record waits without waiting.
var eventsSleep = sleepOrDone

// eventsNow reads the clock for stream lifetimes; a variable so unit tests
// can move time without waiting.
var eventsNow = time.Now

// eventsStableAfter is how long a stream must stay open before its end counts
// as a healthy cut, such as an idle proxy timeout, instead of a failure.
const eventsStableAfter = 30 * time.Second

// Events streams die and oom events of labeled containers, reconnecting
// with backoff. The first subscription is established before Events returns:
// the moby client blocks until the daemon accepts the stream, so the caller
// can rely on the subscription being open when it arrives.
func (r *Runtime) Events(ctx context.Context) <-chan Event {
	// out carries container lifecycle events to the caller.
	out := make(chan Event, 64)
	// openedAt is read before the first subscribe, so a reconnect replays
	// every event the first stream could have carried.
	openedAt := eventsNow()
	// res holds the first subscription, established before return.
	// subscribed reports whether the first subscription opened.
	res, subscribed := r.subscribeEvents(ctx, "")
	go r.pumpEvents(ctx, r.subscribeEvents, res, subscribed, openedAt, out)
	return out
}

// subscribeEvents opens one daemon event stream with the install filter. A
// non-empty since replays the events from that Docker timestamp onward.
func (r *Runtime) subscribeEvents(ctx context.Context, since string) (client.EventsResult, bool) {
	// cli holds the connected engine client.
	// cliOK reports whether the runtime is connected.
	cli, cliOK := r.client()
	if !cliOK {
		return client.EventsResult{}, false
	}
	// res carries the daemon event stream and its error.
	res := cli.Events(ctx, client.EventsListOptions{
		Since: since,
		Filters: make(client.Filters).
			Add("label", LabelInstall+"="+r.installID).
			Add("type", "container").
			Add("event", "die", "oom"),
	})
	return res, true
}

// dockerTimestamp formats t as a Docker event timestamp, whole seconds and
// nanoseconds.
func dockerTimestamp(t time.Time) string {
	return fmt.Sprintf("%d.%09d", t.Unix(), t.Nanosecond())
}

// pumpEvents forwards event streams into out, reconnecting with backoff.
// The backoff grows after each stream end and resets when a stream stayed
// open for eventsStableAfter, so an idle proxy cut does not ratchet it and a
// stream that keeps failing fast backs off even when it replays events. Each
// reconnect replays from the last delivered event, or from the open of the
// first healthy stream, so an event in a gap is replayed, never skipped;
// handleDockerEvent ignores a replayed event of a container it already
// forgot. subscribe opens each stream from a Docker timestamp; eventsSleep
// spaces the reconnects. openedAt is when the first subscribe started.
func (r *Runtime) pumpEvents(ctx context.Context, subscribe func(context.Context, string) (client.EventsResult, bool), res client.EventsResult, subscribed bool, openedAt time.Time, out chan<- Event) {
	defer close(out)
	// backoff spaces event stream reconnects between 1 s and 30 s.
	backoff := time.Second
	// since is the Docker timestamp the next reconnect replays from; empty
	// before any stream opened.
	since := ""
	if subscribed {
		since = dockerTimestamp(openedAt)
	}
	// streamEnded marks the current stream as gone and resets the backoff
	// when the stream stayed open long enough to count as healthy.
	streamEnded := func() {
		subscribed = false
		if eventsNow().Sub(openedAt) >= eventsStableAfter {
			backoff = time.Second
		}
	}
	for {
		if !subscribed {
			// proceed reports whether the reconnect wait survived ctx cancellation.
			if proceed := eventsSleep(ctx, backoff); !proceed {
				return
			}
			// backoff doubles toward the 30 s cap for the next attempt.
			backoff = nextBackoff(backoff)
			// The open time is read before the subscribe, so a stream counts
			// from the moment it was requested.
			openedAt = eventsNow()
			// res, subscribed hold the new subscription attempt.
			res, subscribed = subscribe(ctx, since)
			if subscribed && since == "" {
				since = dockerTimestamp(openedAt)
			}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case msg, msgOK := <-res.Messages:
			if !msgOK {
				streamEnded()
				continue
			}
			// action holds the daemon action for die and oom filtering.
			action := string(msg.Action)
			// A reconnect replays from this event: the daemon sends events in
			// time order, so every earlier event was delivered.
			if msg.TimeNano != 0 {
				since = dockerTimestamp(time.Unix(0, msg.TimeNano))
			}
			if action != "die" && action != "oom" {
				continue
			}
			// evName holds the container name from the event actor.
			evName := msg.Actor.Attributes["name"]
			// exitCode holds the parsed die exit code, defaulting to 0.
			exitCode := 0
			_, _ = fmt.Sscanf(msg.Actor.Attributes["exitCode"], "%d", &exitCode)
			select {
			case out <- Event{ContainerID: msg.Actor.ID, Container: evName, Action: action, ExitCode: exitCode}:
			case <-ctx.Done():
				return
			}
		case <-res.Err:
			streamEnded()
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
