package server

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Sync on the web (owner, 2026-11-13: "setting cài đặt api bắt sửa file thì ai rảnh" + "call api là call về thật chứ
// call thử là thử đéo gì"), release item sync_tren_web:
//   - PATCH /projects/{id}/config/sync edits the six sync keys of the project's config file (project_config_write.go)
//   - POST /projects/{id}/sync/run ("Kéo đơn ngay") pulls for real in the background and answers 202 when it takes
//     longer than a short wait; GET /projects/{id}/sync tells running / last_result
//   - GET /projects/{id}/sync/merchants lists the merchant codes ACCESSTRADE really returns on the advertiser's key
// UAT never calls a partner (uat_offline); the Đối soát app never edits or pulls (its Prod shares HUB Prod's files).

const syncWebFeature = "sync_tren_web"

// uatOffline refuses a partner call on UAT (it runs with Prod's real keys but must not leave the box).
func uatOffline(w http.ResponseWriter, r *http.Request) bool {
	if !UATMode {
		return false
	}
	platformhttp.WriteError(w, r, http.StatusConflict, "uat_offline", "UAT không gọi API đối tác — thử Kéo đơn / danh sách merchant trên Prod")
	return true
}

func notOnDoisoat(w http.ResponseWriter, r *http.Request) bool {
	if !DoisoatApp {
		return false
	}
	platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
	return true
}

// ---- PATCH /projects/{id}/config/sync ----

func (s *Server) patchProjectSyncConfig(w http.ResponseWriter, r *http.Request) {
	if notOnDoisoat(w, r) {
		return
	}
	tenant, id, ok := s.syncProjectFor(w, r)
	if !ok || !s.featureGate(w, r, syncWebFeature) {
		return
	}
	c := s.projectConfigFor(r.Context(), tenant, id)
	if c == nil {
		platformhttp.WriteError(w, r, http.StatusConflict, "config_file", "Dự án chưa có file cấu hình")
		return
	}
	var body struct {
		Stamp string `json:"stamp"`
		syncPatch
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "Chỉ sửa được: bật/tắt, merchant, từ ngày, đến ngày, mã thành viên ở, mã click ở")
		return
	}
	res, err := writeProjectSync(c.file, body.Stamp, body.syncPatch)
	if errors.Is(err, errConfigStale) {
		platformhttp.WriteError(w, r, http.StatusConflict, "stale", err.Error())
		return
	}
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	if len(res.Changed) > 0 {
		if err := s.auditTenantMeta(r, "project.sync.update", id.String(), map[string]any{
			"file": filepath.Base(c.file), "changed": res.Changed, "uat": UATMode,
		}); err != nil {
			s.log.Warn("audit project.sync.update", "project", id, "err", err)
		}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"stamp": res.Stamp, "changed": res.Changed})
}

