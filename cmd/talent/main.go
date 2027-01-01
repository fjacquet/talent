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
	"uuid"

	"github.com/fjacquet/talent/internal/ai"
	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/config"
	"github.com/fjacquet/talent/internal/demo"
	"github.com/fjacquet/talent/internal/httpapi"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/rates"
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
	usage := errors.New("usage: talent serve|migrate|healthcheck|invite-space|invite-recovery <user id>|import-export <file>|drop-restoring <file>|restore-space [<space id>]|purge")
	want := map[string]int{"serve": 1, "migrate": 1, "healthcheck": 1, "invite-space": 1, "invite-recovery": 2, "import-export": 2, "drop-restoring": 2, "restore-space": 2, "purge": 1}
	// Without an id, restore-space lists.
	if len(args) == 0 || len(args) != want[args[0]] && !(len(args) == 1 && args[0] == "restore-space") {
		return usage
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
	case "invite-space", "invite-recovery":
		return invite(cfg, args)
	case "import-export", "drop-restoring":
		return importExport(cfg, args[0], args[1])
	case "restore-space", "purge":
		return deletion(cfg, args)
	}
	return serve(cfg)
}

func signIn(cfg config.Config) (*auth.Service, *store.Store, error) {
	if cfg.AuthDatabaseURL == "" {
		return nil, nil, errors.New("TALENT_AUTH_DATABASE_URL must be set")
	}
	db, err := store.OpenSized(context.Background(), cfg.AuthDatabaseURL, 4)
	if err != nil {
		return nil, nil, fmt.Errorf("TALENT_AUTH_DATABASE_URL: %w", err)
	}
	s, err := auth.New(db, cfg.Origin, time.Now)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	s.Operator = cfg.Operator
	return s, db, nil
}

