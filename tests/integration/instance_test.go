package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/server"
	"github.com/3rdvn/affiliate-saas/tests/harness"
)

func TestInstanceRegistry(t *testing.T) {
	env := harness.Boot(t)
	pass := "platform-pass-1"
	email := fmt.Sprintf("inst-owner-%d@example.test", time.Now().UnixNano())
	id, err := server.CreateActiveUser(t.Context(), env.Pool, email, pass, "Instance Owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(t.Context(), env.Pool, id, "owner"); err != nil {
		t.Fatal(err)
	}
	supportEmail := fmt.Sprintf("inst-support-%d@example.test", time.Now().UnixNano())
	supportID, err := server.CreateActiveUser(t.Context(), env.Pool, supportEmail, pass, "Support")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(t.Context(), env.Pool, supportID, "support"); err != nil {
		t.Fatal(err)
	}

	status, _ := do(t, env, http.MethodGet, "/api/v1/control/instances", "", nil)
	if status != 401 {
		t.Fatalf("anonymous %d", status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	if status != 200 {
		t.Fatal(status)
	}

	status, plans := do(t, env, http.MethodGet, "/api/v1/control/plans", "", nil)
	if status != 200 {
		t.Fatal(status)
	}
	planCode := ""
	for _, item := range plans["data"].([]any) {
		row := item.(map[string]any)
		if row["name"] == "Growth" {
			planCode = row["code"].(string)
		}
	}
	if planCode == "" {
		t.Fatal("plan missing")
	}

	n := time.Now().UnixNano()
	tenantA := mustTenant(t, env, fmt.Sprintf("ia%d", n), fmt.Sprintf("ia-%d@example.test", n), "Customer A", planCode)
	tenantB := mustTenant(t, env, fmt.Sprintf("ib%d", n), fmt.Sprintf("ib-%d@example.test", n), "Customer B", planCode)
	keyA := mustAPILicense(t, env, tenantA.id, "install-a")
	keyB := mustAPILicense(t, env, tenantB.id, "install-b")
	keyA2 := mustAPILicense(t, env, tenantA.id, "install-a2")

	status, badOwner := do(t, env, http.MethodPost, "/api/v1/control/instances", "", map[string]any{
		"license_id": tenantA.license, "api_license_id": keyA.id, "tenant_id": tenantB.id,
		"domain": "https://Domain-A.com/hub", "current_version": "1.2.3", "channel": "PARTNER",
	})
	if status != 201 {
		t.Fatalf("register %d %#v", status, badOwner)
	}
	created := badOwner["data"].(map[string]any)
	instanceID := created["id"].(string)
	if created["tenant_id"] != tenantA.id || created["tenant_name"] != "Customer A" {
		t.Fatalf("forged customer accepted %#v", created)
	}
	if created["license_id"] != tenantA.license || created["api_license_id"] != keyA.id {
		t.Fatalf("links %#v", created)
	}
	if created["domain"] != "domain-a.com" || created["current_version"] != "1.2.3" || created["channel"] != "PARTNER" || created["status"] != "ACTIVE" {
		t.Fatalf("identity %#v", created)
	}
	if created["last_seen_at"] != nil || created["client_id"] == "" {
		t.Fatalf("seen/client %#v", created)
	}
	assertNoSecret(t, badOwner, keyA.secret)

	status, dup := do(t, env, http.MethodPost, "/api/v1/control/instances", "", map[string]any{
		"license_id": tenantA.license, "api_license_id": keyA.id,
		"domain": "other-a.com", "current_version": "1.2.3", "channel": "PARTNER",
	})
	if status != 409 || dup["error"].(map[string]any)["message"] != "instance already registered" {
		t.Fatalf("duplicate %d %#v", status, dup)
	}
	again := doMust(t, env, http.MethodGet, "/api/v1/control/instances/"+instanceID)
	if again["data"].(map[string]any)["id"] != instanceID || again["data"].(map[string]any)["domain"] != "domain-a.com" {
		t.Fatalf("id changed %#v", again)
	}

	status, crossed := do(t, env, http.MethodPost, "/api/v1/control/instances", "", map[string]any{
		"license_id": tenantB.license, "api_license_id": keyA.id,
		"domain": "nope.example", "current_version": "1.2.3", "channel": "PARTNER",
	})
	if status != 403 || crossed["error"].(map[string]any)["message"] != "license does not match api license" {
		t.Fatalf("cross %d %#v", status, crossed)
	}
	if strings.Contains(fmt.Sprint(crossed), tenantA.id) || strings.Contains(fmt.Sprint(crossed), tenantB.name) {
		t.Fatalf("leaked customer %#v", crossed)
	}

	status, clash := do(t, env, http.MethodPost, "/api/v1/control/instances", "", map[string]any{
		"license_id": tenantA.license, "api_license_id": keyA2.id,
		"domain": "domain-a.com", "current_version": "1.2.4", "channel": "DEMO",
	})
	if status != 409 || clash["error"].(map[string]any)["message"] != "domain already registered" {
		t.Fatalf("domain %d %#v", status, clash)
	}

	status, moved := do(t, env, http.MethodPut, "/api/v1/control/instances/"+instanceID, "", map[string]any{
		"domain": "https://domain-a.net/app", "channel": "UAT",
	})
	if status != 200 {
		t.Fatalf("place %d %#v", status, moved)
	}
	placed := moved["data"].(map[string]any)
	if placed["id"] != instanceID || placed["domain"] != "domain-a.net" || placed["channel"] != "UAT" || placed["current_version"] != "1.2.3" {
		t.Fatalf("place result %#v", placed)
	}

	status, versioned := do(t, env, http.MethodPut, "/api/v1/control/instances/"+instanceID+"/version", "", map[string]any{
		"current_version": "1.3.0",
	})
	if status != 200 {
		t.Fatalf("version %d %#v", status, versioned)
	}
	if versioned["data"].(map[string]any)["id"] != instanceID || versioned["data"].(map[string]any)["current_version"] != "1.3.0" || versioned["data"].(map[string]any)["channel"] != "UAT" {
		t.Fatalf("version changed channel %#v", versioned["data"])
	}

	status, beat := do(t, env, http.MethodPost, "/api/v1/control/instances/"+instanceID+"/heartbeat", "", nil)
	if status != 200 || beat["data"].(map[string]any)["last_seen_at"] == nil {
		t.Fatalf("heartbeat %d %#v", status, beat)
	}
	assertNoSecret(t, beat, keyA.secret)

	status, suspended := do(t, env, http.MethodPost, "/api/v1/control/instances/"+instanceID+"/suspend", "", nil)
	if status != 200 || suspended["data"].(map[string]any)["status"] != "SUSPENDED" {
		t.Fatalf("suspend %d %#v", status, suspended)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/instances/"+instanceID+"/heartbeat", "", nil)
	if status != 409 {
		t.Fatalf("suspended heartbeat %d", status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/instances/"+instanceID+"/suspend", "", nil)
	if status != 409 {
		t.Fatalf("suspend again %d", status)
	}
	status, revoked := do(t, env, http.MethodPost, "/api/v1/control/instances/"+instanceID+"/revoke", "", nil)
	if status != 200 || revoked["data"].(map[string]any)["status"] != "REVOKED" {
		t.Fatalf("revoke %d %#v", status, revoked)
	}
	status, back := do(t, env, http.MethodPost, "/api/v1/control/instances/"+instanceID+"/suspend", "", nil)
	if status != 409 {
		t.Fatalf("revoke then suspend %d %#v", status, back)
	}
	status, _ = do(t, env, http.MethodPut, "/api/v1/control/instances/"+instanceID, "", map[string]any{"domain": "gone.example"})
	if status != 409 {
		t.Fatalf("place revoked %d", status)
	}

	listed := doMust(t, env, http.MethodGet, "/api/v1/control/instances")
	assertNoSecret(t, listed, keyA.secret)
	assertNoSecret(t, listed, keyB.secret)
	seenRow := false
	for _, item := range listed["data"].([]any) {
		row := item.(map[string]any)
		if row["id"] == instanceID {
			seenRow = true
			if _, ok := row["secret"]; ok {
				t.Fatal("secret field")
			}
		}
	}
	if !seenRow {
		t.Fatal("list missing instance")
	}

	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": supportEmail, "password": pass})
	if status != 200 {
		t.Fatal(status)
	}
	status, _ = do(t, env, http.MethodGet, "/api/v1/control/instances/"+instanceID, "", nil)
	if status != 200 {
		t.Fatalf("support read %d", status)
	}
	status, denied := do(t, env, http.MethodPost, "/api/v1/control/instances/"+instanceID+"/revoke", "", nil)
	if status != 403 {
		t.Fatalf("support write %d %#v", status, denied)
	}

	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": tenantA.email, "password": "tenant-owner-1"})
	if status != 200 {
		t.Fatal(status)
	}
	status, _ = do(t, env, http.MethodGet, "/api/v1/control/instances", "", nil)
	if status != 403 {
		t.Fatalf("tenant control %d", status)
	}

	tokenB := keyB.bearer()
	status, foreign := doBearer(t, env, http.MethodPost, "/api/v1/open/instance/register", tokenB, map[string]any{
		"license_id": tenantA.license, "tenant_id": tenantA.id, "api_license_id": keyA.id,
		"domain": "stolen.example", "current_version": "1.2.3",
	})
	if status != 403 {
		t.Fatalf("install cross %d %#v", status, foreign)
	}
	status, channelDenied := doBearer(t, env, http.MethodPost, "/api/v1/open/instance/register", tokenB, map[string]any{
		"license_id": tenantB.license, "domain": "domain-b.com", "current_version": "1.3.0", "channel": "INTERNAL",
	})
	if status != 400 {
		t.Fatalf("install channel %d %#v", status, channelDenied)
	}
	status, installed := doBearer(t, env, http.MethodPost, "/api/v1/open/instance/register", tokenB, map[string]any{
		"license_id": tenantB.license, "tenant_id": tenantA.id, "domain": "https://Domain-B.com/x", "version": "1.3.0",
	})
	if status != 201 {
		t.Fatalf("install %d %#v", status, installed)
	}
	bRow := installed["data"].(map[string]any)
	bID := bRow["id"].(string)
	if bRow["tenant_id"] != tenantB.id || bRow["api_license_id"] != keyB.id || bRow["channel"] != "PARTNER" || bRow["domain"] != "domain-b.com" || bRow["current_version"] != "1.3.0" {
		t.Fatalf("install row %#v", bRow)
	}
	assertNoSecret(t, installed, keyB.secret)
	status, dupB := doBearer(t, env, http.MethodPost, "/api/v1/open/instance/register", tokenB, map[string]any{
		"license_id": tenantB.license, "domain": "domain-b.net", "current_version": "1.3.0",
	})
	if status != 409 {
		t.Fatalf("install duplicate %d %#v", status, dupB)
	}

	status, beatB := doBearer(t, env, http.MethodPost, "/api/v1/open/instance/heartbeat", tokenB, nil)
	if status != 200 || beatB["data"].(map[string]any)["id"] != bID || beatB["data"].(map[string]any)["last_seen_at"] == nil {
		t.Fatalf("install heartbeat %d %#v", status, beatB)
	}
	status, verB := doBearer(t, env, http.MethodPut, "/api/v1/open/instance/version", tokenB, map[string]any{"current_version": "1.3.1"})
	if status != 200 || verB["data"].(map[string]any)["current_version"] != "1.3.1" || verB["data"].(map[string]any)["channel"] != "PARTNER" || verB["data"].(map[string]any)["id"] != bID {
		t.Fatalf("install version %#v", verB)
	}
	status, _ = doBearer(t, env, http.MethodPost, "/api/v1/open/instance/heartbeat", keyA.bearer(), nil)
	if status != 409 {
		t.Fatalf("revoked install heartbeat %d", status)
	}

	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	status, _ = do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	if status != 200 {
		t.Fatal(status)
	}
	status, _ = do(t, env, http.MethodPost, "/api/v1/control/instances/"+bID+"/suspend", "", nil)
	if status != 200 {
		t.Fatalf("suspend b %d", status)
	}
	status, _ = doBearer(t, env, http.MethodPost, "/api/v1/open/instance/heartbeat", tokenB, nil)
	if status != 409 {
		t.Fatalf("suspended install heartbeat %d", status)
	}
	status, _ = doBearer(t, env, http.MethodPut, "/api/v1/open/instance/version", tokenB, map[string]any{"current_version": "9.9.9"})
	if status != 409 {
		t.Fatalf("suspended install version %d", status)
	}

	status, audit := do(t, env, http.MethodGet, "/api/v1/control/audit", "", nil)
	if status != 200 {
		t.Fatal(status)
	}
	seen := map[string]bool{}
	for _, item := range audit["data"].([]any) {
		row := item.(map[string]any)
		if row["target"] == instanceID || row["target"] == bID {
			seen[row["action"].(string)] = true
			if strings.Contains(fmt.Sprint(row), keyA.secret) || strings.Contains(fmt.Sprint(row), keyB.secret) || strings.Contains(fmt.Sprint(row), "sk_") {
				t.Fatalf("audit secret %#v", row)
			}
		}
	}
	for _, action := range []string{"instance.register", "instance.place", "instance.version", "instance.suspend", "instance.revoke"} {
		if !seen[action] {
			t.Fatalf("missing audit %s in %#v", action, seen)
		}
	}
	if seen["instance.heartbeat"] {
		t.Fatal("heartbeat was audited")
	}
}

type tenantFix struct {
	id, license, email, name string
}

func mustTenant(t *testing.T, env *harness.Env, slug, email, name, plan string) tenantFix {
	t.Helper()
	status, created := do(t, env, http.MethodPost, "/api/v1/control/tenants", "", map[string]any{
		"name": name, "slug": slug, "owner_email": email, "owner_password": "tenant-owner-1",
		"owner_name": name, "plan_code": plan, "license_status": "ACTIVE",
	})
	if status != 201 {
		t.Fatalf("tenant %d %#v", status, created)
	}
	data := created["data"].(map[string]any)
	license := data["license_id"].(string)
	if license == "" || license == "00000000-0000-0000-0000-000000000000" {
		t.Fatalf("license %#v", data)
	}
	return tenantFix{id: data["id"].(string), license: license, email: email, name: name}
}

type issuedKey struct {
	id, clientID, secret string
}

func (k issuedKey) bearer() string {
	return "Bearer " + k.clientID + "." + k.secret
}

func mustAPILicense(t *testing.T, env *harness.Env, tenantID, name string) issuedKey {
	t.Helper()
	status, issued := do(t, env, http.MethodPost, "/api/v1/control/api-licenses", "", map[string]any{
		"tenant_id": tenantID, "name": name, "scopes": []string{"api.ping"}, "modules": []string{"api"},
		"rate_limit_per_minute": 30, "quota_per_day": 1000,
	})
	if status != 201 {
		t.Fatalf("api license %d %#v", status, issued)
	}
	data := issued["data"].(map[string]any)
	key := issuedKey{id: data["id"].(string), clientID: data["client_id"].(string), secret: data["secret"].(string)}
	if !strings.HasPrefix(key.secret, "sk_") || !strings.HasPrefix(key.clientID, "ak_") {
		t.Fatalf("credentials %#v", data)
	}
	return key
}

func doBearer(t *testing.T, e *harness.Env, method, path, auth string, body any) (int, map[string]any) {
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

func assertNoSecret(t *testing.T, payload map[string]any, secret string) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if strings.Contains(text, secret) || strings.Contains(text, "secret_hash") || strings.Contains(text, "sk_") {
		t.Fatalf("secret leaked %s", text)
	}
}
