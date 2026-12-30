package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"apptime/backend/internal/auth"
	"apptime/backend/internal/httpserver"
	"apptime/backend/internal/monitoring"
	"apptime/backend/internal/store"
	"apptime/backend/migrations"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// @title Apptime API
// @version 1.0
// @description API for authentication, profiles, files and monitors.
// @BasePath /
// @securityDefinitions.apikey BearerAuth
// @in header
// @name Authorization
// @description Enter Bearer followed by the access token.
//go:generate go tool swag init -g main.go -d .,../../internal --output ../../docs --outputTypes json,yaml

func main() {
	dsn := os.Getenv("DATABASE_URL")
	secret := os.Getenv("JWT_SECRET")
	origin := envDefault("FRONTEND_ORIGIN", "http://localhost:3000")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	if len(secret) < 32 {
		log.Fatal("JWT_SECRET must contain at least 32 bytes")
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || strings.Contains(origin, "*") {
		log.Fatal("FRONTEND_ORIGIN must be a single HTTP(S) origin without a path")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		log.Fatalf("connect to database: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Fatalf("access database connection: %v", err)
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(32)
	sqlDB.SetMaxIdleConns(8)
	if err := migrations.Apply(db); err != nil {
		log.Fatalf("migrate database: %v", err)
	}
	repo := store.New(db)
	service, err := auth.New(repo, []byte(secret))
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: envDefault("SERVER_ADDR", ":8080"), Handler: httpserver.NewWithStorageDirs(service, origin, envDefault("AVATAR_DIR", "uploads/avatars"), envDefault("FILE_DIR", "uploads/files"), repo), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	workers, err := strconv.Atoi(envDefault("MONITOR_WORKERS", "128"))
	if err != nil || workers < 1 || workers > 4096 {
		log.Fatal("MONITOR_WORKERS must be an integer from 1 to 4096")
	}
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		monitoring.Run(ctx, repo, workers)
	}()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("server shutdown: %v", err)
		}
	}()
	log.Printf("listening on %s", server.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	stop()
	<-monitorDone
}

func envDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