// invite prints a link for the operator to hand over. Nothing else may print it.
func invite(cfg config.Config, args []string) error {
	s, db, err := signIn(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx := context.Background()
	var link string
	if args[0] == "invite-space" {
		link, err = s.InviteSpace(ctx)
	} else {
		var user uuid.UUID
		if user, err = uuid.Parse(args[1]); err != nil {
			return fmt.Errorf("user id: %w", err)
		}
		link, err = s.InviteRecovery(ctx, user)
	}
	if err != nil {
		return err
	}
	fmt.Println(link)
	return nil
}

// deletion takes a deleted family back, or erases those whose 30 days are over.
func deletion(cfg config.Config, args []string) error {
	s, db, err := signIn(cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx := context.Background()
	if args[0] == "purge" {
		n, err := s.Purge(ctx)
		fmt.Println("families erased:", n)
		return err
	}
	if len(args) == 1 {
		list, err := s.DeletedFamilies(ctx)
		for _, f := range list {
			fmt.Printf("%s\t%s\trestorable until %s\n", f.ID, f.Name, f.Until.UTC().Format("2006-01-02 15:04 MST"))
		}
		return err
	}
	space, err := uuid.Parse(args[1])
	if err != nil {
		return fmt.Errorf("space id: %w", err)
	}
	return s.RestoreSpace(ctx, space)
}

// purgeDaily erases, at the start and then once a day, the families deleted 30 days ago. The database
// lets one copy of the server do it at a time.
func purgeDaily(ctx context.Context, s *auth.Service, log *slog.Logger) {
	tick := time.NewTicker(24 * time.Hour)
	defer tick.Stop()
	for {
		n, err := s.Purge(ctx)
		if n > 0 {
			log.Info("deleted families erased", "families", n)
		}
		if err != nil && ctx.Err() == nil {
			log.Error("purge of deleted families failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// resetDaily makes the demonstration family again, at the start and then every night at 3:00 UTC. A
// failure, such as a database that is down, stops nobody else and is tried again a minute later.
func resetDaily(ctx context.Context, signer *auth.Service, book *ledger.Service, log *slog.Logger) {
	for {
		wait := time.Minute
		if err := demo.Reset(ctx, signer, book, time.Now()); err == nil {
			log.Info("demonstration family made again")
			wait = time.Until(time.Now().Add(-3 * time.Hour).Truncate(24 * time.Hour).Add(27 * time.Hour))
		} else if ctx.Err() == nil {
			log.Error("demonstration family not made again", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// scheduleDaily writes the occurrences that have come within reach and confirms those that confirm
// themselves, at the start and then every hour: a day begins at another hour in each family and moves
// with the change of hour, and a run that has nothing to do writes nothing.
func scheduleDaily(ctx context.Context, signer *auth.Service, book *ledger.Service, log *slog.Logger) {
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		written, confirmed, err := book.Plan.RunSchedules(ctx, signer)
		if written+confirmed > 0 {
			log.Info("repeating operations", "written", written, "confirmed", confirmed)
		}
		if err != nil && ctx.Err() == nil {
			log.Error("repeating operations failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// importExport makes a new family from an export and prints the link for the person who made it, or
// drops what a failed try left.
func importExport(cfg config.Config, command, path string) error {
	if cfg.DatabaseURL == "" {
		return errors.New("TALENT_DATABASE_URL must be set")
	}
	signer, authDB, err := signIn(cfg)
	if err != nil {
		return err
	}
	defer authDB.Close()
	app, err := store.OpenSized(context.Background(), cfg.DatabaseURL, 2)
	if err != nil {
		return fmt.Errorf("TALENT_DATABASE_URL: %w", err)
	}
	defer app.Close()
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if command == "drop-restoring" {
		return export.DropRestore(context.Background(), signer, file, info.Size())
	}
	link, err := ledger.ImportExport(context.Background(), signer, ledger.New(app, time.Now), file, info.Size())
	if err != nil {
		return err
	}
	fmt.Println(link)
	return nil
}

// suggester asks the AI service about categories; nil without a key.
func suggester(cfg config.Config) func(context.Context, []string, []string) (map[int]string, error) {
	if cfg.AIKey == "" {
		return nil
	}
	return ai.New(cfg.AIURL, cfg.AIModel, cfg.AIKey).Suggest
}

func serve(cfg config.Config) error {
	if cfg.DatabaseURL == "" {
		return errors.New("TALENT_DATABASE_URL must be set")
	}
	signer, authDB, err := signIn(cfg)
	if err != nil {
		return err
	}
	defer authDB.Close()
	app, err := store.Open(context.Background(), cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("TALENT_DATABASE_URL: %w", err)
	}
	defer app.Close()
	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}

	book := ledger.New(app, time.Now)
	if cfg.CategoriesFile != "" {
		file, err := os.ReadFile(cfg.CategoriesFile)
		if err == nil {
			err = book.Names.UseCategories(file)
		}
		if err != nil {
			return fmt.Errorf("TALENT_CATEGORIES_FILE: %w", err)
		}
	}
	if cfg.MerchantsFile != "" {
		file, err := os.ReadFile(cfg.MerchantsFile)
		if err == nil {
			err = book.Names.UseMerchants(file)
		}
		if err != nil {
			return fmt.Errorf("TALENT_MERCHANTS_FILE: %w", err)
		}
	}

	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	signer.Log = log
	suggest := suggester(cfg)
	if cfg.Quotes {
		book.Securities.Quotes, book.Securities.Log = &quotes.Client{}, log
		book.Reports.Rates = &rates.Source{Log: log}
	}
	// On one's own machine the demonstration keeps what one tries; elsewhere resetDaily writes it.
	if signer.Demo = cfg.Demo; cfg.Demo && signer.Local() {
		if err := demo.Fill(context.Background(), signer, book, time.Now()); err != nil {
			return fmt.Errorf("TALENT_DEMO: %w", err)
		}
	}
	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: httpapi.New(httpapi.Deps{
			Ping:    func(ctx context.Context) error { return errors.Join(app.Ping(ctx), authDB.Ping(ctx)) },
			Log:     log,
			Web:     dist,
			Origin:  cfg.Origin,
			Auth:    signer,
			App:     app,
			Ledger:  book,
			Suggest: suggest,
			MCP:     cfg.MCP,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		// Longer than the 90 s Traefik keeps a connection: closing first would give rare 502 answers.
		IdleTimeout: 120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	go purgeDaily(ctx, signer, log)
	go scheduleDaily(ctx, signer, book, log)
	if cfg.Demo && !signer.Local() {
		go resetDaily(ctx, signer, book, log)
	}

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
