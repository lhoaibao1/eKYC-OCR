package integration

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/server"
	"github.com/3rdvn/affiliate-saas/tests/harness"
	"github.com/google/uuid"
)

func TestUpdatePolicy(t *testing.T) {
	env := harness.Boot(t)
	ctx := context.Background()
	pass := "platform-pass-1"
	n := time.Now().UnixNano()
	email := fmt.Sprintf("pol-owner-%d@example.test", n)
	id, err := server.CreateActiveUser(ctx, env.Pool, email, pass, "Policy Owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(ctx, env.Pool, id, "owner"); err != nil {
		t.Fatal(err)
	}
	supportEmail := fmt.Sprintf("pol-support-%d@example.test", n)
	supportID, err := server.CreateActiveUser(ctx, env.Pool, supportEmail, pass, "Policy Support")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(ctx, env.Pool, supportID, "support"); err != nil {
		t.Fatal(err)
	}
	if status, _ := do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass}); status != 200 {
		t.Fatal(status)
	}

	narrow := fmt.Sprintf("pn%d", n)
	wide := fmt.Sprintf("pw%d", n)
	if status, body := do(t, env, http.MethodPost, "/api/v1/control/plans", "", map[string]any{
		"code": narrow, "name": "Narrow", "modules": []string{"dashboard"},
	}); status != 201 {
		t.Fatalf("narrow plan %d %#v", status, body)
	}
	if status, body := do(t, env, http.MethodPost, "/api/v1/control/plans", "", map[string]any{
		"code": wide, "name": "Wide", "modules": []string{"dashboard", "campaigns", "conversions", "fraud"},
	}); status != 201 {
		t.Fatalf("wide plan %d %#v", status, body)
	}
	tenantA := mustTenant(t, env, fmt.Sprintf("pa%d", n), fmt.Sprintf("pa-%d@example.test", n), "Customer A", narrow)
	tenantB := mustTenant(t, env, fmt.Sprintf("pb%d", n), fmt.Sprintf("pb-%d@example.test", n), "Customer B", wide)
	keyA := mustAPILicense(t, env, tenantA.id, "policy-a")
	keyUAT := mustAPILicense(t, env, tenantA.id, "policy-uat")
	keyB := mustAPILicense(t, env, tenantB.id, "policy-b")

	base := fmt.Sprintf("%d.0", n)
	partner10 := base + ".10"
	partner11 := base + ".11"
	internalRC := fmt.Sprintf("%d.0.0-rc.1", n+1)
	uatRC := fmt.Sprintf("%d.0.0-rc.2", n+1)
	publishRelease(t, env, base+".8", "PARTNER", "note-partner-old", nil)
	publishRelease(t, env, partner10, "PARTNER", "note-partner-10", nil)
	publishRelease(t, env, partner11, "PARTNER", "note-partner-11", []string{"fraud"})
	retired := publishRelease(t, env, base+".12", "PARTNER", "note-partner-12", nil)
	if status, body := do(t, env, http.MethodPost, "/api/v1/control/releases/"+retired+"/retire", "", nil); status != 200 {
		t.Fatalf("retire %d %#v", status, body)
	}
	publishRelease(t, env, internalRC, "INTERNAL", "note-internal-rc", nil)
	publishRelease(t, env, uatRC, "UAT", "note-uat-rc", nil)
	publishRelease(t, env, base+".20", "UAT", "note-uat-20", nil)

	current := base + ".9"
	instA := registerPolicyInstance(t, env, tenantA.license, keyA.id, fmt.Sprintf("a-%d.example.test", n), current, "PARTNER")
	instUAT := registerPolicyInstance(t, env, tenantA.license, keyUAT.id, fmt.Sprintf("u-%d.example.test", n), base+".3", "UAT")
	instB := registerPolicyInstance(t, env, tenantB.license, keyB.id, fmt.Sprintf("b-%d.example.test", n), current, "PARTNER")

	first := openPolicy(t, env, keyA, tenantB.id, tenantB.license)
	second := openPolicy(t, env, keyA, "", "")
	if fmt.Sprint(first) != fmt.Sprint(second) {
		t.Fatalf("not deterministic\n%#v\n%#v", first, second)
	}
	assertOffered(t, first, partner10, "note-partner-10")
	rawA := fmt.Sprint(first)
	for _, leaked := range []string{"note-internal-rc", "note-uat-rc", "note-uat-20", "note-partner-11", "note-partner-12", internalRC, uatRC} {
		if strings.Contains(rawA, leaked) {
			t.Fatalf("partner saw %s in %s", leaked, rawA)
		}
	}
	if first["instance_id"] != instA || first["channel"] != "PARTNER" || first["current_version"] != current {
		t.Fatalf("identity %#v", first)
	}
	assertNoSecret(t, first, keyA.secret)

	control := controlPolicy(t, env, instA)
	if control["latest_allowed_version"] != first["latest_allowed_version"] || control["instance_id"] != instA {
		t.Fatalf("control %#v", control)
	}

	gotB := openPolicy(t, env, keyB, instA, tenantA.license)
	assertOffered(t, gotB, partner11, "note-partner-11")
	if gotB["instance_id"] != instB {
		t.Fatalf("cross instance %#v", gotB)
	}
	gotUAT := openPolicy(t, env, keyUAT, "", "")
	assertOffered(t, gotUAT, uatRC, "note-uat-rc")
	if gotUAT["instance_id"] != instUAT || strings.Contains(fmt.Sprint(gotUAT), "note-partner-10") || strings.Contains(fmt.Sprint(gotUAT), internalRC) {
		t.Fatalf("uat %#v", gotUAT)
	}

	if status, _ := do(t, env, http.MethodGet, "/api/v1/open/instance/update-policy", "", nil); status != 401 {
		t.Fatalf("session is not an api license: %d", status)
	}

	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	if status, _ := do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": supportEmail, "password": pass}); status != 200 {
		t.Fatal(status)
	}
	supportView := controlPolicy(t, env, instA)
	if supportView["latest_allowed_version"] != partner10 {
		t.Fatalf("support %#v", supportView)
	}
	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	if status, _ := do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass}); status != 200 {
		t.Fatal(status)
	}

	if _, err := env.Pool.Exec(ctx, "UPDATE licenses SET status = 'SUSPENDED' WHERE id = $1", uuid.MustParse(tenantA.license)); err != nil {
		t.Fatal(err)
	}
	blocked := openPolicy(t, env, keyA, "", "")
	assertDenied(t, blocked, "license_blocked")
	if _, err := env.Pool.Exec(ctx, "UPDATE licenses SET status = 'ACTIVE' WHERE id = $1", uuid.MustParse(tenantA.license)); err != nil {
		t.Fatal(err)
	}
	restored := openPolicy(t, env, keyA, "", "")
	assertOffered(t, restored, partner10, "note-partner-10")

	if status, body := do(t, env, http.MethodPut, "/api/v1/control/instances/"+instA+"/version", "", map[string]any{"current_version": partner10}); status != 200 {
		t.Fatalf("version %d %#v", status, body)
	}
	none := openPolicy(t, env, keyA, "", "")
	assertNone(t, none)
	if strings.Contains(fmt.Sprint(none), "note-partner-11") || none["current_version"] != partner10 {
		t.Fatalf("current %#v", none)
	}

	if status, body := do(t, env, http.MethodPost, "/api/v1/control/instances/"+instA+"/suspend", "", nil); status != 200 {
		t.Fatalf("suspend %d %#v", status, body)
	}
	suspended := openPolicy(t, env, keyA, "", "")
	assertDenied(t, suspended, "instance_suspended")
	if strings.Contains(fmt.Sprint(suspended), "note-partner") {
		t.Fatalf("suspended offered a release %#v", suspended)
	}
	if status, body := do(t, env, http.MethodPost, "/api/v1/control/instances/"+instA+"/revoke", "", nil); status != 200 {
		t.Fatalf("revoke %d %#v", status, body)
	}
	revoked := openPolicy(t, env, keyA, "", "")
	assertDenied(t, revoked, "instance_revoked")

	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	if status, _ := do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": tenantA.email, "password": "tenant-owner-1"}); status != 200 {
		t.Fatal(status)
	}
	if status, body := do(t, env, http.MethodGet, "/api/v1/control/instances/"+instA+"/update-policy", "", nil); status != 403 {
		t.Fatalf("tenant control %d %#v", status, body)
	}
	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	if status, _ := do(t, env, http.MethodGet, "/api/v1/control/instances/"+instA+"/update-policy", "", nil); status != 401 {
		t.Fatalf("anonymous control %d", status)
	}
	if status, _ := doBearer(t, env, http.MethodGet, "/api/v1/open/instance/update-policy", "", nil); status != 401 {
		t.Fatalf("anonymous open %d", status)
	}
}

