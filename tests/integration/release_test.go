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

func TestReleaseRegistry(t *testing.T) {
	env := harness.Boot(t)
	ctx := context.Background()
	pass := "platform-pass-1"
	email := fmt.Sprintf("rel-owner-%d@example.test", time.Now().UnixNano())
	id, err := server.CreateActiveUser(ctx, env.Pool, email, pass, "Release Owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(ctx, env.Pool, id, "owner"); err != nil {
		t.Fatal(err)
	}
	supportEmail := fmt.Sprintf("rel-support-%d@example.test", time.Now().UnixNano())
	supportID, err := server.CreateActiveUser(ctx, env.Pool, supportEmail, pass, "Support")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(ctx, env.Pool, supportID, "support"); err != nil {
		t.Fatal(err)
	}
	tenantEmail := fmt.Sprintf("rel-tenant-%d@example.test", time.Now().UnixNano())
	if _, err := server.CreateActiveUser(ctx, env.Pool, tenantEmail, pass, "Tenant"); err != nil {
		t.Fatal(err)
	}

	n := time.Now().UnixNano()
	version := fmt.Sprintf("7.%d.%d", (n/1000)%100000, n%1000)
	rc := version + "-rc.1"

	status, _ := do(t, env, http.MethodGet, "/api/v1/control/releases", "", nil)
	if status != 401 {
		t.Fatalf("anonymous %d", status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": tenantEmail, "password": pass})
	if status != 200 {
		t.Fatal(status)
	}
	status, _ = do(t, env, http.MethodGet, "/api/v1/control/releases", "", nil)
	if status != 403 {
		t.Fatalf("tenant control %d", status)
	}

	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": supportEmail, "password": pass})
	if status != 200 {
		t.Fatal(status)
	}
	status, denied := do(t, env, http.MethodPost, "/api/v1/control/releases", "", map[string]any{
		"version": version, "channel": "INTERNAL", "release_notes": "no", "compatibility": "",
	})
	if status != 403 {
		t.Fatalf("support write %d %#v", status, denied)
	}

	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	if status != 200 {
		t.Fatal(status)
	}

	status, bad := do(t, env, http.MethodPost, "/api/v1/control/releases", "", map[string]any{
		"version": version + "+git.abc", "channel": "INTERNAL",
	})
	if status != 400 {
		t.Fatalf("build metadata %d %#v", status, bad)
	}

	status, created := do(t, env, http.MethodPost, "/api/v1/control/releases", "", map[string]any{
		"version": version, "channel": "PARTNER", "release_notes": "notes", "compatibility": "postgres",
	})
	if status != 201 {
		t.Fatalf("create %d %#v", status, created)
	}
	data := created["data"].(map[string]any)
	if data["status"] != "DRAFT" || data["product"] != "3rdvn-hub" || data["created_email"] != email {
		t.Fatalf("draft %#v", data)
	}
	releaseID := data["id"].(string)

	status, dup := do(t, env, http.MethodPost, "/api/v1/control/releases", "", map[string]any{
		"version": version, "channel": "PARTNER",
	})
	if status != 409 {
		t.Fatalf("duplicate %d %#v", status, dup)
	}

	status, edited := do(t, env, http.MethodPut, "/api/v1/control/releases/"+releaseID, "", map[string]any{
		"version": version, "channel": "PARTNER", "release_notes": "edited", "compatibility": "postgres 16",
	})
	if status != 200 || edited["data"].(map[string]any)["release_notes"] != "edited" {
		t.Fatalf("edit %d %#v", status, edited)
	}

	status, _ = do(t, env, http.MethodPost, "/api/v1/control/releases/"+releaseID+"/publish", "", nil)
	if status != 409 {
		t.Fatalf("publish draft %d", status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/releases/"+releaseID+"/approve", "", nil)
	if status != 409 {
		t.Fatalf("approve draft %d", status)
	}

	for _, step := range []struct {
		path   string
		status string
	}{
		{"candidate", "CANDIDATE"},
		{"approve", "APPROVED"},
		{"publish", "PUBLISHED"},
		{"retire", "RETIRED"},
	} {
		status, moved := do(t, env, http.MethodPost, "/api/v1/control/releases/"+releaseID+"/"+step.path, "", nil)
		if status != 200 {
			t.Fatalf("%s %d %#v", step.path, status, moved)
		}
		if moved["data"].(map[string]any)["status"] != step.status {
			t.Fatalf("%s %#v", step.path, moved["data"])
		}
	}
	published := doMust(t, env, http.MethodGet, "/api/v1/control/releases/"+releaseID)
	row := published["data"].(map[string]any)
	if row["approved_at"] == nil || row["published_at"] == nil || row["retired_at"] == nil {
		t.Fatalf("timestamps %#v", row)
	}
	if row["approved_email"] != email || row["published_email"] != email {
		t.Fatalf("actors %#v", row)
	}

	status, _ = do(t, env, http.MethodPut, "/api/v1/control/releases/"+releaseID, "", map[string]any{
		"version": version, "channel": "PARTNER", "release_notes": "nope", "compatibility": "",
	})
	if status != 409 {
		t.Fatalf("edit retired %d", status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/releases/"+releaseID+"/publish", "", nil)
	if status != 409 {
		t.Fatalf("republish %d", status)
	}

	status, rcRow := do(t, env, http.MethodPost, "/api/v1/control/releases", "", map[string]any{
		"version": rc, "channel": "PARTNER", "release_notes": "rc", "compatibility": "",
	})
	if status != 201 {
		t.Fatalf("rc draft %d %#v", status, rcRow)
	}
	rcID := rcRow["data"].(map[string]any)["id"].(string)
	for _, path := range []string{"candidate", "approve"} {
		status, moved := do(t, env, http.MethodPost, "/api/v1/control/releases/"+rcID+"/"+path, "", nil)
		if status != 200 {
			t.Fatalf("rc %s %d %#v", path, status, moved)
		}
	}
	status, blocked := do(t, env, http.MethodPost, "/api/v1/control/releases/"+rcID+"/publish", "", nil)
	if status != 409 {
		t.Fatalf("rc partner publish %d %#v", status, blocked)
	}

	uat := version + "-rc.2"
	status, uatRow := do(t, env, http.MethodPost, "/api/v1/control/releases", "", map[string]any{
		"version": uat, "channel": "UAT",
	})
	if status != 201 {
		t.Fatalf("uat %d %#v", status, uatRow)
	}
	uatID := uatRow["data"].(map[string]any)["id"].(string)
	status, jumped := do(t, env, http.MethodPost, "/api/v1/control/releases/"+uatID+"/publish", "", nil)
	if status != 409 {
		t.Fatalf("candidate skip %d %#v", status, jumped)
	}

	status, audit := do(t, env, http.MethodGet, "/api/v1/control/audit", "", nil)
	if status != 200 {
		t.Fatal(status)
	}
	seen := map[string]bool{}
	for _, item := range audit["data"].([]any) {
		row := item.(map[string]any)
		if row["target"] == releaseID {
			seen[row["action"].(string)] = true
		}
	}
	for _, action := range []string{"release.create", "release.candidate", "release.approve", "release.publish", "release.retire"} {
		if !seen[action] {
			t.Fatalf("missing audit %s in %#v", action, seen)
		}
	}
}

func doMust(t *testing.T, e *harness.Env, method, path string) map[string]any {
	t.Helper()
	status, body := do(t, e, method, path, "", nil)
	if status != 200 {
		t.Fatalf("%s %d %#v", path, status, body)
	}
	return body
}