// syncLastEdit: the newest web edit of the project's sync settings (from the audit log).
func (s *Server) syncLastEdit(ctx context.Context, tenant, project uuid.UUID) map[string]any {
	var by, email, meta string
	var at time.Time
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(u.display_name, ''), COALESCE(u.email, ''), a.metadata, a.created_at
		FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_user_id
		WHERE a.tenant_id = $1 AND a.action = 'project.sync.update' AND a.target = $2
		ORDER BY a.created_at DESC, a.id DESC LIMIT 1`, tenant, project.String()).Scan(&by, &email, &meta, &at)
	if err != nil {
		return nil
	}
	if by == "" {
		by = email
	}
	var m struct {
		Changed map[string]any `json:"changed"`
	}
	_ = json.Unmarshal([]byte(meta), &m)
	return map[string]any{"by": by, "at": at.UTC().Format(time.RFC3339), "changed": m.Changed}
}

// syncEditable: may this person edit the sync block of this file here and now.
func (s *Server) syncEditable(r *http.Request, c *projectConfig) bool {
	return !DoisoatApp && c != nil && c.err == nil && c.Sync != nil && s.featureOn(r.Context(), syncWebFeature) &&
		s.can(r, "projects.manage") && s.dataScope(r).All
}

// ---- POST /projects/{id}/sync/run — Kéo đơn ngay ----

type manualRun struct {
	Running    bool        `json:"running"`
	StartedAt  string      `json:"started_at,omitempty"`
	FinishedAt string      `json:"finished_at,omitempty"`
	Result     *syncResult `json:"result,omitempty"`
	Error      string      `json:"error,omitempty"`
	done       chan struct{}
}

var manualRuns = struct {
	sync.Mutex
	byKey map[string]*manualRun
}{byKey: map[string]*manualRun{}}

// manualRunWait: how long the request waits for the pull before answering 202 (tests shorten it).
var manualRunWait = 25 * time.Second

func manualRunKey(tenant, project uuid.UUID) string { return tenant.String() + "|" + project.String() }

// manualRunState: a copy of the project's manual run (nil when none since the API started).
func manualRunState(tenant, project uuid.UUID) *manualRun {
	manualRuns.Lock()
	defer manualRuns.Unlock()
	run := manualRuns.byKey[manualRunKey(tenant, project)]
	if run == nil {
		return nil
	}
	c := *run
	c.done = nil
	return &c
}

// startManualRun starts the pull in the background; false when a manual pull of the project is still running.
func (s *Server) startManualRun(tenant, project uuid.UUID) (chan struct{}, bool) {
	manualRuns.Lock()
	defer manualRuns.Unlock()
	key := manualRunKey(tenant, project)
	if cur := manualRuns.byKey[key]; cur != nil && cur.Running {
		return nil, false
	}
	run := &manualRun{Running: true, StartedAt: time.Now().UTC().Format(time.RFC3339), done: make(chan struct{})}
	manualRuns.byKey[key] = run
	go func() {
		res, err := func() (res syncResult, err error) {
			defer func() {
				if p := recover(); p != nil {
					slog.Error("goroutine panic", "name", "manual partner sync", "panic", p, "stack", string(debug.Stack()))
					err = errors.New("Lượt kéo đơn bị lỗi bất thường")
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			return s.syncProject(ctx, tenant, project)
		}()
		manualRuns.Lock()
		run.Running = false
		run.FinishedAt = time.Now().UTC().Format(time.RFC3339)
		if err != nil {
			run.Error = err.Error()
		} else {
			run.Result = &res
		}
		manualRuns.Unlock()
		close(run.done)
	}()
	return run.done, true
}

func (s *Server) runPartnerSyncNow(w http.ResponseWriter, r *http.Request) {
	if notOnDoisoat(w, r) || uatOffline(w, r) {
		return
	}
	tenantID, id, ok := s.syncProjectFor(w, r)
	if !ok {
		return
	}
	// A sync that is off (e.g. FE Credit: the partner does not want its list API called) is never run by hand.
	if cfg, _ := s.partnerSyncView(r.Context(), tenantID, id); !cfg.Enabled {
		badRequest(w, r, "Đồng bộ API của dự án này đang tắt")
		return
	}
	if !s.featureOn(r.Context(), syncWebFeature) {
		// Old builds (feature off): pull and answer when done.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Minute)
		defer cancel()
		res, err := s.syncProject(ctx, tenantID, id)
		if err != nil {
			badRequest(w, r, err.Error())
			return
		}
		platformhttp.WriteData(w, http.StatusOK, res)
		return
	}
	done, started := s.startManualRun(tenantID, id)
	if !started {
		platformhttp.WriteError(w, r, http.StatusConflict, "busy", errSyncBusy.Error())
		return
	}
	file := ""
	if c := s.projectConfigFor(r.Context(), tenantID, id); c != nil {
		file = filepath.Base(c.file)
	}
	if err := s.auditTenantMeta(r, "project.sync.run", id.String(), map[string]any{"file": file}); err != nil {
		s.log.Warn("audit project.sync.run", "project", id, "err", err)
	}
	timer := time.NewTimer(manualRunWait)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		platformhttp.WriteData(w, http.StatusAccepted, map[string]any{"running": true})
		return
	case <-r.Context().Done():
		return
	}
	run := manualRunState(tenantID, id)
	if run.Error != "" {
		if run.Error == errSyncBusy.Error() {
			platformhttp.WriteError(w, r, http.StatusConflict, "busy", run.Error)
			return
		}
		badRequest(w, r, run.Error)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, run.Result)
}

// ---- GET /projects/{id}/sync/merchants ----

type merchantCache struct {
	Items     []atMerchant
	Total     int
	FetchedAt time.Time
	Running   bool
	Err       string
}

var merchantLists = struct {
	sync.Mutex
	byAdv map[uuid.UUID]*merchantCache
}{byAdv: map[uuid.UUID]*merchantCache{}}

const (
	merchantListDays  = 14
	merchantListPages = 10
	merchantListTTL   = 10 * time.Minute
)

// merchantFetch reads the list for an advertiser (tests swap it for a fake partner).
var merchantFetch = func(ctx context.Context, key string) ([]atMerchant, int, error) {
	return atMerchantList(ctx, &http.Client{Timeout: 30 * time.Second}, atTransactionsURL, key, merchantListDays, merchantListPages, 6*time.Second)
}

func (s *Server) syncMerchants(w http.ResponseWriter, r *http.Request) {
	if notOnDoisoat(w, r) {
		return
	}
	tenant, id, ok := s.syncProjectFor(w, r)
	if !ok || !s.featureGate(w, r, syncWebFeature) || uatOffline(w, r) {
		return
	}
	cfg, _ := s.partnerSyncView(r.Context(), tenant, id)
	if cfg.Source != "accesstrade" {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"source": cfg.Source, "items": []atMerchant{}})
		return
	}
	prj, err := s.q.GetProject(r.Context(), dbgen.GetProjectParams{ID: id, TenantID: tenant})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	adv := prj.AdvertiserID
	refresh := r.URL.Query().Get("refresh") == "1"
	merchantLists.Lock()
	cur := merchantLists.byAdv[adv]
	if cur == nil {
		cur = &merchantCache{}
		merchantLists.byAdv[adv] = cur
	}
	stale := cur.FetchedAt.IsZero() || time.Since(cur.FetchedAt) > merchantListTTL || refresh
	if stale && !cur.Running {
		key, kerr := s.advertiserAPIKey(r.Context(), adv)
		if kerr != nil {
			merchantLists.Unlock()
			badRequest(w, r, "Nhà quảng cáo chưa có API key")
			return
		}
		cur.Running = true
		goSafe("sync merchants", func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			items, total, ferr := merchantFetch(ctx, key)
			merchantLists.Lock()
			defer merchantLists.Unlock()
			cur.Running = false
			if ferr != nil {
				cur.Err = ferr.Error()
				return
			}
			cur.Items, cur.Total, cur.FetchedAt, cur.Err = items, total, time.Now(), ""
		})
	}
	items := append([]atMerchant(nil), cur.Items...)
	out := map[string]any{"source": "accesstrade", "running": cur.Running, "total": cur.Total, "days": merchantListDays, "error": cur.Err}
	if !cur.FetchedAt.IsZero() {
		out["fetched_at"] = cur.FetchedAt.UTC().Format(time.RFC3339)
	}
	merchantLists.Unlock()
	// Which project files already sync each code ("đang dùng ở dự án X").
	used := map[string][]string{}
	for code, f := range loadProjectConfigs() {
		if f.err == nil && f.Sync != nil && f.Sync.Source == "accesstrade" && f.Sync.Merchant != "" {
			used[f.Sync.Merchant] = append(used[f.Sync.Merchant], code)
		}
	}
	for i := range items {
		items[i].Used = used[items[i].Code]
	}
	out["items"] = items
	platformhttp.WriteData(w, http.StatusOK, out)
}

// syncWebRunInfo: GET /sync additions — a manual pull running, and the last one's result.
func syncWebRunInfo(tenant, project uuid.UUID) (bool, *manualRun) {
	run := manualRunState(tenant, project)
	if run == nil {
		return false, nil
	}
	return run.Running, run
}
