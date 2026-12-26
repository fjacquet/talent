// Command talent is the Talent server.
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/fjacquet/talent/internal/config"
	"github.com/fjacquet/talent/internal/httpapi"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/web"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "talent:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 1 || (args[0] != "serve" && args[0] != "migrate" && args[0] != "healthcheck") {
		return errors.New("usage: talent serve|migrate|healthcheck")
	}
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	switch args[0] {
	case "healthcheck":
		return healthcheck(cfg.Addr)
	case "migrate":
		if cfg.MigrateURL == "" {
			return errors.New("TALENT_MIGRATE_URL must be set")
		}
		return store.Migrate(context.Background(), cfg.MigrateURL)
	}
	return serve(cfg)
}

func serve(cfg config.Config) error {
	if cfg.DatabaseURL == "" {
		return errors.New("TALENT_DATABASE_URL must be set")
	}
	if cfg.AuthDatabaseURL == "" {
		return errors.New("TALENT_AUTH_DATABASE_URL must be set")
	}
	app, err := store.Open(context.Background(), cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("TALENT_DATABASE_URL: %w", err)
	}
	defer app.Close()
	auth, err := store.OpenSized(context.Background(), cfg.AuthDatabaseURL, 4)
	if err != nil {
		return fmt.Errorf("TALENT_AUTH_DATABASE_URL: %w", err)
	}
	defer auth.Close()

	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: httpapi.New(httpapi.Deps{
			Ping:  func(ctx context.Context) error { return errors.Join(app.Ping(ctx), auth.Ping(ctx)) },
			Log:   log,
			Web:   dist,
			Trial: cfg.Trial,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()

	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Info("listening", "addr", cfg.Addr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}

func healthcheck(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: %s", res.Status)
	}
	return nil
}
