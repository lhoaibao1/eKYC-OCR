package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/3rdvn/affiliate-saas/internal/platform/config"
	"github.com/3rdvn/affiliate-saas/internal/platform/db"
	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
	"github.com/3rdvn/affiliate-saas/internal/platform/logger"
	"github.com/3rdvn/affiliate-saas/worker/internal/scheduler"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	logg := logger.New(cfg.AppEnv)
	ctx := context.Background()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	jobs := scheduler.New()
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"status": "ok", "jobs": len(jobs.Jobs())})
	})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			platformhttp.WriteError(w, r, http.StatusServiceUnavailable, "not_ready", "database unavailable")
			return
		}
		platformhttp.WriteData(w, http.StatusOK, map[string]string{"status": "ready"})
	})
	srv := &http.Server{Addr: cfg.WorkerAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		tick := time.NewTicker(30 * time.Second)
		defer tick.Stop()
		logg.Info("worker scheduler started", "jobs", len(jobs.Jobs()))
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				logg.Info("worker tick", "jobs", len(jobs.Jobs()))
			}
		}
	}()
	go func() {
		logg.Info("worker listening", "addr", cfg.WorkerAddr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logg.Error("worker stopped", "err", err.Error())
			os.Exit(1)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shctx)
}
