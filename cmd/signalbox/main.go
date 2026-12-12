// Command signalbox runs the Signalbox gateway. Usage:
//
//	signalbox serve        run the gateway (default with no arguments)
//	signalbox healthcheck  exit 0 when the local /healthz endpoint answers 200
//	signalbox openapi      write the OpenAPI 3.1 document to stdout
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"database/sql"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"signalbox/internal/api"
	"signalbox/internal/docker"
	"signalbox/internal/gateway"
	"signalbox/internal/httpserver"
	"signalbox/internal/policy"
	"signalbox/internal/store"
	"signalbox/internal/telemetry"
	"signalbox/internal/tracing"
	"signalbox/internal/upstream"
	"signalbox/web"
)

// version is the gateway version in downstream server info.
// Release builds set it with -ldflags "-X main.version=<version>".
var version = "dev"

// config holds the gateway settings parsed from the environment.
type config struct {
	// publicURL is the public base URL for Host checks and snippets.
	publicURL string
	// port is the HTTP listen port.
	port int
	// dataDir holds the database and master key files.
	dataDir string
	// logLevel is the slog level name.
	logLevel string
}

// parseConfig reads the SIGNALBOX_* environment variables.
func parseConfig() (config, error) {
	// cfg holds the defaults overridden by the environment.
	cfg := config{
		publicURL: "http://localhost:8080",
		port:      8080,
		dataDir:   "/data",
		logLevel:  "info",
	}
	// raw holds the raw public URL value; ok reports whether it is set.
	if raw, ok := os.LookupEnv("SIGNALBOX_PUBLIC_URL"); ok && strings.TrimSpace(raw) != "" {
		cfg.publicURL = strings.TrimSpace(raw)
	}
	// err reports an invalid public URL value.
	if err := checkPublicURL(cfg.publicURL); err != nil {
		return config{}, err
	}
	// raw holds the raw port value; ok reports whether it is set.
	if raw, ok := os.LookupEnv("SIGNALBOX_PORT"); ok && strings.TrimSpace(raw) != "" {
		// port holds the parsed listen port.
		port, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || port < 1 || port > 65535 {
			return config{}, fmt.Errorf("invalid SIGNALBOX_PORT %q: need 1-65535", raw)
		}
		cfg.port = port
	}
	// raw holds the raw data directory value; ok reports whether it is set.
	if raw, ok := os.LookupEnv("SIGNALBOX_DATA_DIR"); ok && strings.TrimSpace(raw) != "" {
		cfg.dataDir = strings.TrimSpace(raw)
	}
	// raw holds the raw log level value; ok reports whether it is set.
	if raw, ok := os.LookupEnv("SIGNALBOX_LOG_LEVEL"); ok && strings.TrimSpace(raw) != "" {
		cfg.logLevel = strings.ToLower(strings.TrimSpace(raw))
	}
	return cfg, nil
}

// checkPublicURL requires an absolute http or https URL.
func checkPublicURL(raw string) error {
	// u holds the parsed public URL.
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid SIGNALBOX_PUBLIC_URL %q: %w", raw, err)
	}
	if !u.IsAbs() || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("invalid SIGNALBOX_PUBLIC_URL %q: need an absolute http or https URL", raw)
	}
	return nil
}

// setupLogger installs the JSON slog handler on stderr.
func setupLogger(level string) {
	// lv holds the parsed slog level, defaulting to info.
	var lv slog.Level
	switch level {
	case "debug":
		lv = slog.LevelDebug
	case "warn":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	default:
		lv = slog.LevelInfo
	}
	slog.SetDefault(slog.New(tracing.NewLogHandler(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: lv}))))
}