func publishRelease(t *testing.T, env *harness.Env, version, channel, notes string, modules []string) string {
	t.Helper()
	if modules == nil {
		modules = []string{}
	}
	status, created := do(t, env, http.MethodPost, "/api/v1/control/releases", "", map[string]any{
		"version": version, "channel": channel, "release_notes": notes, "compatibility": "", "required_modules": modules,
	})
	if status != 201 {
		t.Fatalf("release %s %s %d %#v", version, channel, status, created)
	}
	id := created["data"].(map[string]any)["id"].(string)
	for _, step := range []string{"candidate", "approve", "publish"} {
		status, moved := do(t, env, http.MethodPost, "/api/v1/control/releases/"+id+"/"+step, "", nil)
		if status != 200 {
			t.Fatalf("%s %s %d %#v", version, step, status, moved)
		}
	}
	return id
}

func registerPolicyInstance(t *testing.T, env *harness.Env, licenseID, apiID, domain, version, channel string) string {
	t.Helper()
	status, created := do(t, env, http.MethodPost, "/api/v1/control/instances", "", map[string]any{
		"license_id": licenseID, "api_license_id": apiID, "domain": domain,
		"current_version": version, "channel": channel, "tenant_id": "00000000-0000-0000-0000-000000000099",
	})
	if status != 201 {
		t.Fatalf("instance %d %#v", status, created)
	}
	return created["data"].(map[string]any)["id"].(string)
}

