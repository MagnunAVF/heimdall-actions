// Command api runs the Heimdall HTTP API. It reads configuration from the environment and
// flags, wires dependencies and serves until SIGTERM or SIGINT, then shuts down gracefully.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MagnunAVF/heimdall-actions/internal/api"
	"github.com/MagnunAVF/heimdall-actions/internal/api/auth"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/config"
	"github.com/MagnunAVF/heimdall-actions/internal/platform/obs"
)

// Config is the API's configuration.
type Config struct {
	Addr            string        // HEIMDALL_API_ADDR, or -addr
	LogLevel        slog.Level    // HEIMDALL_LOG_LEVEL
	ShutdownTimeout time.Duration // HEIMDALL_SHUTDOWN_TIMEOUT
	OIDCIssuer      string        // HEIMDALL_OIDC_ISSUER: the Keycloak realm URL, exact `iss`
	OIDCAudience    string        // HEIMDALL_OIDC_AUDIENCE: required in `aud`
	OIDCJWKSURL     string        // HEIMDALL_OIDC_JWKS_URL: empty derives it from the issuer
	OIDCClockSkew   time.Duration // HEIMDALL_OIDC_CLOCK_SKEW
}

const (
	defaultAddr            = ":8081" // Keycloak owns 8080 in the local stack.
	defaultShutdownTimeout = 5 * time.Second
	defaultOIDCIssuer      = "http://localhost:8080/realms/heimdall"
	defaultOIDCAudience    = "heimdall-api"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.LookupEnv, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
		stop()
		os.Exit(1) // stop() already ran; nothing else is deferred.
	}
}

// run loads the configuration, then serves until ctx is done. Logs go to stderr.
func run(ctx context.Context, args []string, lookup config.LookupFunc, stderr io.Writer) error {
	cfg, err := loadConfig(args, lookup, stderr)
	if err != nil {
		return err
	}
	log := obs.NewLogger(stderr, cfg.LogLevel)

	// No I/O here: the JWKS is fetched on first use, so the API starts without Keycloak.
	verifier, err := auth.NewVerifier(auth.Config{
		Issuer:    cfg.OIDCIssuer,
		Audience:  cfg.OIDCAudience,
		JWKSURL:   cfg.OIDCJWKSURL,
		ClockSkew: cfg.OIDCClockSkew,
		Logger:    log,
	})
	if err != nil {
		return fmt.Errorf("building token verifier: %w", err)
	}

	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listening on %q: %w", cfg.Addr, err)
	}
	log.InfoContext(ctx, "listening", "addr", ln.Addr().String())

	app := api.New(api.Options{Logger: log, Verifier: verifier})
	if err := api.Serve(ctx, app, ln, cfg.ShutdownTimeout); err != nil {
		return fmt.Errorf("running api: %w", err)
	}
	log.InfoContext(ctx, "shutdown complete")
	return nil
}

// loadConfig reads the environment through lookup; the -addr flag overrides HEIMDALL_API_ADDR.
func loadConfig(args []string, lookup config.LookupFunc, stderr io.Writer) (Config, error) {
	fs := flag.NewFlagSet("api", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "", "listen address (overrides HEIMDALL_API_ADDR; default "+defaultAddr+")")
	if err := fs.Parse(args); err != nil {
		return Config{}, fmt.Errorf("parsing flags: %w", err)
	}

	e := config.New(lookup)
	cfg := Config{
		Addr:            e.String("HEIMDALL_API_ADDR", defaultAddr),
		LogLevel:        e.LogLevel("HEIMDALL_LOG_LEVEL", slog.LevelInfo),
		ShutdownTimeout: e.Duration("HEIMDALL_SHUTDOWN_TIMEOUT", defaultShutdownTimeout),
		OIDCAudience:    e.String("HEIMDALL_OIDC_AUDIENCE", defaultOIDCAudience),
		OIDCClockSkew:   e.Duration("HEIMDALL_OIDC_CLOCK_SKEW", auth.DefaultClockSkew),
	}
	if u := e.URL("HEIMDALL_OIDC_ISSUER", defaultOIDCIssuer); u != nil {
		cfg.OIDCIssuer = u.String()
	}
	if u := e.URL("HEIMDALL_OIDC_JWKS_URL", ""); u != nil {
		cfg.OIDCJWKSURL = u.String()
	}
	if err := e.Err(); err != nil {
		return Config{}, fmt.Errorf("loading config: %w", err)
	}
	if *addr != "" {
		cfg.Addr = *addr
	}
	return cfg, nil
}