// main runs the selected subcommand and exits non-zero on failure.
func main() {
	// err reports the subcommand failure for the exit code.
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run dispatches the serve, healthcheck, and openapi subcommands.
func run(args []string) error {
	// name holds the requested subcommand, defaulting to serve.
	name := "serve"
	if len(args) > 0 {
		name = args[0]
	}
	switch name {
	case "serve":
		return runServe()
	case "healthcheck":
		return runHealthcheck()
	case "openapi":
		return runOpenAPI()
	default:
		return fmt.Errorf("unknown subcommand %q: want serve, healthcheck, or openapi", name)
	}
}

// runOpenAPI writes the OpenAPI 3.1 document to stdout. It opens neither the
// store nor Docker, because registration needs no dependency.
func runOpenAPI() error {
	return writeOpenAPI(os.Stdout)
}

// writeOpenAPI writes the OpenAPI 3.1 document and a newline to w.
func writeOpenAPI(w io.Writer) error {
	// doc holds the marshalled OpenAPI document.
	doc, err := api.OpenAPIJSON()
	if err != nil {
		return err
	}
	_, err = w.Write(append(doc, '\n'))
	return err
}

// runHealthcheck exits 0 when the local /healthz endpoint answers 200.
func runHealthcheck() error {
	// port holds the local probe port from the environment.
	port := 8080
	// raw holds the raw probe port value; ok reports whether it is set.
	if raw, ok := os.LookupEnv("SIGNALBOX_PORT"); ok && strings.TrimSpace(raw) != "" {
		// p holds the parsed probe port, keeping 8080 when invalid.
		p, err := strconv.Atoi(strings.TrimSpace(raw))
		if err == nil {
			port = p
		}
	}
	// ctx bounds the probe with a 3 s timeout.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	// cancel releases the probe timeout resources.
	defer cancel()
	// req holds the local healthz request.
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/healthz", port), nil)
	if err != nil {
		return err
	}
	// resp holds the probe response for the status check.
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck: got status %d", resp.StatusCode)
	}
	return nil
}

