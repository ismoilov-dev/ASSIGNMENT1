package main

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/ismoilov-dev/ASSIGNMENT1/internal/config"
	"github.com/ismoilov-dev/ASSIGNMENT1/internal/database"
	"github.com/ismoilov-dev/ASSIGNMENT1/internal/httpapi"
)

func main() {
	cfg := config.Load()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	db, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.NewHandler(db),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("listening on %s", cfg.HTTPAddr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
