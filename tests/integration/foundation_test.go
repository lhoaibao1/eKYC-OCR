package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/server"
	"github.com/3rdvn/affiliate-saas/tests/harness"
)

func TestFoundation(t *testing.T) {
	env := harness.Boot(t)
	ctx := context.Background()
	email := fmt.Sprintf("owner-%d@example.test", time.Now().UnixNano())
	pass := "platform-pass-1"
	id, err := server.CreateActiveUser(ctx, env.Pool, email, pass, "Owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(ctx, env.Pool, id, "owner"); err != nil {
		t.Fatal(err)
	}

	status, _ := do(t, env, http.MethodGet, "/healthz", "", nil)
	if status != 200 {
		t.Fatalf("health %d", status)
	}
	status, _ = do(t, env, http.MethodGet, "/readyz", "", nil)
	if status != 200 {
		t.Fatalf("ready %d", status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": "wrong-password-1"})
	if status != 401 {
		t.Fatalf("bad login %d", status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	if status != 200 {
		t.Fatalf("login %d", status)
	}
	status, me := do(t, env, http.MethodGet, "/api/v1/auth/me", "", nil)
	if status != 200 || me["data"].(map[string]any)["platform_role"] != "owner" {
		t.Fatalf("me %d %#v", status, me)
	}

	status, _ = do(t, env, http.MethodPost, "/api/v1/control/plans", "", map[string]any{
		"code": fmt.Sprintf("growth%d", time.Now().UnixNano()%100000), "name": "Growth",
		"modules": []string{"dashboard", "api", "campaigns", "finance", "payments"},
		"quotas":  map[string]int64{"api_requests": 5},
	})
	if status != 201 {
		t.Fatalf("plan %d", status)
	}
	planCode := ""
	status, plans := do(t, env, http.MethodGet, "/api/v1/control/plans", "", nil)
	if status != 200 {
		t.Fatal(status)
	}
	for _, item := range plans["data"].([]any) {
		row := item.(map[string]any)
		if row["name"] == "Growth" {
			planCode = row["code"].(string)
		}
	}
	if planCode == "" {
		t.Fatal("plan missing")
	}

	slug := fmt.Sprintf("acme%d", time.Now().UnixNano()%1000000)
	ownerEmail := fmt.Sprintf("tenant-%d@example.test", time.Now().UnixNano())
	status, created := do(t, env, http.MethodPost, "/api/v1/control/tenants", "", map[string]any{
		"name": "Acme", "slug": slug, "owner_email": ownerEmail, "owner_password": "tenant-owner-1",
		"owner_name": "Ada", "plan_code": planCode, "license_status": "TRIAL", "brand_name": "Acme",
	})
	if status != 201 {
		t.Fatalf("tenant %d %#v", status, created)
	}
	tenantID := created["data"].(map[string]any)["id"].(string)

	other := fmt.Sprintf("other-%d@example.test", time.Now().UnixNano())
	if err := server.BootstrapPlatform(ctx, env.Pool, other, "other-should-skip-1", "X"); err != nil {
		t.Fatal(err)
	}

	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	status, _ = do(t, env, http.MethodGet, "/api/v1/auth/me", "", nil)
	if status != 401 {
		t.Fatalf("logout me %d", status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": ownerEmail, "password": "tenant-owner-1"})
	if status != 200 {
		t.Fatal(status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/tenants", "", map[string]any{
		"name": "Nope", "slug": slug + "x", "owner_email": "nope@example.test", "owner_password": "tenant-owner-1",
	})
	if status != 403 {
		t.Fatalf("tenant user control %d", status)
	}
	status, ctxBody := do(t, env, http.MethodGet, "/api/v1/tenant/context", "", nil)
	if status != 200 {
		t.Fatalf("context %d %#v", status, ctxBody)
	}
	mods := ctxBody["data"].(map[string]any)["modules"].(map[string]any)
	if mods["payments"] == true {
		t.Fatalf("payments must stay off without conversions and finance, got %v", mods)
	}
	if mods["dashboard"] != true || mods["api"] != true {
		t.Fatalf("expected dashboard and api, got %v", mods)
	}
	if mods["campaigns"] != true {
		t.Fatalf("campaigns depends on dashboard, got %v", mods)
	}
	status, _ = do(t, env, http.MethodGet, "/api/v1/tenant/modules/api", "", nil)
	if status != 200 {
		t.Fatalf("module %d", status)
	}
	status, _ = do(t, env, http.MethodGet, "/api/v1/tenant/context", "00000000-0000-0000-0000-000000000099", nil)
	if status != 403 {
		t.Fatalf("cross tenant %d", status)
	}

	status, role := do(t, env, http.MethodPost, "/api/v1/tenant/roles", "", map[string]any{
		"name": "Field", "scope": "SELF", "permissions": []string{"reports.read"},
	})
	if status != 201 {
		t.Fatalf("role %d %#v", status, role)
	}
	roleID := role["data"].(map[string]any)["id"].(string)
	fieldEmail := fmt.Sprintf("field-%d@example.test", time.Now().UnixNano())
	status, member := do(t, env, http.MethodPost, "/api/v1/tenant/members", "", map[string]any{
		"email": fieldEmail, "password": "field-pass-111", "display_name": "Field", "role_id": roleID,
	})
	if status != 201 {
		t.Fatalf("member %d %#v", status, member)
	}
	memberID := member["data"].(map[string]any)["id"].(string)
	status, _ = do(t, env, http.MethodPut, "/api/v1/tenant/members/"+memberID+"/overrides", "", map[string]string{
		"permission": "members.manage", "effect": "deny",
	})
	if status != 200 {
		t.Fatalf("override %d", status)
	}

	_, adminMe := do(t, env, http.MethodGet, "/api/v1/auth/me", "", nil)
	adminID := adminMe["data"].(map[string]any)["memberships"].([]any)[0].(map[string]any)["tenant_user_id"].(string)
	status, _ = do(t, env, http.MethodPut, "/api/v1/tenant/members/"+adminID+"/overrides", "", map[string]string{
		"permission": "members.manage", "effect": "deny",
	})
	if status != 200 {
		t.Fatal(status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/tenant/members", "", map[string]any{
		"email": fmt.Sprintf("blocked-%d@example.test", time.Now().UnixNano()), "password": "field-pass-111", "display_name": "No",
	})
	if status != 403 {
		t.Fatalf("deny should win, got %d", status)
	}

	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/licenses", "", map[string]any{
		"tenant_id": tenantID, "plan_code": planCode, "status": "ACTIVE", "expires_at": past,
	})
	if status != 201 {
		t.Fatalf("license %d", status)
	}
	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": ownerEmail, "password": "tenant-owner-1"})
	status, _ = do(t, env, http.MethodGet, "/api/v1/tenant/modules/api", "", nil)
	if status != 403 {
		t.Fatalf("expired license %d", status)
	}

	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	future := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/licenses", "", map[string]any{
		"tenant_id": tenantID, "plan_code": planCode, "status": "ACTIVE", "expires_at": future,
	})
	if status != 201 {
		t.Fatal(status)
	}
	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": ownerEmail, "password": "tenant-owner-1"})
	status, issued := do(t, env, http.MethodPost, "/api/v1/tenant/api-licenses", "", map[string]any{
		"name": "partner", "scopes": []string{"api.ping"}, "modules": []string{"api"},
		"rate_limit_per_minute": 2, "quota_per_day": 10,
	})
	if status != 201 {
		t.Fatalf("api license %d %#v", status, issued)
	}
	data := issued["data"].(map[string]any)
	token := data["client_id"].(string) + "." + data["secret"].(string)
	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	for i := 0; i < 2; i++ {
		status, _ = doAuth(t, env, "/api/v1/open/ping", "Bearer "+token)
		if status != 200 {
			t.Fatalf("ping %d status %d", i, status)
		}
	}
	status, _ = doAuth(t, env, "/api/v1/open/ping", "Bearer "+token)
	if status != 429 {
		t.Fatalf("rate %d", status)
	}
	status, _ = doAuth(t, env, "/api/v1/open/ping", "Bearer "+data["client_id"].(string)+".sk_wrong")
	if status != 401 {
		t.Fatalf("bad secret %d", status)
	}
	do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	from := time.Now().UTC().Format("2006-01-02")
	to := time.Now().UTC().Add(24 * time.Hour).Format("2006-01-02")
	status, usageBody := do(t, env, http.MethodGet, "/api/v1/control/usage?tenant_id="+tenantID+"&from="+from+"&to="+to, "", nil)
	if status != 200 {
		t.Fatalf("usage %d %#v", status, usageBody)
	}
	if len(usageBody["data"].([]any)) == 0 {
		t.Fatal("expected usage rows")
	}
}

func do(t *testing.T, e *harness.Env, method, path, tenant string, body any) (int, map[string]any) {
	t.Helper()
	var buf io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		buf = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.Base+path, buf)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tenant != "" {
		req.Header.Set("X-Tenant-ID", tenant)
	}
	res, err := e.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	payload := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&payload)
	return res.StatusCode, payload
}

func doAuth(t *testing.T, e *harness.Env, path, auth string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.Base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", auth)
	res, err := e.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	payload := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&payload)
	return res.StatusCode, payload
}
