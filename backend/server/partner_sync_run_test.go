package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Sync on the web (owner, 2026-11-13, release item sync_tren_web): PATCH of the config file's sync block, Kéo đơn
// ngay in the background, the merchant list — with rights, the feature switch, UAT and the Đối soát app.
func TestSyncWebEndpoints(t *testing.T) {
	s, _, _ := bootSignupServer(t) // works in a temp folder: config/projects below is not the repository's
	releaseAll(t, s)
	ctx := context.Background()
	tenant, plan, adv, project, camp := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	code := "SYNCWEB" + strings.ToUpper(tenant.String()[:6])
	exec(`INSERT INTO tenants(id,slug,name,status) VALUES($1,$2,'Sync web test','active')`, tenant, "syncweb-"+tenant.String())
	exec(`INSERT INTO plans(id,code,name) VALUES($1,$2,'Sync web test')`, plan, "syncweb-"+plan.String())
	exec(`INSERT INTO plan_modules(plan_id,module_key) SELECT $1,key FROM modules`, plan)
	exec(`INSERT INTO licenses(tenant_id,plan_id,status,starts_at) VALUES($1,$2,'ACTIVE',now()-interval '1 hour')`, tenant, plan)
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Sync partner','active','unconfigured')`, adv, tenant)
	exec(`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Sync project','active')`, project, tenant, adv)
	exec(`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Sync campaign',$4,'active','https://example.test',$5,'open','{"advertiser":{"model":"fixed","amount":1000},"publisher":{"model":"fixed","amount":500}}')`, camp, tenant, project, code, hashToken(camp.String()))
	type person struct{ user, member, pub uuid.UUID }
	var people []person
	add := func(role, name string) person {
		var p person
		email := name + "-" + tenant.String() + "@example.test"
		var roleID uuid.UUID
		if err := s.lite.db.QueryRow(`SELECT id FROM roles WHERE tenant_id=? AND code=?`, tenant.String(), role).Scan(&roleID); err != nil {
			t.Fatal(err)
		}
		if err := s.pool.QueryRow(ctx, `INSERT INTO publishers(tenant_id,name,email,status) VALUES($1,$2,$3,'approved') RETURNING id`, tenant, name, email).Scan(&p.pub); err != nil {
			t.Fatal(err)
		}
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "test-only-password-123", roleID, "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		if err := s.pool.QueryRow(ctx, `SELECT u.id,tu.id FROM users u JOIN tenant_users tu ON tu.user_id=u.id WHERE tu.tenant_id=$1 AND u.email=$2`, tenant, email).Scan(&p.user, &p.member); err != nil {
			t.Fatal(err)
		}
		people = append(people, p)
		return p
	}
	t.Cleanup(func() {
		for _, table := range []string{"conversions", "campaigns", "projects", "advertisers", "publishers", "audit_logs", "tenant_users", "licenses"} {
			_, _ = s.pool.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", tenant)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenants WHERE id=$1`, tenant)
		for _, p := range people {
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, p.user)
		}
		_, _ = s.pool.Exec(ctx, `DELETE FROM plans WHERE id=$1`, plan)
		projectConfigs.Lock()
		projectConfigs.byCode, projectConfigs.stamp, projectConfigs.checked = nil, "", time.Time{}
		projectConfigs.Unlock()
	})
	admin, member := add("admin", "SyncAdmin"), add("publisher", "SyncMember")

	// The advertiser reads ACCESSTRADE with a key (never called here: the lock / fake below stop before any call).
	if err := s.lite.ensureAdvertiserProfile(ctx); err != nil {
		t.Fatal(err)
	}
	sealed, _ := s.sealSecret([]byte("k"))
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO advertiser_profile(advertiser_id, tenant_id, api_url, api_key) VALUES (?,?,?,?)`, adv.String(), tenant.String(), "https://api.accesstrade.vn/v1/transactions", sealed); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(projectConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(projectConfigDir, code+".json")
	body := "{\n  \"code\": \"" + code + "\",\n  \"report\": \"orders\",\n  \"sync\": {\n    \"enabled\": true,\n    \"source\": \"accesstrade\",\n    \"merchant\": \"old_code\",\n    \"since\": \"2026-11-01\",\n    \"member_sub\": \"sub1\",\n    \"api\": {}\n  }\n}\n"
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	projectConfigs.Lock()
	projectConfigs.byCode, projectConfigs.stamp, projectConfigs.checked = nil, "", time.Time{}
	projectConfigs.Unlock()

	request := func(p person, method string, payload any) *http.Request {
		raw, _ := json.Marshal(payload)
		r := httptest.NewRequest(method, "/", bytes.NewReader(raw)).WithContext(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member))
		route := chi.NewRouteContext()
		route.URLParams.Add("id", project.String())
		return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, route))
	}
	call := func(h http.HandlerFunc, r *http.Request, want int) map[string]any {
		t.Helper()
		rr := httptest.NewRecorder()
		h(rr, r)
		if rr.Code != want {
			t.Fatalf("%s: %d want %d: %s", r.Method, rr.Code, want, rr.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return out
	}
	stamp := func() string {
		out := call(s.getProjectConfig, request(admin, http.MethodGet, nil), 200)
		data := out["data"].(map[string]any)
		if data["editable"] != true {
			t.Fatalf("admin cannot edit: %+v", data)
		}
		return data["stamp"].(string)
	}

	// Rights: a member is refused; the admin's save lands in the file and the audit log.
	call(s.patchProjectSyncConfig, request(member, http.MethodPatch, map[string]any{"stamp": stamp(), "merchant": "x"}), 403)
	call(s.patchProjectSyncConfig, request(admin, http.MethodPatch, map[string]any{"stamp": stamp(), "only_field": "x"}), 400) // not editable on the web
	call(s.patchProjectSyncConfig, request(admin, http.MethodPatch, map[string]any{"stamp": "old", "merchant": "x"}), 409)
	call(s.patchProjectSyncConfig, request(admin, http.MethodPatch, map[string]any{"stamp": stamp(), "merchant": "new_code"}), 200)
	if raw, _ := os.ReadFile(file); !strings.Contains(string(raw), `"merchant": "new_code",`) {
		t.Fatalf("file not saved:\n%s", raw)
	}
	var meta string
	if err := s.pool.QueryRow(ctx, `SELECT metadata FROM audit_logs WHERE tenant_id=$1 AND action='project.sync.update' AND target=$2`, tenant, project.String()).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, `"merchant":["old_code","new_code"]`) || !strings.Contains(meta, code+".json") {
		t.Fatalf("audit metadata %s", meta)
	}
	got := call(s.getProjectConfig, request(admin, http.MethodGet, nil), 200)["data"].(map[string]any)
	if last, _ := got["last_edit"].(map[string]any); last == nil || last["by"] == "" {
		t.Fatalf("last_edit %+v", got["last_edit"])
	}

	// Kéo đơn ngay while the loop holds the project's lock: 409, nothing imported, no partner call.
	lockName := "partner-sync:" + tenant.String() + ":" + project.String()
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	release := func() {
		if !released {
			released = true
			_, _ = conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, lockName)
			conn.Release()
		}
	}
	t.Cleanup(release) // the pool cannot close while this connection is out
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, lockName); err != nil {
		t.Fatal(err)
	}
	call(s.runPartnerSyncNow, request(admin, http.MethodPost, nil), 409)
	var orders int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM conversions WHERE campaign_id=$1`, camp).Scan(&orders)
	if orders != 0 {
		t.Fatalf("%d orders imported", orders)
	}
	release()
	sync := call(s.getPartnerSync, request(admin, http.MethodGet, nil), 200)["data"].(map[string]any)
	if last, _ := sync["last_result"].(map[string]any); sync["running"] != false || last == nil || !strings.Contains(last["error"].(string), "đang đồng bộ") {
		t.Fatalf("GET sync after busy run: %+v", sync)
	}
	// A manual pull still running: a second press is refused before anything starts.
	key := manualRunKey(tenant, project)
	manualRuns.Lock()
	manualRuns.byKey[key] = &manualRun{Running: true}
	manualRuns.Unlock()
	call(s.runPartnerSyncNow, request(admin, http.MethodPost, nil), 409)
	manualRuns.Lock()
	delete(manualRuns.byKey, key)
	manualRuns.Unlock()
	if n := 0; s.pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE tenant_id=$1 AND action='project.sync.run'`, tenant).Scan(&n) != nil || n != 1 {
		t.Fatalf("project.sync.run audited %d times, want 1", n)
	}

	// Merchant list: read in the background from the partner (faked here), then served from the cache.
	fetch := merchantFetch
	t.Cleanup(func() { merchantFetch = fetch })
	merchantFetch = func(_ context.Context, key string) ([]atMerchant, int, error) {
		if key != "k" {
			t.Errorf("key %q", key)
		}
		return []atMerchant{{Code: "new_code", Count: 3}, {Code: "TNEX VAY--902", Count: 1}}, 4, nil
	}
	call(s.syncMerchants, request(member, http.MethodGet, nil), 403)
	call(s.syncMerchants, request(admin, http.MethodGet, nil), 200)
	var items []any
	for i := 0; i < 100 && len(items) == 0; i++ {
		time.Sleep(20 * time.Millisecond)
		data := call(s.syncMerchants, request(admin, http.MethodGet, nil), 200)["data"].(map[string]any)
		items, _ = data["items"].([]any)
	}
	if len(items) != 2 {
		t.Fatalf("merchants %+v", items)
	}
	if used, _ := items[0].(map[string]any)["used_by"].([]any); len(used) != 1 || used[0] != code {
		t.Fatalf("used_by %+v", items[0])
	}

	// UAT: no partner call at all.
	t.Cleanup(func() { UATMode, DoisoatApp = false, false }) // a failed check below must not leave the mode on
	UATMode = true
	call(s.runPartnerSyncNow, request(admin, http.MethodPost, nil), 409)
	call(s.syncMerchants, request(admin, http.MethodGet, nil), 409)
	call(s.testPartnerSync, request(admin, http.MethodPost, map[string]any{"days": 1}), 409)
	UATMode = false

	// Đối soát app: never edits or pulls.
	DoisoatApp = true
	call(s.patchProjectSyncConfig, request(admin, http.MethodPatch, map[string]any{"stamp": fileStamp(file), "merchant": "y"}), 404)
	call(s.runPartnerSyncNow, request(admin, http.MethodPost, nil), 404)
	call(s.syncMerchants, request(admin, http.MethodGet, nil), 404)
	DoisoatApp = false

	// Feature off (Prod before the owner ticks it): the new API answers 404, GET config has no editor fields.
	if err := s.lite.SaveTenantSetting(ctx, uuid.Nil, releaseItemsKey, `{"on":[]}`); err != nil {
		t.Fatal(err)
	}
	featureCache.Lock()
	featureCache.at = time.Time{}
	featureCache.Unlock()
	t.Cleanup(func() { releaseAll(t, s) })
	call(s.patchProjectSyncConfig, request(admin, http.MethodPatch, map[string]any{"stamp": fileStamp(file), "merchant": "y"}), 404)
	call(s.syncMerchants, request(admin, http.MethodGet, nil), 404)
	if data := call(s.getProjectConfig, request(admin, http.MethodGet, nil), 200)["data"].(map[string]any); data["stamp"] != nil || data["editable"] != nil {
		t.Fatalf("feature off shows editor fields: %+v", data)
	}
	if raw, _ := os.ReadFile(file); !strings.Contains(string(raw), `"merchant": "new_code",`) {
		t.Fatal("file changed while refused")
	}
}
