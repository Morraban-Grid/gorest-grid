// Command gorest-grid runs the reservation API and its database migrations.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Morraban-Grid/gorest-grid/internal/auth"
	"github.com/Morraban-Grid/gorest-grid/internal/config"
	"github.com/Morraban-Grid/gorest-grid/internal/httpapi"
	"github.com/Morraban-Grid/gorest-grid/internal/metrics"
	"github.com/Morraban-Grid/gorest-grid/internal/service"
	"github.com/Morraban-Grid/gorest-grid/internal/store/postgres"
	"github.com/Morraban-Grid/gorest-grid/internal/sweeper"
)

// NFR-11: graceful shutdown within 15 s.
const shutdownGrace = 15 * time.Second

const usage = "usage: gorest-grid serve|migrate"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv)
	stop()
	if err != nil {
		slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("exit", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string) error {
	if len(args) != 1 || (args[0] != "serve" && args[0] != "migrate") {
		return errors.New(usage)
	}
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))

	if args[0] == "migrate" {
		applied, err := postgres.Migrate(ctx, cfg.DatabaseURL)
		if err != nil {
			return err
		}
		logger.Info("migrations complete", "applied", applied)
		return nil
	}

	keys, err := auth.ParseKeys(cfg.APIKeys)
	if err != nil {
		return fmt.Errorf("configuration: GOREST_API_KEYS: %w", err)
	}

	recorder := metrics.New()
	store, err := postgres.Open(ctx, cfg.DatabaseURL, postgres.WithExpiryObserver(recorder.HoldsExpired))
	if err != nil {
		return err
	}
	defer store.Close()
	recorder.WatchPool(store.PoolStats)

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	logger.Info("listening", "address", listener.Addr().String())
	holds := service.NewHolds(store)
	router := httpapi.NewRouter(httpapi.Dependencies{
		Logger:    logger,
		Readiness: store,
		Keys:      keys,
		Slots:     service.NewSlots(store),
		Holds:     holds,
		Metrics:   recorder,
	})

	sweepCtx, stopSweeping := context.WithCancel(ctx)
	var sweeping sync.WaitGroup
	sweeping.Go(func() { sweeper.Run(sweepCtx, logger, cfg.SweepInterval, holds) })
	// Runs before store.Close, so no sweep uses a closed pool.
	defer func() {
		stopSweeping()
		sweeping.Wait()
	}()

	if err := httpapi.Serve(ctx, listener, router, shutdownGrace); err != nil {
		return err
	}
	logger.Info("stopped")
	return nil
}
