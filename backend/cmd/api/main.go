package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/google/uuid"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/internal/platform/config"
	"github.com/3rdvn/affiliate-saas/backend/internal/platform/db"
	"github.com/3rdvn/affiliate-saas/backend/internal/platform/logger"
	"github.com/3rdvn/affiliate-saas/backend/internal/platform/observability"
	"github.com/3rdvn/affiliate-saas/backend/server"
)

func main() {
	// Only the no-argument invocation starts the HTTP server. Validate commands before
	// opening a database or running any startup jobs.
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "admin-apply", "advertiser-key", "at-merchants", "backup-fetch",
			"backup-now", "backup-verify", "campaign-create", "clone-campaign",
			"contract-request-all", "ember-studio-connect", "ember-voice-connect", "files-drop-local",
			"files-export", "files-selftest", "files-sync", "files-verify",
			"member-announce", "member-code", "member-create", "member-welcome",
			"partner-probe", "postback-token", "project-restatus", "release-console",
			"resale", "scope-report", "storage-alert-test", "storage-report",
			"sweep-assets", "sync-test", "withdraw-for":
		default:
			fmt.Fprintln(os.Stderr, "Lệnh API không hợp lệ:", os.Args[1])
			os.Exit(2)
		}
	}
	// Bảng phát hành UAT → Prod (backend/server/release_console.go): its own small service, no database.
	if len(os.Args) > 1 && os.Args[1] == "release-console" {
		addr := "127.0.0.1:3430"
		log.Printf("release console on %s", addr)
		log.Fatal((&http.Server{Addr: addr, Handler: server.ReleaseConsoleHandler(), ReadHeaderTimeout: 5 * time.Second}).ListenAndServe())
	}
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
	if len(os.Args) > 1 && os.Args[1] == "ember-studio-connect" {
		fs := flag.NewFlagSet("ember-studio-connect", flag.ContinueOnError)
		endpoint := fs.String("endpoint", "", "Studio HTTPS origin")
		if fs.Parse(os.Args[2:]) != nil {
			os.Exit(2)
		}
		token, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err == nil {
			err = srv.ConnectEmberStudio(ctx, *endpoint, strings.TrimSpace(string(token)))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "ember-studio-connect:", err)
			os.Exit(1)
		}
		fmt.Println("Ember Studio connected over verified TLS")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "ember-voice-connect" {
		fs := flag.NewFlagSet("ember-voice-connect", flag.ContinueOnError)
		endpoint := fs.String("endpoint", "", "voice HTTPS origin")
		ca := fs.String("ca", "", "pinned certificate file")
		if fs.Parse(os.Args[2:]) != nil {
			os.Exit(2)
		}
		token, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err == nil {
			err = srv.ConnectEmberVoice(ctx, *endpoint, *ca, strings.TrimSpace(string(token)))
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "ember-voice-connect:", err)
			os.Exit(1)
		}
		fmt.Println("Ember voice connected over verified TLS")
		return
	}
	// bin/api member-create …: an operator command; it does its work and exits without serving.
	if len(os.Args) > 1 && os.Args[1] == "member-create" {
		os.Exit(memberCreate(ctx, srv, os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "withdraw-for" {
		os.Exit(withdrawFor(ctx, srv, os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "member-code" {
		os.Exit(memberCode(ctx, srv, os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "member-announce" {
		os.Exit(memberAnnounce(ctx, srv, os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "campaign-create" {
		fs := flag.NewFlagSet("campaign-create", flag.ContinueOnError)
		var in server.CampaignInput
		fs.StringVar(&in.Tenant, "tenant", "", "unit slug")
		fs.StringVar(&in.Advertiser, "advertiser", "", "advertiser name")
		fs.StringVar(&in.Name, "name", "", "campaign name")
		fs.StringVar(&in.Code, "code", "", "campaign code")
		fs.StringVar(&in.Link, "link", "", "partner link with macros")
		fs.StringVar(&in.Status, "status", "paused", "active | paused")
		fs.StringVar(&in.Eligibility, "eligibility", "open", "open | approval")
		fs.StringVar(&in.Category, "category", "", "catalog industry")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(2)
		}
		id, err := srv.CreateCampaign(ctx, in)
		if err != nil {
			fmt.Fprintln(os.Stderr, "campaign-create:", err)
			os.Exit(1)
		}
		fmt.Println("created campaign", id)
		os.Exit(0)
	}
	// Backups to RustFS (server/backup.go): one now, or open the newest one the way a restore would.
	if len(os.Args) > 1 && os.Args[1] == "backup-now" {
		if err := srv.BackupNow(ctx); err != nil {
			fmt.Fprintln(os.Stderr, "backup-now:", err)
			os.Exit(1)
		}
		fmt.Println("backup done")
		os.Exit(0)
	}
	// Admin's changes to people (owner, 2026-12-09: "Sửa được cả hai bên"; server/admin_apply.go): run by
	// scripts/shadow-lite-pull with the bundle it fetched.
	if len(os.Args) > 2 && os.Args[1] == "admin-apply" {
		if !srv.AdminPeopleSyncEnabled(ctx) {
			fmt.Fprintln(os.Stderr, "Hạng mục đồng bộ nhân sự từ Admin chưa bật")
			os.Exit(1)
		}
		lines, err := srv.AdminApply(ctx, os.Args[2])
		for _, l := range lines {
			fmt.Println(l)
		}
		srv.WaitNotifications(30 * time.Second)
		if err != nil {
			fmt.Fprintln(os.Stderr, "admin-apply:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	// Files on RustFS (server/filestore.go): copy what is missing (and compare every file), or a write/read round.
	if len(os.Args) > 1 && (os.Args[1] == "files-sync" || os.Args[1] == "files-verify") {
		reps, err := srv.SyncFiles(ctx, os.Args[1] == "files-verify")
		bad := false
		for _, r := range reps {
			fmt.Printf("%-13s local=%d uploaded=%d verified=%d missing=%d mismatched=%d\n", r.Area, r.Local, r.Uploaded, r.Verified, len(r.Missing), len(r.Mismatched))
			bad = bad || len(r.Missing) > 0 || len(r.Mismatched) > 0
		}
		if err != nil || (os.Args[1] == "files-verify" && bad) {
			fmt.Fprintln(os.Stderr, os.Args[1]+":", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	// RustFS only (owner, 2026-11-14): drop the local copies RustFS already holds byte for byte (files-mode "only"
	// first), or write every stored file into a data folder (UAT refresh, rollback to the disk copy).
	if len(os.Args) > 1 && os.Args[1] == "files-drop-local" {
		reps, err := srv.DropLocalFiles(ctx)
		for _, r := range reps {
			fmt.Printf("%-13s removed=%d kept=%d %v\n", r.Area, r.Removed, len(r.Kept), r.Kept)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "files-drop-local:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 2 && os.Args[1] == "files-export" {
		n, err := srv.ExportFiles(ctx, os.Args[2])
		fmt.Printf("files-export: %d files written to %s\n", n, os.Args[2])
		if err != nil {
			fmt.Fprintln(os.Stderr, "files-export:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "storage-alert-test" {
		srv.StorageAlertTest()
		srv.WaitNotifications(60 * time.Second)
		time.Sleep(5 * time.Second)
		fmt.Println("test alert sent to the admins")
		os.Exit(0)
	}
	if len(os.Args) > 2 && os.Args[1] == "scope-report" {
		id, err := uuid.Parse(os.Args[2])
		if err == nil {
			var out string
			if out, err = srv.ScopeReport(ctx, id); err == nil {
				fmt.Println(out)
				os.Exit(0)
			}
		}
		fmt.Fprintln(os.Stderr, "scope-report:", err)
		os.Exit(1)
	}
	if len(os.Args) > 2 && os.Args[1] == "project-restatus" {
		lines, err := srv.RestatusProject(ctx, os.Args[2], len(os.Args) > 3 && os.Args[3] == "apply")
		for _, l := range lines {
			fmt.Println(l)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "project-restatus:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "storage-report" {
		lines, err := srv.StorageReport(ctx)
		for _, l := range lines {
			fmt.Println(l)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "storage-report:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "files-selftest" {
		lines, err := srv.FilesSelfTest(ctx)
		for _, l := range lines {
			fmt.Println(l)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "files-selftest:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "backup-verify" {
		report, err := srv.BackupVerify(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "backup-verify:", err)
			os.Exit(1)
		}
		fmt.Println(report)
		os.Exit(0)
	}
	if len(os.Args) == 5 && os.Args[1] == "backup-fetch" {
		// backup-fetch <day> <file> <out>: unseal one file of a daily backup to disk (read only, nothing restored).
		if err := srv.BackupFetch(ctx, os.Args[2], os.Args[3], os.Args[4]); err != nil {
			fmt.Fprintln(os.Stderr, "backup-fetch:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "contract-request-all" {
		// Ask every member who finished eKYC to sign the service agreement (app, Zalo and email notice).
		fs := flag.NewFlagSet("contract-request-all", flag.ContinueOnError)
		tenantSlug := fs.String("tenant", "", "unit slug")
		base := fs.String("base", "https://app.3rdvn.io.vn", "app address for the links")
		by := fs.String("by", "Admin", "shown as who asked")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(2)
		}
		var tenant uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT id FROM tenants WHERE slug = $1`, *tenantSlug).Scan(&tenant); err != nil {
			fmt.Fprintln(os.Stderr, "contract-request-all: unit not found")
			os.Exit(1)
		}
		n, err := srv.RequestAllContracts(ctx, tenant, *by, *base)
		fmt.Println("asked to sign:", n)
		srv.WaitNotifications(60 * time.Second)
		time.Sleep(20 * time.Second) // the last emails go out before the process ends
		if err != nil {
			fmt.Fprintln(os.Stderr, "contract-request-all:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "advertiser-key" {
		// The key comes from the environment (ADVERTISER_API_KEY), never the command line.
		fs := flag.NewFlagSet("advertiser-key", flag.ContinueOnError)
		tenantSlug := fs.String("tenant", "dev-north", "unit slug")
		name := fs.String("advertiser", "", "advertiser name")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(2)
		}
		if err := srv.SetAdvertiserKey(ctx, *tenantSlug, *name, os.Getenv("ADVERTISER_API_KEY")); err != nil {
			fmt.Fprintln(os.Stderr, "advertiser-key:", err)
			os.Exit(1)
		}
		fmt.Println("key saved for", *name)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "postback-token" {
		// The token comes from the environment (POSTBACK_TOKEN), never the command line.
		fs := flag.NewFlagSet("postback-token", flag.ContinueOnError)
		tenantSlug := fs.String("tenant", "dev-north", "unit slug")
		code := fs.String("campaign", "", "campaign code")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(2)
		}
		if err := srv.SetPostbackToken(ctx, *tenantSlug, *code, os.Getenv("POSTBACK_TOKEN")); err != nil {
			fmt.Fprintln(os.Stderr, "postback-token:", err)
			os.Exit(1)
		}
		fmt.Println("postback token set for", *code)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "at-merchants" {
		fs := flag.NewFlagSet("at-merchants", flag.ContinueOnError)
		tenantSlug := fs.String("tenant", "dev-north", "unit slug")
		code := fs.String("campaign", "", "any ACCESSTRADE campaign code (its advertiser's key is used)")
		days := fs.Int("days", 30, "days back")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(2)
		}
		out, err := srv.AccesstradeMerchants(ctx, *tenantSlug, *code, *days)
		if err != nil {
			fmt.Fprintln(os.Stderr, "at-merchants:", err)
			os.Exit(1)
		}
		fmt.Print(out)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "partner-probe" {
		fs := flag.NewFlagSet("partner-probe", flag.ContinueOnError)
		tenantSlug := fs.String("tenant", "dev-north", "unit slug")
		code := fs.String("campaign", "", "campaign code")
		apiURL := fs.String("url", "", "partner API base to try instead of the stored one")
		days := fs.Int("days", 30, "days back")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(2)
		}
		out, err := srv.PartnerProbe(ctx, *tenantSlug, *code, *apiURL, *days)
		if err != nil {
			fmt.Fprintln(os.Stderr, "partner-probe:", err)
			os.Exit(1)
		}
		fmt.Print(out)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "clone-campaign" {
		// A new campaign with an existing one's settings (server/campaign_clone.go; owner, 2026-11-20).
		fs := flag.NewFlagSet("clone-campaign", flag.ContinueOnError)
		tenantSlug := fs.String("tenant", "dev-north", "unit slug")
		from := fs.String("from", "", "campaign code to copy")
		code := fs.String("code", "", "new campaign code")
		name := fs.String("name", "", "new campaign name")
		dest := fs.String("url", "", "destination link (empty = the copied campaign's)")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(2)
		}
		out, err := srv.CloneCampaign(ctx, *tenantSlug, *from, *code, *name, *dest)
		if err != nil {
			fmt.Fprintln(os.Stderr, "clone-campaign:", err)
			os.Exit(1)
		}
		fmt.Print(out)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "sync-test" {
		fs := flag.NewFlagSet("sync-test", flag.ContinueOnError)
		tenantSlug := fs.String("tenant", "dev-north", "unit slug")
		code := fs.String("campaign", "", "campaign code")
		days := fs.Int("days", 2, "days back (1-7)")
		if err := fs.Parse(os.Args[2:]); err != nil {
			os.Exit(2)
		}
		out, err := srv.SyncTest(ctx, *tenantSlug, *code, *days)
		if err != nil {
			fmt.Fprintln(os.Stderr, "sync-test:", err)
			os.Exit(1)
		}
		fmt.Print(out)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "sweep-assets" {
		dry := len(os.Args) > 2 && os.Args[2] == "-dry"
		files, err := srv.SweepAssets(ctx, dry)
		for _, f := range files {
			fmt.Println(f)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "sweep-assets:", err)
			os.Exit(1)
		}
		fmt.Printf("%d files (dry=%v)\n", len(files), dry)
		os.Exit(0)
	}
	if len(os.Args) > 1 && os.Args[1] == "resale" {
		os.Exit(resale(ctx, srv, os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "member-welcome" {
		os.Exit(memberWelcome(ctx, srv, os.Args[2:]))
	}
	if len(os.Args) > 1 {
		fmt.Fprintln(os.Stderr, "Thiếu hoặc sai tham số cho lệnh", os.Args[1])
		os.Exit(2)
	}
	httpSrv := &http.Server{Addr: cfg.HTTPAddr, Handler: srv.Handler(), ReadHeaderTimeout: 5 * time.Second}
	workers, stopWorkers := context.WithCancel(context.Background())
	defer stopWorkers()
	// UAT (backend/server/uat.go): only the live page updates run; every job that talks to partners, Zalo, banks or
	// backups stays on Prod.
	if server.EKYCApp {
		logg.Info("ekyc app: background jobs off")
	} else if server.DoisoatApp {
		// The Đối soát app's API (scripts/deploy-doisoat-uat): it only answers requests; HUB's API runs every job.
		logg.Info("doisoat app: background jobs off")
	} else if server.UATMode {
		go server.Supervise(workers, "RunLiveLoop", srv.RunLiveLoop)
		// Mời CTV (owner, 2026-11-07): only puts MOI-CTV orders in the HUB's own data (no network), so it runs on UAT too.
		go server.Supervise(workers, "RunReferralRewardLoop", srv.RunReferralRewardLoop)
	} else {
		go server.Supervise(workers, "RunZaloBotPoller", srv.RunZaloBotPoller)
		go server.Supervise(workers, "RunZaloOARenewLoop", srv.RunZaloOARenewLoop)
		go server.Supervise(workers, "RunPartnerSyncLoop", srv.RunPartnerSyncLoop)
		go server.Supervise(workers, "RunPartnerPostbackLoop", srv.RunPartnerPostbackLoop)
		go server.Supervise(workers, "RunContractAutoApprove", srv.RunContractAutoApprove)
		go server.Supervise(workers, "RunBackupLoop", srv.RunBackupLoop)
		go server.Supervise(workers, "RunFileSyncLoop", srv.RunFileSyncLoop)
		go server.Supervise(workers, "RunWalletReleaseLoop", srv.RunWalletReleaseLoop)
		go server.Supervise(workers, "RunCommissionFollowLoop", srv.RunCommissionFollowLoop)
		go server.Supervise(workers, "RunDeeplinkLoop", srv.RunDeeplinkLoop)
		go server.Supervise(workers, "RunLiveLoop", srv.RunLiveLoop)
		go server.Supervise(workers, "RunOrderNotifyLoop", srv.RunOrderNotifyLoop)
		go server.Supervise(workers, "RunPricingCatchUp", srv.RunPricingCatchUp)
		go server.Supervise(workers, "RunAssetSweep", srv.RunAssetSweep)
		go server.Supervise(workers, "RunPayoutGateway", srv.RunPayoutGateway)
		go server.Supervise(workers, "RunLiteReconcileLoop", srv.RunLiteReconcileLoop)
		go server.Supervise(workers, "RunReferralRewardLoop", srv.RunReferralRewardLoop)
		// No automatic payment slips (owner, 2026-10-08: payouts are recorded from the owner's Excel file).
		// go srv.RunPayoutLoop(workers)
	}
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

// withdrawFor: bin/api withdraw-for -tenant dev-north [-amount N] [-dry] RD260203 RD260121 … — withdrawal requests made
// by an admin for the members (owner, 2026-11-25); amount 0 = each one's whole withdrawable balance.
func withdrawFor(ctx context.Context, srv *server.Server, args []string) int {
	fs := flag.NewFlagSet("withdraw-for", flag.ContinueOnError)
	tenant := fs.String("tenant", "dev-north", "unit slug")
	amount := fs.Int64("amount", 0, "amount in đồng (0 = whole withdrawable balance)")
	dry := fs.Bool("dry", false, "only report")
	if err := fs.Parse(args); err != nil || fs.NArg() == 0 {
		return 2
	}
	code := 0
	for _, c := range fs.Args() {
		out, err := srv.WithdrawFor(ctx, *tenant, c, *amount, *dry)
		if err != nil {
			fmt.Fprintln(os.Stderr, "withdraw-for:", err)
			code = 1
			continue
		}
		fmt.Println(out)
	}
	srv.WaitNotifications(30 * time.Second)
	return code
}

// resale: bin/api resale -project <id> [-dry] — orders take the value the project's config field gives.
func resale(ctx context.Context, srv *server.Server, args []string) int {
	fs := flag.NewFlagSet("resale", flag.ContinueOnError)
	project := fs.String("project", "", "project id")
	dry := fs.Bool("dry", false, "only list what would change")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	id, err := uuid.Parse(*project)
	if err != nil {
		fmt.Fprintln(os.Stderr, "resale: -project must be a project id")
		return 2
	}
	rows, err := srv.ResaleProject(ctx, id, *dry)
	for _, r := range rows {
		fmt.Printf("%s\t%s\t%d -> %d\t%s\n", r.Order, r.Status, r.From, r.To, r.Skipped)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "resale:", err)
		return 1
	}
	fmt.Printf("%d orders (dry=%v)\n", len(rows), *dry)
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