// runServe opens the store and serves HTTP until SIGTERM or SIGINT.
func runServe() error {
	// cfg holds the parsed environment configuration.
	cfg, err := parseConfig()
	if err != nil {
		return err
	}
	setupLogger(cfg.logLevel)
	// ctx carries the background lifetime of the serve process.
	ctx := context.Background()
	// st holds the opened database store.
	st, err := store.Open(ctx, cfg.dataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	slog.Info("store opened", "install_id", st.InstallID())
	// stopTracing flushes and stops the OpenTelemetry trace export; traced
	// reports that the environment turned it on.
	stopTracing, traced, err := tracing.Setup(ctx, version, st.InstallID())
	if err != nil {
		return err
	}
	if traced {
		slog.Info("opentelemetry trace export on")
	}
	// The defer registers right after the store close, so it runs after the
	// gateway, upstream, and telemetry teardown and exports their last spans.
	defer func() {
		// flushCtx bounds the final span export to 5 s.
		flushCtx, flushCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer flushCancel()
		// flushErr reports spans that the exporter could not send.
		if flushErr := stopTracing(flushCtx); flushErr != nil {
			slog.Warn("opentelemetry shutdown", "error", flushErr)
		}
	}()
	// gwRef holds the gateway once it exists; the telemetry loops read it
	// from their own goroutines, so a plain variable would race.
	var gwRef atomic.Pointer[gateway.Gateway]
	// tel records finished calls and keeps the live state; its session
	// counter reads the open legacy sessions of the gateway.
	tel := telemetry.New(st, telemetry.WithSessionCounter(func() map[string]int {
		// g holds the gateway, nil before it is created.
		if g := gwRef.Load(); g != nil {
			return g.OpenSessions()
		}
		return nil
	}), telemetry.WithNames(func(ctx context.Context) (map[string]string, map[string]string) {
		// servers and clients map IDs to slugs and names; a failed lookup leaves the IDs as labels.
		servers, clients := map[string]string{}, map[string]string{}
		if rows, listErr := st.ListServers(ctx); listErr == nil {
			// row holds one server row.
			for _, row := range rows {
				servers[row.ID] = row.Slug
			}
		}
		if rows, listErr := st.ListClients(ctx); listErr == nil {
			// row holds one client row.
			for _, row := range rows {
				clients[row.ID] = row.Name
			}
		}
		return servers, clients
	}))
	// A failed load leaves every client unknown until its next request.
	if loadErr := tel.Load(ctx); loadErr != nil {
		slog.Warn("telemetry load clients", "error", loadErr)
	}
	// telCtx bounds the telemetry background loops.
	telCtx, stopTel := context.WithCancel(ctx)
	go tel.Run(telCtx)
	// The defer registers after the store close and before the teardown
	// defer below, so it runs after the gateway and upstream manager stop
	// and before the store closes.
	defer func() {
		stopTel()
		// closeCtx bounds the final call flush to 15 s.
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer closeCancel()
		// closeErr reports the final flush failure.
		if closeErr := tel.Close(closeCtx); closeErr != nil {
			slog.Warn("telemetry close", "error", closeErr)
		}
		// n is the number of call records lost this run.
		if n := tel.Dropped(); n > 0 {
			slog.Warn("telemetry dropped call records", "count", n)
		}
	}()
	// dockerCtx bounds the runtime connection lifetime.
	dockerCtx, stopDocker := context.WithCancel(context.Background())
	// stopDocker releases the runtime connection on every exit path.
	defer stopDocker()
	// dockerRT holds the container runtime, nil when Docker is not configured.
	var dockerRT *docker.Runtime
	// mode holds the detected Docker mode for runtime selection.
	if mode := docker.DetectMode(); mode != docker.ModeNone {
		slog.Info("docker mode detected", "mode", string(mode))
		dockerRT = docker.New(st.InstallID())
	} else {
		slog.Info("docker disabled; only remote servers run")
	}
	// policyCache holds the client token map for downstream auth (slice 4).
	policyCache := policy.NewCache(st)
	if err := policyCache.Reload(ctx); err != nil {
		slog.Warn("policy reload", "error", err)
	} else {
		slog.Info("policy loaded")
	}
	// gw holds the downstream gateway; the callbacks below reference it
	// once it exists after the manager starts.
	var gw *gateway.Gateway
	// upstreamMgr supervises one connection per enabled server; the
	// lifecycle writer below reads its status.
	var upstreamMgr *upstream.Manager
	// lc turns state changes into system activity events on its own
	// goroutine, because the state callback must not call into the manager.
	lc := newLifecycle(tel.RecordActivity, func(id string) (upstream.Status, bool) { return upstreamMgr.Status(id) })
	// lcDone stops the lifecycle writer; lcExited reports that it returned.
	lcDone, lcExited := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(lcExited)
		lc.Run(ctx, lcDone)
	}()
	// The defer registers before the teardown defer below, so the writer
	// stops after the manager and before telemetry and the store close.
	defer func() {
		close(lcDone)
		<-lcExited
	}()
	upstreamMgr = upstream.New(st, dockerRT, st.RevealSecret,
		func(serverID string) {
			tel.CapabilitiesChanged(serverID)
			slog.Info("upstream capabilities changed", "server", serverID)
			if gw != nil {
				// capsCtx bounds the downstream re-sync after a capability change.
				capsCtx, capsCancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer capsCancel()
				// syncErr reports the profile re-sync failure for the log.
				if syncErr := gw.SyncServer(capsCtx, serverID); syncErr != nil {
					slog.Warn("gateway sync server", "server", serverID, "error", syncErr)
				}
			}
		},
		func(serverID string, state upstream.State, healthy bool) {
			slog.Info("upstream state", "server", serverID, "state", string(state))
			tel.ServerState(serverID, string(state), healthy)
			lc.Notify(serverID, state, healthy)
		},
		upstream.WithProgressHandler(func(serverID string, pctx context.Context, req *mcp.ProgressNotificationClientRequest) {
			if gw != nil {
				gw.OnUpstreamProgress(pctx, serverID, req)
			}
		}),
		// The gateway bridges legacy upstream elicitation to MRTR rounds.
		upstream.WithElicitationBridge(func(ectx context.Context, serverID string, params *mcp.ElicitParams) (*mcp.ElicitResult, error) {
			if gw == nil {
				return &mcp.ElicitResult{Action: "decline"}, nil
			}
			return gw.BridgeElicitation(ectx, serverID, params)
		}),
		upstream.WithStatsHandler(tel.ServerStats),
		// The manager records the server.signed_in event of an OAuth sign-in.
		upstream.WithActivity(tel.RecordActivity),
	)
	// teardownDocker stops the manager and containers on every exit path.
	// The defer registers before Start so it also runs when Start fails,
	// and before the store closes because it registers after it.
	defer func() {
		stopDocker()
		// stopCtx bounds supervisor and container teardown to 15 s.
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer stopCancel()
		// stopErr reports the supervisor teardown outcome.
		if stopErr := upstreamMgr.Stop(stopCtx); stopErr != nil {
			slog.Warn("upstream stop", "error", stopErr)
		} else {
			slog.Info("upstream manager stopped")
		}
		if dockerRT == nil {
			return
		}
		// allCtx gives the container fallback stop its own 15 s, so a slow
		// supervisor teardown cannot leave it with an expired context.
		allCtx, allCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer allCancel()
		// stopErr reports the container teardown outcome.
		if stopErr := dockerRT.StopAll(allCtx); stopErr != nil {
			slog.Warn("docker stop", "error", stopErr)
		} else {
			slog.Info("docker containers stopped")
		}
		_ = dockerRT.Close()
	}()
	if dockerRT != nil {
		// bootCtx bounds the first connect and orphan sweep; TDS 5.4.7
		// removes orphans before servers start. A late daemon keeps
		// retrying in runDocker while remote servers already work.
		bootCtx, bootCancel := context.WithTimeout(dockerCtx, 30*time.Second)
		if cerr := dockerRT.Connect(bootCtx); cerr != nil {
			slog.Warn("docker connect failed at startup; local servers retry with backoff", "error", cerr)
		} else if oerr := dockerRT.RemoveOrphans(bootCtx); oerr != nil {
			slog.Warn("docker remove orphans", "error", oerr)
		} else {
			slog.Info("docker orphans removed")
		}
		bootCancel()
		go runDocker(dockerCtx, dockerRT, upstreamMgr.OwnsContainer, st.ServerSlugs)
		go upstreamMgr.RunStats(dockerCtx)
	}
	// gw terminates the downstream endpoint: one profile server per profile,
	// era routing, and bearer auth over the policy cache.
	gw = gateway.New(st, policyCache, upstreamMgr, version,
		gateway.WithOnCall(func(ev gateway.CallEvent) {
			tel.Record(telemetry.Call{
				Started: ev.Started, Duration: ev.Duration, ClientID: ev.ClientID,
				AgentName: ev.AgentName, AgentVersion: ev.AgentVersion, Era: ev.Era,
				ServerID: ev.ServerID, Kind: ev.Kind, Name: ev.Name,
				Outcome: ev.Outcome, Error: ev.Error,
				Arguments: ev.Arguments, Result: ev.Result,
			})
		}),
		gateway.WithOnSeen(func(s gateway.Seen) {
			tel.Seen(s.ClientID, s.AgentName, s.AgentVersion, s.Era, s.SourceIP, s.ProtocolVersion)
		}),
		gateway.WithOnInFlight(tel.InFlight),
	)
	gwRef.Store(gw)
	if err := upstreamMgr.Start(ctx); err != nil {
		return fmt.Errorf("start upstream manager: %w", err)
	}
	// syncErr reports the initial profile sync failure.
	if syncErr := gw.SyncAll(ctx); syncErr != nil {
		return fmt.Errorf("sync gateway profiles: %w", syncErr)
	}
	slog.Info("gateway profiles synced")
	if st.KeyMismatch() {
		slog.Warn("master key does not match stored secrets; secret values stay unreadable")
	}
	// password holds the optional first-run admin password from the environment.
	if password := os.Getenv("SIGNALBOX_ADMIN_PASSWORD"); password != "" {
		// created reports whether the environment password created the admin;
		// bootErr reports the admin creation failure.
		created, bootErr := api.BootstrapAdmin(ctx, st, password)
		if bootErr != nil {
			return fmt.Errorf("create admin from SIGNALBOX_ADMIN_PASSWORD: %w", bootErr)
		}
		if created {
			slog.Info("admin user created from SIGNALBOX_ADMIN_PASSWORD")
		}
	}
	// setupDone stays true once an admin user exists and never resets.
	var setupDone atomic.Bool
	// hasAdmin reports whether first-run setup already completed.
	// adminErr reports the admin user lookup failure.
	if hasAdmin, adminErr := st.HasAdmin(ctx); adminErr != nil {
		return fmt.Errorf("check admin users: %w", adminErr)
	} else if hasAdmin {
		setupDone.Store(true)
	}
	// startedAt is the serve start time that /system reports.
	startedAt := time.Now()
	// streamsDone closes at shutdown and ends the admin SSE streams, which would otherwise hold Shutdown for its full timeout.
	streamsDone := make(chan struct{})
	// handler holds the mux with Host check and cross-origin protection.
	handler := httpserver.New(
		httpserver.Config{PublicURL: cfg.publicURL},
		httpserver.Deps{
			Mount: func(mux *http.ServeMux) {
				mux.Handle("/mcp", gw.Handler())
				mux.Handle("GET /metrics", tel.MetricsHandler())
				// deps holds the collaborators of the admin API and the Signalbox tools.
				deps := api.Deps{
					Store: st, Policy: policyCache, Gateway: gw, Upstream: upstreamMgr,
					PublicURL: cfg.publicURL, Version: version, StartedAt: startedAt, OnSetup: func() { setupDone.Store(true) },
					Live: tel, Docker: dockerRT, Done: streamsDone,
				}
				// adminAPI holds the registered operations that the Signalbox tools validate against.
				adminAPI := api.Mount(mux, deps)
				// The first SyncAll ran before this point, so SetSystemTools also
				// installs the tools in the profiles whose level is not off.
				gw.SetSystemTools(api.NewSystemTools(adminAPI, deps))
			},
			SetupDone: setupDone.Load,
			ExtraAllowedHosts: func(ctx context.Context) []string {
				// hosts holds the allowed host names from settings.
				var hosts []string
				// raw holds the stored extra hosts JSON value.
				raw, err := st.GetSetting(ctx, store.SettingExtraAllowedHosts)
				if err == nil {
					hosts = httpserver.ParseExtraHosts(raw)
				} else if !errors.Is(err, sql.ErrNoRows) {
					slog.Warn("read extra allowed hosts", "error", err)
				}
				// stored holds the public URL that setup or the settings page saved,
				// whose host the Host check accepts like the environment URL;
				// perr reports a missing setting.
				if stored, perr := st.GetSetting(ctx, store.SettingPublicURL); perr == nil {
					// u holds the parsed stored URL; uerr reports a malformed value.
					if u, uerr := url.Parse(stored); uerr == nil && u.Hostname() != "" {
						hosts = append(hosts, u.Hostname())
					}
				}
				return hosts
			},
			Ping: st.Ping,
			UI:   web.UI(),
		},
	)
	// server holds the HTTP listener with the gateway handler.
	server := &http.Server{
		Addr:    net.JoinHostPort("", strconv.Itoa(cfg.port)),
		Handler: handler,
		// ReadHeaderTimeout bounds slow request header reads.
		ReadHeaderTimeout: 10 * time.Second,
	}
	// stopped carries the listener outcome to the signal wait.
	stopped := make(chan error, 1)
	go func() {
		slog.Info("listening", "port", cfg.port)
		// serveErr reports the listener failure outside graceful shutdown.
		if serveErr := server.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			stopped <- serveErr
			return
		}
		stopped <- nil
	}()
	// signals receives SIGTERM and SIGINT for graceful shutdown.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	select {
	// serveErr carries the listener failure when it stops first.
	case err := <-stopped:
		return err
	case <-signals:
	}
	// Close the gateway first: open legacy GET streams and modern listen
	// streams would otherwise hold Shutdown waiting the full 15 s.
	gw.Close()
	// The admin SSE streams end now; other API requests finish within the Shutdown grace.
	close(streamsDone)
	// shutdownCtx bounds graceful shutdown to 15 s.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	// cancel releases the shutdown timeout resources.
	defer cancel()
	return server.Shutdown(shutdownCtx)
}

