package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"trustdist/internal/app"
	"trustdist/internal/background"
	"trustdist/internal/config"
	"trustdist/internal/store"
	"trustdist/internal/transport"
)

// succeedOnFirst is a simple payment gateway that always succeeds.
// In a real deployment this would call an external banking API.
type succeedGateway struct{}

func (succeedGateway) Pay(_ context.Context, req app.PaymentRequest) (app.PaymentResult, error) {
	return app.PaymentResult{Success: true}, nil
}

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		log.Error("failed to load config", "err", err)
		os.Exit(1)
	}

	memStore := store.NewMemoryStore()
	svc := app.NewService(memStore, succeedGateway{}, app.Config{
		ConfirmationTimeout: cfg.ConfirmationTimeout,
		PaymentMaxRetries:   cfg.PaymentMaxRetries,
	}, log)

	handler := transport.NewHandler(svc, cfg, log)
	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      handler.Routes(),
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	sched := background.NewScheduler(svc, cfg.ScanInterval, log)
	sched.Start(context.Background())

	// Graceful shutdown: listen for SIGINT/SIGTERM, then shut down
	// the background scheduler and the HTTP server in sequence.
	go func() {
		log.Info("server starting", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server error", "err", err)
			os.Exit(1)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	log.Info("shutdown signal received", "signal", sig.String())

	sched.Stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("server shutdown error", "err", err)
	}
	log.Info("server stopped cleanly")
}
