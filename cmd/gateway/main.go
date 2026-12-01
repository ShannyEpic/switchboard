package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ShannyEpic/switchboard/internal/gateway"
	"github.com/ShannyEpic/switchboard/internal/storage"
)

func env(k, f string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return f
}
func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	c, err := gateway.LoadConfig(env("CONFIG_PATH", "config/providers.json"))
	if err != nil {
		slog.Error("configuration", "error", err)
		os.Exit(1)
	}
	key, admin := os.Getenv("GATEWAY_API_KEY"), os.Getenv("ADMIN_API_KEY")
	if len(key) < 16 || len(admin) < 16 || key == admin {
		slog.Error("Distinct API keys of at least 16 characters required")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	cache, err := storage.NewRedis(env("REDIS_URL", "redis://localhost:6379/0"))
	if err != nil {
		slog.Error("redis config", "error", err)
		os.Exit(1)
	}
	if err = cache.Ping(ctx); err != nil {
		slog.Error("redis unavailable")
		os.Exit(1)
	}
	db, err := storage.NewPostgres(ctx, os.Getenv("DATABASE_URL"))
	cancel()
	if err != nil {
		slog.Error("database unavailable; verify DATABASE_URL and PostgreSQL connectivity")
		os.Exit(1)
	}
	defer cache.Client.Close()
	server := &http.Server{Addr: env("LISTEN_ADDR", ":8080"), Handler: gateway.New(c, cache, db, key, admin).Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: time.Duration(c.TimeoutSeconds+5) * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	done := make(chan os.Signal, 1)
	signal.Notify(done, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		slog.Info("gateway listening", "address", server.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server", "error", err)
			done <- syscall.SIGTERM
		}
	}()
	<-done
	shutdown, stop := context.WithTimeout(context.Background(), 40*time.Second)
	defer stop()
	if err := server.Shutdown(shutdown); err != nil {
		slog.Error("shutdown timed out")
		os.Exit(1)
	}
	db.Close()
}
