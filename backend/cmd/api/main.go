package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/server"
	"github.com/3rdvn/affiliate-saas/internal/platform/config"
	"github.com/3rdvn/affiliate-saas/internal/platform/db"
	"github.com/3rdvn/affiliate-saas/internal/platform/logger"
	"github.com/3rdvn/affiliate-saas/internal/platform/observability"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if err := config.RequireLoopback(cfg.HTTPAddr); err != nil {
		log.Fatal(err)
	}
	logg := logger.New(cfg.AppEnv)
	ctx := context.Background()
	shutdown, err := observability.Init(ctx, logg, cfg.OTELServiceName, cfg.OTELEndpoint)
	if err != nil {
		log.Fatal(err)
	}
	defer shutdown(context.Background())
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if cfg.RedisURL != "" {
		logg.Info("redis url is set and unused in this phase")
	}
	srv, err := server.New(cfg, logg, pool)
	if err != nil {
		log.Fatal(err)
	}
	httpSrv := &http.Server{Addr: cfg.HTTPAddr, Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		logg.Info("api listening", "addr", cfg.HTTPAddr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logg.Error("api stopped", "err", err.Error())
			os.Exit(1)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shctx)
}
