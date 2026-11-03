package main

import (
	"context"
	"log"
	"path/filepath"

	"github.com/3rdvn/affiliate-saas/backend/internal/platform/config"
	"github.com/3rdvn/affiliate-saas/backend/internal/platform/db"
	"github.com/3rdvn/affiliate-saas/backend/server"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	dir := cfg.MigrationsDir
	if !filepath.IsAbs(dir) {
		root, err := db.FindRoot()
		if err != nil {
			log.Fatal(err)
		}
		dir = filepath.Join(root, dir)
	}
	if err := db.Migrate(ctx, pool, dir); err != nil {
		log.Fatal(err)
	}
	if cfg.BootstrapEmail != "" {
		if err := server.BootstrapPlatform(ctx, pool, cfg.BootstrapEmail, cfg.BootstrapPassword, "Platform owner"); err != nil {
			log.Fatal(err)
		}
	}
	log.Println("migrations applied")
}
