package main

import (
	"context"
	"flag"
	"fmt"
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
	// bin/api member-create …: an operator command; it does its work and exits without serving.
	if len(os.Args) > 1 && os.Args[1] == "member-create" {
		os.Exit(memberCreate(ctx, srv, os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "member-code" {
		os.Exit(memberCode(ctx, srv, os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "member-announce" {
		os.Exit(memberAnnounce(ctx, srv, os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "member-welcome" {
		os.Exit(memberWelcome(ctx, srv, os.Args[2:]))
	}
	httpSrv := &http.Server{Addr: cfg.HTTPAddr, Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	workers, stopWorkers := context.WithCancel(context.Background())
	defer stopWorkers()
	go srv.RunZaloBotPoller(workers)
	go srv.RunPartnerSyncLoop(workers)
	go srv.RunDeeplinkLoop(workers)
	go srv.RunLiveLoop(workers)
	go srv.RunOrderNotifyLoop(workers)
	go srv.RunPricingCatchUp(workers)
	// No automatic payment slips (owner, 2026-10-08: payouts are recorded from the owner's Excel file).
	// go srv.RunPayoutLoop(workers)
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

// memberCreate: bin/api member-create -tenant dev-north -name "…" -email … -phone … -code RD260147 [-role publisher] [-welcome=false]
func memberCreate(ctx context.Context, srv *server.Server, args []string) int {
	fs := flag.NewFlagSet("member-create", flag.ContinueOnError)
	var in server.MemberInput
	fs.StringVar(&in.Tenant, "tenant", "", "unit slug")
	fs.StringVar(&in.Name, "name", "", "full name")
	fs.StringVar(&in.Email, "email", "", "email (login)")
	fs.StringVar(&in.Phone, "phone", "", "phone")
	fs.StringVar(&in.Code, "code", "", "employee code from the old system, e.g. RD260147")
	fs.StringVar(&in.Role, "role", "publisher", "role code")
	fs.StringVar(&in.ManagerCode, "manager", "", "direct manager's employee code (TeamLead or AM)")
	fs.BoolVar(&in.Welcome, "welcome", true, "mail the sign-in name and a first password")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	id, err := srv.CreateMember(ctx, in)
	if err != nil {
		fmt.Fprintln(os.Stderr, "member-create:", err)
		return 1
	}
	fmt.Println("created member", id)
	srv.WaitNotifications(30 * time.Second)
	return 0
}

// memberWelcome: bin/api member-welcome -tenant dev-north -email … — a new first password and the welcome mail.
func memberWelcome(ctx context.Context, srv *server.Server, args []string) int {
	fs := flag.NewFlagSet("member-welcome", flag.ContinueOnError)
	tenant := fs.String("tenant", "", "unit slug")
	email := fs.String("email", "", "email (login)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := srv.WelcomeMember(ctx, *tenant, *email); err != nil {
		fmt.Fprintln(os.Stderr, "member-welcome:", err)
		return 1
	}
	fmt.Println("welcome mail sent")
	return 0
}

// memberAnnounce: bin/api member-announce -tenant dev-north -email … — sends the managers the "Tài khoản mới được
// tạo" Zalo notice for an account made before that notice existed.
func memberAnnounce(ctx context.Context, srv *server.Server, args []string) int {
	fs := flag.NewFlagSet("member-announce", flag.ContinueOnError)
	tenant := fs.String("tenant", "", "unit slug")
	email := fs.String("email", "", "email (login)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := srv.AnnounceMember(ctx, *tenant, *email); err != nil {
		fmt.Fprintln(os.Stderr, "member-announce:", err)
		return 1
	}
	srv.WaitNotifications(30 * time.Second)
	fmt.Println("announced", *email)
	return 0
}

// memberCode: bin/api member-code -tenant dev-north -email … -code RD260175 — gives an existing account its old
// employee code (replacing an automatic one) and hands it the orders carrying that code.
func memberCode(ctx context.Context, srv *server.Server, args []string) int {
	fs := flag.NewFlagSet("member-code", flag.ContinueOnError)
	tenant := fs.String("tenant", "", "unit slug")
	email := fs.String("email", "", "email (login)")
	code := fs.String("code", "", "employee code, e.g. RD260175")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := srv.SetMemberCode(ctx, *tenant, *email, *code); err != nil {
		fmt.Fprintln(os.Stderr, "member-code:", err)
		return 1
	}
	fmt.Println("code set", *code)
	return 0
}
