// Command hub is the backend of the climbing holds website.
//
//	hub serve            update the database schema, then answer requests
//	hub import-votes     copy the old votes of the dataset into the database
//	hub preview-publish  show what publishing would change, without writing
//	hub healthcheck      exit with 0 if a server on this machine is healthy; used by Docker
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/setrsoft/holds-dataset-hub/backend/internal/catalogue"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/config"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/database"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/hold"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/httpapi"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/identify"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/login"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/publish"
	"github.com/setrsoft/holds-dataset-hub/backend/internal/vote"
)

const usage = "usage: hub serve | import-votes | preview-publish | healthcheck"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New(usage)
	}
	switch args[0] {
	case "serve":
		return serve(ctx)
	case "import-votes":
		return importVotes(ctx)
	case "preview-publish":
		return previewPublish(ctx)
	case "healthcheck":
		return healthcheck(ctx, config.ListenAddr(os.Getenv))
	default:
		return errors.New(usage)
	}
}

func serve(ctx context.Context) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	applied, err := database.Migrate(ctx, pool)
	if err != nil {
		return err
	}
	slog.Info("database is up to date", "migrations_applied", applied)

	// In the background, so the website also starts when Hugging Face is down. It has to stop before
	// the pool closes, also when serve ends because of an error.
	syncCtx, stopSync := context.WithCancel(ctx)
	syncDone := make(chan struct{})
	go func() {
		defer close(syncDone)
		catalogue.Run(syncCtx, pool, catalogue.NewClient(), slog.Default())
	}()
	defer func() {
		stopSync()
		<-syncDone
	}()

	// Publishing confirmed identifications to Hugging Face runs in the background, like the
	// catalogue sync: first at the next 03:00 UTC, never at the start. Without a token nothing is
	// ever written. It stops before the pool closes, also when serve ends because of an error.
	if cfg.PublishToken == "" {
		slog.Info("publishing is off", "reason", "HF_PUBLISH_TOKEN is not set")
	} else {
		publishCtx, stopPublish := context.WithCancel(ctx)
		publishDone := make(chan struct{})
		go func() {
			defer close(publishDone)
			publish.Run(publishCtx, pool, publish.NewClient(cfg.PublishToken), slog.Default())
		}()
		defer func() {
			stopPublish()
			<-publishDone
		}()
	}

	// Build the login providers from the settings. A provider is offered only when both its
	// values are set; config.Load already refused a provider with only one of them. The handlers
	// are always created, even with an empty provider map.
	providers := map[string]login.Provider{}
	if cfg.HuggingFace != nil {
		p := login.HuggingFace(cfg.HuggingFace.ClientID, cfg.HuggingFace.ClientSecret)
		providers[p.Name] = p
	}
	if cfg.Google != nil {
		p := login.Google(cfg.Google.ClientID, cfg.Google.ClientSecret)
		providers[p.Name] = p
	}
	loginStore := login.NewStore(pool, cfg.Maintainers)
	loginHandlers := login.NewHandlers(loginStore, providers, cfg.PublicURL, slog.Default())

	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", cfg.ListenAddr)
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler: httpapi.New(pool, func(ctx context.Context) (hold.Catalogue, error) {
			return hold.Read(ctx, pool)
		}, httpapi.Votes{
			Store:      vote.NewStore(pool),
			LoginStore: loginStore,
			Limiter:    vote.NewAddressLimiter(time.Now),
			PublicURL:  cfg.PublicURL,
		}, httpapi.Login{Handlers: loginHandlers}, identify.NewStore(pool), slog.Default()),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(listener) }()
	slog.Info("listening", "address", listener.Addr().String())

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("stopping")
	// Not ctx: it is already cancelled, and running requests get time to finish.
	stopCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return server.Shutdown(stopCtx)
}

// importVotes checks the settings, migrates, syncs the holds and copies the old votes of the
// dataset into the database. It is run by hand, not on a schedule.
func importVotes(ctx context.Context) error {
	if _, err := config.Load(os.Getenv); err != nil {
		return err
	}
	pool, err := database.Open(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	if _, err := database.Migrate(ctx, pool); err != nil {
		return err
	}
	client := catalogue.NewClient()
	if err := catalogue.Sync(ctx, pool, client); err != nil {
		return err
	}
	count, err := catalogue.ImportVotes(ctx, pool, client)
	if err != nil {
		return err
	}
	slog.Info("imported votes", "count", count)
	return nil
}

// previewPublish shows what publishing would change, one line per value, and writes nothing. It
// needs no token, and it does not migrate or sync: it only reads the database and the dataset.
func previewPublish(ctx context.Context) error {
	if _, err := config.Load(os.Getenv); err != nil {
		return err
	}
	pool, err := database.Open(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	change, err := publish.Build(ctx, pool, publish.NewClient(""), slog.Default())
	if err != nil {
		return err
	}
	if len(change.Holds) == 0 {
		fmt.Println("nothing to publish")
		return nil
	}
	for _, d := range change.Diffs {
		fmt.Println(d)
	}
	return nil
}

func healthcheck(ctx context.Context, listenAddr string) error {
	_, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("127.0.0.1", port)+"/api/health", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: %s", res.Status)
	}
	return nil
}
