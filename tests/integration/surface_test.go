package integration

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/server"
	"github.com/3rdvn/affiliate-saas/tests/harness"
)

func TestSurface(t *testing.T) {
	env := harness.Boot(t)
	req, err := http.NewRequest(http.MethodGet, env.Base+"/api/v1/meta", nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := env.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("meta %d", res.StatusCode)
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("missing nosniff")
	}
	status, meta := do(t, env, http.MethodGet, "/api/v1/meta", "", nil)
	if status != 200 || meta["data"].(map[string]any)["staging"] != true {
		t.Fatalf("staging meta %d %#v", status, meta)
	}

	email := fmt.Sprintf("surface-%d@example.test", time.Now().UnixNano())
	pass := "platform-pass-1"
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	if status != 401 {
		t.Fatal("expected unknown user")
	}
	// Reuse foundation owner creation pattern.
	status = createOwnerAndLogin(t, env)
	if status != 200 {
		t.Fatalf("login %d", status)
	}

	plan := fmt.Sprintf("surf%d", time.Now().UnixNano()%100000)
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/plans", "", map[string]any{
		"code": plan, "name": "Surface",
		"modules": []string{"dashboard", "white_label", "custom_domain", "notifications", "audit", "campaigns"},
	})
	if status != 201 {
		t.Fatalf("plan %d", status)
	}
	slug := fmt.Sprintf("surf%d", time.Now().UnixNano()%1000000)
	ownerEmail := fmt.Sprintf("surf-tenant-%d@example.test", time.Now().UnixNano())
	status, created := do(t, env, http.MethodPost, "/api/v1/control/tenants", "", map[string]any{
		"name": "Surface", "slug": slug, "owner_email": ownerEmail, "owner_password": "tenant-owner-1",
		"owner_name": "Surface Admin", "plan_code": plan, "license_status": "ACTIVE", "brand_name": "Surface",
	})
	if status != 201 {
		t.Fatalf("tenant %d %#v", status, created)
	}
	tenantID := created["data"].(map[string]any)["id"].(string)
	host := fmt.Sprintf("%s.example.test", slug)
	status, domain := do(t, env, http.MethodPost, "/api/v1/control/domains", "", map[string]any{
		"tenant_id": tenantID, "hostname": host, "kind": "custom",
	})
	if status != 201 || domain["data"].(map[string]any)["status"] != "pending" {
		t.Fatalf("domain %d %#v", status, domain)
	}
	domainID := domain["data"].(map[string]any)["id"].(string)
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/domains/"+domainID+"/status", "", map[string]string{"status": "verified"})
	if status != 200 {
		t.Fatalf("verify %d", status)
	}
	status, issued := do(t, env, http.MethodPost, "/api/v1/control/api-licenses", "", map[string]any{
		"tenant_id": tenantID, "name": "surface", "scopes": []string{"conversions.read"}, "modules": []string{"conversions"},
		"rate_limit_per_minute": 10, "quota_per_day": 20,
	})
	if status != 201 || issued["data"].(map[string]any)["secret"] == "" {
		t.Fatalf("issue %d %#v", status, issued)
	}
	licenseID := issued["data"].(map[string]any)["id"].(string)
	status, listed := do(t, env, http.MethodGet, "/api/v1/control/api-licenses", "", nil)
	if status != 200 {
		t.Fatalf("list licenses %d", status)
	}
	for _, item := range listed["data"].([]any) {
		if _, ok := item.(map[string]any)["secret"]; ok {
			t.Fatal("secret returned on list")
		}
	}
	status, rotated := do(t, env, http.MethodPost, "/api/v1/control/api-licenses/"+licenseID+"/rotate", "", map[string]any{"tenant_id": tenantID})
	if status != 200 || rotated["data"].(map[string]any)["secret"] == issued["data"].(map[string]any)["secret"] {
		t.Fatalf("rotate %d %#v", status, rotated)
	}
	status, snap := do(t, env, http.MethodGet, "/api/v1/control/tenants/"+tenantID+"/usage", "", nil)
	if status != 200 {
		t.Fatalf("usage %d %#v", status, snap)
	}
	if _, ok := snap["data"].(map[string]any)["clicks"]; !ok {
		t.Fatalf("usage payload %#v", snap)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/tenants/"+tenantID+"/status", "", map[string]string{"status": "suspended"})
	if status != 200 {
		t.Fatalf("suspend %d", status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": ownerEmail, "password": "tenant-owner-1"})
	if status != 200 {
		t.Fatalf("tenant login %d", status)
	}
	status, blocked := do(t, env, http.MethodGet, "/api/v1/tenant/context", "", nil)
	if status != 403 || blocked["error"].(map[string]any)["code"] != "tenant_suspended" {
		t.Fatalf("suspended %d %#v", status, blocked)
	}
}

func createOwnerAndLogin(t *testing.T, env *harness.Env) int {
	t.Helper()
	email := fmt.Sprintf("owner-surface-%d@example.test", time.Now().UnixNano())
	pass := "platform-pass-1"
	id, err := server.CreateActiveUser(context.Background(), env.Pool, email, pass, "Owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(context.Background(), env.Pool, id, "owner"); err != nil {
		t.Fatal(err)
	}
	status, _ := do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	return status
}
