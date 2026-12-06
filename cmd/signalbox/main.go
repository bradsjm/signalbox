// Command signalbox runs the Signalbox gateway. Usage:
//
//	signalbox serve        run the gateway (default with no arguments)
//	signalbox healthcheck  exit 0 when the local /healthz endpoint answers 200
package main

import (
	"context"
	"errors"
	"fmt"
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

	"signalbox/internal/httpserver"
	"signalbox/internal/store"
)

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
	cfg := config{
		publicURL: "http://localhost:8080",
		port:      8080,
		dataDir:   "/data",
		logLevel:  "info",
	}
	if raw, ok := os.LookupEnv("SIGNALBOX_PUBLIC_URL"); ok && strings.TrimSpace(raw) != "" {
		cfg.publicURL = strings.TrimSpace(raw)
	}
	if err := checkPublicURL(cfg.publicURL); err != nil {
		return config{}, err
	}
	if raw, ok := os.LookupEnv("SIGNALBOX_PORT"); ok && strings.TrimSpace(raw) != "" {
		port, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || port < 1 || port > 65535 {
			return config{}, fmt.Errorf("invalid SIGNALBOX_PORT %q: need 1-65535", raw)
		}
		cfg.port = port
	}
	if raw, ok := os.LookupEnv("SIGNALBOX_DATA_DIR"); ok && strings.TrimSpace(raw) != "" {
		cfg.dataDir = strings.TrimSpace(raw)
	}
	if raw, ok := os.LookupEnv("SIGNALBOX_LOG_LEVEL"); ok && strings.TrimSpace(raw) != "" {
		cfg.logLevel = strings.ToLower(strings.TrimSpace(raw))
	}
	return cfg, nil
}

// checkPublicURL requires an absolute http or https URL.
func checkPublicURL(raw string) error {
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
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: lv})))
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run dispatches the serve and healthcheck subcommands.
func run(args []string) error {
	name := "serve"
	if len(args) > 0 {
		name = args[0]
	}
	switch name {
	case "serve":
		return runServe()
	case "healthcheck":
		return runHealthcheck()
	default:
		return fmt.Errorf("unknown subcommand %q: want serve or healthcheck", name)
	}
}

// runHealthcheck exits 0 when the local /healthz endpoint answers 200.
func runHealthcheck() error {
	port := 8080
	if raw, ok := os.LookupEnv("SIGNALBOX_PORT"); ok && strings.TrimSpace(raw) != "" {
		p, err := strconv.Atoi(strings.TrimSpace(raw))
		if err == nil {
			port = p
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/healthz", port), nil)
	if err != nil {
		return err
	}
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
	cfg, err := parseConfig()
	if err != nil {
		return err
	}
	setupLogger(cfg.logLevel)
	ctx := context.Background()
	st, err := store.Open(ctx, cfg.dataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	slog.Info("store opened", "install_id", st.InstallID())
	if st.KeyMismatch() {
		slog.Warn("master key does not match stored secrets; secret values stay unreadable")
	}
	var setupDone atomic.Bool
	if hasAdmin, err := st.HasAdmin(ctx); err != nil {
		return fmt.Errorf("check admin users: %w", err)
	} else if hasAdmin {
		setupDone.Store(true)
	}
	handler := httpserver.New(
		httpserver.Config{PublicURL: cfg.publicURL},
		httpserver.Deps{
			SetupDone: setupDone.Load,
			ExtraAllowedHosts: func(ctx context.Context) []string {
				raw, err := st.GetSetting(ctx, store.SettingExtraAllowedHosts)
				if err != nil {
					if !errors.Is(err, sql.ErrNoRows) {
						slog.Warn("read extra allowed hosts", "error", err)
					}
					return nil
				}
				return httpserver.ParseExtraHosts(raw)
			},
			Ping: st.Ping,
		},
	)
	server := &http.Server{
		Addr:    net.JoinHostPort("", strconv.Itoa(cfg.port)),
		Handler: handler,
	}
	stopped := make(chan error, 1)
	go func() {
		slog.Info("listening", "port", cfg.port)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			stopped <- err
			return
		}
		stopped <- nil
	}()
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	select {
	case err := <-stopped:
		return err
	case <-signals:
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}