func openPolicy(t *testing.T, env *harness.Env, key issuedKey, foreignLicense, foreignTenant string) map[string]any {
	t.Helper()
	path := "/api/v1/open/instance/update-policy?channel=INTERNAL&current_version=0.0.1&customer_id=" + foreignTenant + "&tenant_id=" + foreignTenant + "&license_id=" + foreignLicense
	status, body := doBearer(t, env, http.MethodGet, path, key.bearer(), nil)
	if status != 200 {
		t.Fatalf("policy %d %#v", status, body)
	}
	data := body["data"].(map[string]any)
	assertNoSecret(t, data, key.secret)
	return data
}

func controlPolicy(t *testing.T, env *harness.Env, id string) map[string]any {
	t.Helper()
	status, body := do(t, env, http.MethodGet, "/api/v1/control/instances/"+id+"/update-policy", "", nil)
	if status != 200 {
		t.Fatalf("control policy %d %#v", status, body)
	}
	return body["data"].(map[string]any)
}

func assertOffered(t *testing.T, data map[string]any, version, notes string) {
	t.Helper()
	if data["update_available"] != true || data["latest_allowed_version"] != version {
		t.Fatalf("offer %#v", data)
	}
	rel, _ := data["release"].(map[string]any)
	if rel["version"] != version || rel["release_notes"] != notes || rel["published_at"] == nil {
		t.Fatalf("release %#v", rel)
	}
	for _, key := range []string{"url", "checksum", "signature", "artifact", "package", "download"} {
		if _, ok := rel[key]; ok {
			t.Fatalf("package field %s", key)
		}
	}
}

func assertNone(t *testing.T, data map[string]any) {
	t.Helper()
	if data["update_available"] != false {
		t.Fatalf("%#v", data)
	}
	if _, ok := data["release"]; ok {
		t.Fatalf("release present %#v", data)
	}
	if _, ok := data["latest_allowed_version"]; ok {
		t.Fatalf("version present %#v", data)
	}
	if _, ok := data["denied"]; ok {
		t.Fatalf("denied %#v", data)
	}
}

func assertDenied(t *testing.T, data map[string]any, denied string) {
	t.Helper()
	if data["update_available"] != false || data["denied"] != denied {
		t.Fatalf("denied %#v", data)
	}
	if _, ok := data["release"]; ok {
		t.Fatalf("release present %#v", data)
	}
	if _, ok := data["latest_allowed_version"]; ok {
		t.Fatalf("version present %#v", data)
	}
}