// sweepInterval spaces the periodic Docker sweep of TDS 5.4.7.
const sweepInterval = 5 * time.Minute

// runDocker retries a failed boot connect with backoff, sweeps orphans on a
// late connect, pings the daemon and logs status changes, and sweeps exited containers, stale
// test containers, empty networks, and cache volumes of deleted servers
// every 5 min. owns reports the containers that a running server still uses;
// slugs returns the slugs of the stored servers.
func runDocker(ctx context.Context, rt *docker.Runtime, owns func(name string) bool, slugs func(context.Context) (map[string]bool, error)) {
	// last holds the previously logged runtime status.
	last := rt.Status()
	// timer polls the runtime status for change logging.
	timer := time.NewTicker(5 * time.Second)
	defer timer.Stop()
	// sweepTimer fires the periodic sweep.
	sweepTimer := time.NewTicker(sweepInterval)
	defer sweepTimer.Stop()
	if !last.Connected {
		// connected reports the late-daemon Connect outcome.
		connected := make(chan error, 1)
		go func() { connected <- rt.Connect(ctx) }()
		select {
		case <-ctx.Done():
			return
		case err := <-connected:
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					slog.Warn("docker connect ended", "error", err)
				}
				return
			}
			// st holds the connected status for the log line.
			st := rt.Status()
			last = st
			slog.Info("docker connected", "mode", string(st.Mode), "engine", st.EngineVersion, "api", st.APIVersion)
			// orphansErr reports the late startup orphan cleanup failure.
			if orphansErr := rt.RemoveOrphans(ctx); orphansErr != nil {
				slog.Warn("docker remove orphans", "error", orphansErr)
			} else {
				slog.Info("docker orphans removed")
			}
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-sweepTimer.C:
			if !rt.Status().Connected {
				continue
			}
			// swept counts the removed objects, also when the sweep failed in part;
			// sweepErr reports the failures.
			// existing holds the stored server slugs; without it the sweep cannot tell which volumes to keep.
			existing, slugsErr := slugs(ctx)
			if slugsErr != nil {
				slog.Warn("docker sweep skipped: list servers", "error", slugsErr)
				continue
			}
			swept, sweepErr := rt.Sweep(ctx, owns, func(slug string) bool { return existing[slug] })
			if sweepErr != nil {
				slog.Warn("docker sweep", "error", sweepErr)
			}
			if swept.Containers+swept.Networks+swept.Volumes > 0 {
				slog.Info("docker sweep removed objects", "containers", swept.Containers, "networks", swept.Networks, "volumes", swept.Volumes)
			}
		case <-timer.C:
			// The ping keeps Connected true only while the daemon answers.
			rt.Check(ctx)
			// cur holds the current status for change detection.
			cur := rt.Status()
			if cur.Connected != last.Connected || cur.EngineVersion != last.EngineVersion {
				slog.Info("docker status", "connected", cur.Connected, "engine", cur.EngineVersion, "api", cur.APIVersion, "error", cur.LastErr)
				last = cur
			}
		}
	}
}
