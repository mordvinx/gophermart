// Command gophermart starts the loyalty system HTTP server.
package main

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/mordvinx/gophermart/internal/accrual"
	"github.com/mordvinx/gophermart/internal/config"
	"github.com/mordvinx/gophermart/internal/handler"
	"github.com/mordvinx/gophermart/internal/repository"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg := config.Load()
	db, err := sql.Open("pgx", cfg.DatabaseURI)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	store, err := repository.NewPostgres(ctx, db)
	cancel()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pollerDone := make(chan struct{})
	go func() {
		defer close(pollerDone)
		if cfg.AccrualAddress != "" {
			accrual.New(store, cfg.AccrualAddress).Run(ctx)
		}
	}()
	server := &http.Server{Addr: cfg.Address, Handler: handler.New(store).Router()}
	return serve(ctx, stop, server, pollerDone)
}

func serve(ctx context.Context, stop context.CancelFunc, server *http.Server, pollerDone <-chan struct{}) error {
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.ListenAndServe() }()
	var serverErr error
	select {
	case <-ctx.Done():
	case err := <-serverDone:
		if !errors.Is(err, http.ErrServerClosed) {
			serverErr = err
		}
		stop()
	}
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("HTTP shutdown: %v", err)
		_ = server.Close()
	}
	select {
	case <-pollerDone:
	case <-shutdownCtx.Done():
		log.Printf("accrual shutdown: %v", shutdownCtx.Err())
	}
	return serverErr
}
