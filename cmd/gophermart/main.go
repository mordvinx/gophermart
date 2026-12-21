// Command gophermart starts the loyalty system HTTP server.
package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/mordvinx/gophermart/internal/accrual"
	"github.com/mordvinx/gophermart/internal/config"
	"github.com/mordvinx/gophermart/internal/handler"
	"github.com/mordvinx/gophermart/internal/repository"
)

func main() {
	cfg := config.Load()
	db, err := sql.Open("pgx", cfg.DatabaseURI)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	store, err := repository.NewPostgres(ctx, db)
	cancel()
	if err != nil {
		log.Fatal(err)
	}
	if cfg.AccrualAddress != "" {
		go accrual.New(store, cfg.AccrualAddress).Run(context.Background())
	}
	if err := http.ListenAndServe(cfg.Address, handler.New(store).Router()); err != nil {
		log.Fatal(err)
	}
}
