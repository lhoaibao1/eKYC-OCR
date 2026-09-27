package integration

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/server"
	"github.com/3rdvn/affiliate-saas/tests/harness"
	"github.com/google/uuid"
)

func TestDistributionLifecycle(t *testing.T) {
	env := harness.Boot(t)
	ctx := context.Background()
	pass := "platform-pass-1"
	n := time.Now().UnixNano()
	email := fmt.Sprintf("dist-owner-%d@example.test", n)
	ownerID, err := server.CreateActiveUser(ctx, env.Pool, email, pass, "Dist Owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(ctx, env.Pool, ownerID, "owner"); err != nil {
		t.Fatal(err)
	}
	supportEmail := fmt.Sprintf("dist-support-%d@example.test", n)
	supportID, err := server.CreateActiveUser(ctx, env.Pool, supportEmail, pass, "Dist Support")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(ctx, env.Pool, supportID, "support"); err != nil {
		t.Fatal(err)
	}
	login(t, env, email, pass)
	plan := fmt.Sprintf("dp%d", n)
	if status, body := do(t, env, http.MethodPost, "/api/v1/control/plans", "", map[string]any{
		"code": plan, "name": "Dist", "modules": []string{"dashboard", "campaigns"},
	}); status != 201 {
		t.Fatalf("plan %d %#v", status, body)
	}
	tenantA := mustTenant(t, env, fmt.Sprintf("da%d", n), fmt.Sprintf("da-%d@example.test", n), "Dist A", plan)
	tenantB := mustTenant(t, env, fmt.Sprintf("db%d", n), fmt.Sprintf("db-%d@example.test", n), "Dist B", plan)
	tenantC := mustTenant(t, env, fmt.Sprintf("dc%d", n), fmt.Sprintf("dc-%d@example.test", n), "Dist C", plan)
	keyA := mustAPILicense(t, env, tenantA.id, "dist-a")
	keyB := mustAPILicense(t, env, tenantB.id, "dist-b")
	keyC := mustAPILicense(t, env, tenantC.id, "dist-c")

	base := fmt.Sprintf("%d.0", n)
	current := base + ".1"
	allowed := base + ".2"
	fraudV := base + ".3"
	healthV := base + ".4"
	tamperV := base + ".5"
	retiredV := base + ".9"
	allowedID := publishRelease(t, env, allowed, "PARTNER", "note-ok", nil)
	fraudID := publishRelease(t, env, fraudV, "PARTNER", "note-fraud", []string{"fraud"})
	internalID := publishRelease(t, env, fmt.Sprintf("%d.0.0-rc.1", n+1), "INTERNAL", "note-internal", nil)
	retiredID := publishRelease(t, env, retiredV, "PARTNER", "note-retired", nil)
	if status, body := do(t, env, http.MethodPost, "/api/v1/control/releases/"+retiredID+"/retire", "", nil); status != 200 {
		t.Fatalf("retire %d %#v", status, body)
	}
	instA := registerPolicyInstance(t, env, tenantA.license, keyA.id, fmt.Sprintf("a-%d.example.test", n), current, "PARTNER")
	instB := registerPolicyInstance(t, env, tenantB.license, keyB.id, fmt.Sprintf("b-%d.example.test", n), current, "PARTNER")
	_ = registerPolicyInstance(t, env, tenantC.license, keyC.id, fmt.Sprintf("c-%d.example.test", n), current, "PARTNER")

	if status, body := uploadArtifact(t, env, allowedID, "3rdvn-hub.tar.gz", hubPackage(t, "9.9.9", "nope", false)); status != 400 || !strings.Contains(fmt.Sprint(body), "package version does not match") {
		t.Fatalf("version %d %#v", status, body)
	}
	if status, body := uploadArtifact(t, env, allowedID, "ok.tar.gz", unsafePackage(t)); status != 400 || !strings.Contains(fmt.Sprint(body), "archive is unsafe") {
		t.Fatalf("unsafe %d %#v", status, body)
	}
	if status, body := uploadArtifact(t, env, allowedID, "notes.txt", hubPackage(t, allowed, "new", false)); status != 400 {
		t.Fatalf("name %d %#v", status, body)
	}
	if status, body := uploadArtifact(t, env, retiredID, "3rdvn-hub.tar.gz", hubPackage(t, retiredV, "old", false)); status != 409 {
		t.Fatalf("retired %d %#v", status, body)
	}
	pkg := hubPackage(t, allowed, "new-ok", false)
	status, created := uploadArtifact(t, env, allowedID, "3rdvn-hub-"+allowed+".tar.gz", pkg)
	if status != 201 {
		t.Fatalf("upload %d %#v", status, created)
	}
	meta := created["data"].(map[string]any)
	if meta["checksum"] == "" || meta["checksum_algorithm"] != "sha256" || meta["signature_algorithm"] != "ed25519" || meta["signature_key_id"] != env.KeyID {
		t.Fatalf("meta %#v", meta)
	}
	if _, ok := meta["storage_key"]; ok {
		t.Fatal("storage key returned")
	}
	assertNoPrivate(t, created, env.PrivateKey)
	if status, again := uploadArtifact(t, env, allowedID, "3rdvn-hub.tar.gz", pkg); status != 409 {
		t.Fatalf("replace %d %#v", status, again)
	}
	if status, body := do(t, env, http.MethodGet, "/api/v1/control/releases/"+allowedID+"/artifact", "", nil); status != 200 {
		t.Fatalf("get %d %#v", status, body)
	} else if _, ok := body["data"].(map[string]any)["storage_key"]; ok {
		t.Fatal("storage key on get")
	}
	keyStatus, keyBody := do(t, env, http.MethodGet, "/api/v1/open/release-key", "", nil)
	if keyStatus != 200 {
		t.Fatalf("key %d %#v", keyStatus, keyBody)
	}
	pub := keyBody["data"].(map[string]any)
	if pub["public_key"] != env.PublicKey || pub["key_id"] != env.KeyID || strings.Contains(fmt.Sprint(keyBody), env.PrivateKey) {
		t.Fatal("release key leaked or mismatched")
	}

	freshStatus, freshBody := do(t, env, http.MethodPost, "/api/v1/control/releases", "", map[string]any{
		"version": base + ".8", "channel": "PARTNER", "release_notes": "note-fresh", "compatibility": "", "required_modules": []string{},
	})
	if freshStatus != 201 {
		t.Fatalf("draft %d %#v", freshStatus, freshBody)
	}
	freshID := freshBody["data"].(map[string]any)["id"].(string)
	login(t, env, supportEmail, pass)
	if status, body := uploadArtifact(t, env, freshID, "3rdvn-hub.tar.gz", hubPackage(t, base+".8", "x", false)); status != 403 {
		t.Fatalf("support upload %d %#v", status, body)
	}
	if status, _ := do(t, env, http.MethodGet, "/api/v1/control/releases/"+allowedID+"/artifact", "", nil); status != 200 {
		t.Fatalf("support read %d", status)
	}
	login(t, env, tenantA.email, "tenant-owner-1")
	if status, body := uploadArtifact(t, env, freshID, "3rdvn-hub.tar.gz", hubPackage(t, base+".8", "x", false)); status != 403 {
		t.Fatalf("tenant upload %d %#v", status, body)
	}
	if status, _ := do(t, env, http.MethodGet, "/api/v1/open/instance/update-download", "", nil); status != 401 {
		t.Fatalf("session download %d", status)
	}

	code, header, body := download(t, env, "/api/v1/open/instance/update-download?channel=INTERNAL&tenant_id="+tenantB.id, keyA.bearer())
	if code != 200 || header.Get("X-Hub-Version") != allowed || !bytes.Equal(body, pkg) {
		t.Fatalf("download %d %s %d", code, header.Get("X-Hub-Version"), len(body))
	}
	sum := sha256.Sum256(body)
	if header.Get("X-Checksum-Sha256") != hex.EncodeToString(sum[:]) || header.Get("X-Signature-Key-Id") != env.KeyID {
		t.Fatalf("headers %v", header)
	}
	sig, err := base64.StdEncoding.DecodeString(header.Get("X-Signature"))
	if err != nil {
		t.Fatal(err)
	}
	pubKey, err := base64.StdEncoding.DecodeString(env.PublicKey)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(pubKey), body, sig) {
		t.Fatal("signature", err)
	}
	if bytes.Contains(body, []byte(env.PrivateKey)) || strings.Contains(header.Get("X-Signature"), env.PrivateKey) {
		t.Fatal("private key in download")
	}
	code2, _, body2 := download(t, env, "/api/v1/open/instance/update-download", keyA.bearer())
	if code2 != 200 || !bytes.Equal(body2, body) {
		t.Fatal("repeat")
	}
	for _, releaseID := range []string{fraudID, internalID, retiredID, freshID} {
		code, _, raw := download(t, env, "/api/v1/open/instance/update-download?release_id="+releaseID, keyA.bearer())
		if code != 403 || bytes.Contains(raw, []byte("note-internal")) {
			t.Fatalf("bypass %s %d %s", releaseID, code, raw)
		}
	}
	code, _, raw := download(t, env, "/api/v1/open/instance/update-download?release_id="+fraudID, keyB.bearer())
	if code != 403 {
		t.Fatalf("module %d %s", code, raw)
	}
	login(t, env, email, pass)
	if status, body := do(t, env, http.MethodPost, "/api/v1/control/instances/"+instB+"/suspend", "", nil); status != 200 {
		t.Fatalf("suspend %d %#v", status, body)
	}
	code, _, raw = download(t, env, "/api/v1/open/instance/update-download", keyB.bearer())
	if code != 403 || !bytes.Contains(raw, []byte("instance_suspended")) {
		t.Fatalf("suspended %d %s", code, raw)
	}
	if status, body := do(t, env, http.MethodPost, "/api/v1/control/instances/"+instB+"/revoke", "", nil); status != 200 {
		t.Fatalf("revoke %d %#v", status, body)
	}
	code, _, raw = download(t, env, "/api/v1/open/instance/update-download", keyB.bearer())
	if code != 403 || !bytes.Contains(raw, []byte("instance_revoked")) {
		t.Fatalf("revoked %d %s", code, raw)
	}
	if _, err := env.Pool.Exec(ctx, "UPDATE licenses SET expires_at = now() - interval '1 day' WHERE id = $1", uuid.MustParse(tenantC.license)); err != nil {
		t.Fatal(err)
	}
	code, _, raw = download(t, env, "/api/v1/open/instance/update-download", keyC.bearer())
	if code != 403 || !bytes.Contains(raw, []byte("license_blocked")) {
		t.Fatalf("expired %d %s", code, raw)
	}

	writeSeed(t, env.InstallRoot, current)
	login(t, env, tenantA.email, "tenant-owner-1")
	status, view := do(t, env, http.MethodGet, "/api/v1/tenant/update", "", nil)
	if status != 200 {
		t.Fatalf("status %d %#v", status, view)
	}
	data := view["data"].(map[string]any)
	if data["state"] != "available" || data["latest_allowed_version"] != allowed || data["release_notes"] != "note-ok" || data["channel"] != "PARTNER" {
		t.Fatalf("hub %#v", data)
	}
	assertNoPrivate(t, view, env.PrivateKey)
	for _, hidden := range []string{"checksum", "signature", "storage_key"} {
		if _, ok := data[hidden]; ok {
			t.Fatalf("customer field %s", hidden)
		}
	}
	status, ran := do(t, env, http.MethodPost, "/api/v1/tenant/update", "", map[string]any{})
	if status != 200 {
		t.Fatalf("run %d %#v", status, ran)
	}
	result := ran["data"].(map[string]any)
	if result["state"] != "succeeded" || result["current_version"] != allowed {
		t.Fatalf("result %#v", result)
	}
	assertNoPrivate(t, ran, env.PrivateKey)
	if readText(t, filepath.Join(env.InstallRoot, "VERSION")) != allowed || readText(t, filepath.Join(env.InstallRoot, "app", "marker")) != "new-ok" {
		t.Fatal("files not updated")
	}
	if readText(t, filepath.Join(env.InstallRoot, "data", "customers.txt")) != "keep-me" || readText(t, filepath.Join(env.InstallRoot, "config", "api-license")) != "ak_local.sk_local" {
		t.Fatal("customer files changed")
	}

	login(t, env, email, pass)
	healthID := publishRelease(t, env, healthV, "PARTNER", "note-health", nil)
	if status, body := uploadArtifact(t, env, healthID, "3rdvn-hub.tar.gz", hubPackage(t, healthV, "bad", true)); status != 201 {
		t.Fatalf("health upload %d %#v", status, body)
	}
	login(t, env, tenantA.email, "tenant-owner-1")
	status, rolled := do(t, env, http.MethodPost, "/api/v1/tenant/update", "", map[string]any{})
	if status != 200 {
		t.Fatalf("rollback %d %#v", status, rolled)
	}
	rb := rolled["data"].(map[string]any)
	if rb["state"] != "rolled_back" || rb["rollback_result"] != "succeeded" || rb["current_version"] != allowed {
		t.Fatalf("rollback %#v", rb)
	}
	if readText(t, filepath.Join(env.InstallRoot, "VERSION")) != allowed || readText(t, filepath.Join(env.InstallRoot, "app", "marker")) != "new-ok" {
		t.Fatal("rollback did not restore")
	}
	if _, err := os.Stat(filepath.Join(env.InstallRoot, "app", "FAIL_HEALTH")); !os.IsNotExist(err) {
		t.Fatal("failed app left installed")
	}
	if readText(t, filepath.Join(env.InstallRoot, "data", "customers.txt")) != "keep-me" {
		t.Fatal("data lost")
	}

	login(t, env, email, pass)
	tamperID := publishRelease(t, env, tamperV, "PARTNER", "note-tamper", nil)
	if status, body := uploadArtifact(t, env, tamperID, "3rdvn-hub.tar.gz", hubPackage(t, tamperV, "tamper", false)); status != 201 {
		t.Fatalf("tamper upload %d %#v", status, body)
	}
	var storageKey string
	if err := env.Pool.QueryRow(ctx, "SELECT storage_key FROM hub_artifacts WHERE release_id = $1", uuid.MustParse(tamperID)).Scan(&storageKey); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.ArtifactDir, storageKey), []byte("tampered-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, _, raw = download(t, env, "/api/v1/open/instance/update-download", keyA.bearer())
	if code != 409 || !bytes.Contains(raw, []byte("checksum mismatch")) {
		t.Fatalf("tamper download %d %s", code, raw)
	}
	login(t, env, tenantA.email, "tenant-owner-1")
	status, blocked := do(t, env, http.MethodPost, "/api/v1/tenant/update", "", map[string]any{})
	if status != 409 || !strings.Contains(fmt.Sprint(blocked), "checksum mismatch") {
		t.Fatalf("tamper update %d %#v", status, blocked)
	}
	if readText(t, filepath.Join(env.InstallRoot, "VERSION")) != allowed {
		t.Fatal("tamper changed version")
	}

	login(t, env, email, pass)
	status, hist := do(t, env, http.MethodGet, "/api/v1/control/instances/"+instA+"/updates", "", nil)
	if status != 200 {
		t.Fatalf("history %d %#v", status, hist)
	}
	rows, _ := hist["data"].([]any)
	seen := map[string]bool{}
	for _, item := range rows {
		row := item.(map[string]any)
		seen[fmt.Sprint(row["result"])] = true
		if strings.Contains(fmt.Sprint(row), env.PrivateKey) || strings.Contains(fmt.Sprint(row), "sk_") {
			t.Fatalf("history secret %#v", row)
		}
	}
	if !seen["succeeded"] || !seen["rolled_back"] {
		t.Fatalf("history %#v", hist["data"])
	}
	login(t, env, tenantA.email, "tenant-owner-1")
	if status, _ := do(t, env, http.MethodGet, "/api/v1/control/instances/"+instA+"/updates", "", nil); status != 403 {
		t.Fatalf("tenant history %d", status)
	}
}

func login(t *testing.T, env *harness.Env, email, pass string) {
	t.Helper()
	do(t, env, http.MethodPost, "/api/v1/auth/logout", "", nil)
	status, body := do(t, env, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"email": email, "password": pass})
	if status != 200 {
		t.Fatalf("login %s %d %#v", email, status, body)
	}
}

func uploadArtifact(t *testing.T, env *harness.Env, releaseID, filename string, raw []byte) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, env.Base+"/api/v1/control/releases/"+releaseID+"/artifact", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	res, err := env.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	payload := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&payload)
	return res.StatusCode, payload
}

func download(t *testing.T, env *harness.Env, path, auth string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, env.Base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := env.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header.Clone(), body
}

func hubPackage(t *testing.T, version, marker string, fail bool) []byte {
	t.Helper()
	files := map[string]string{
		"hub/VERSION":    version + "\n",
		"hub/app/marker": marker,
	}
	if fail {
		files["hub/app/FAIL_HEALTH"] = "x"
	}
	return tarGz(t, files)
}

func unsafePackage(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	hdr := &tar.Header{Name: "../evil", Mode: 0o600, Size: 1, Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(hdr); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, body := range files {
		hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeSeed(t *testing.T, root, version string) {
	t.Helper()
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(root, "VERSION"), version+"\n")
	put(filepath.Join(root, "app", "marker"), "old")
	put(filepath.Join(root, "data", "customers.txt"), "keep-me")
	put(filepath.Join(root, "config", "api-license"), "ak_local.sk_local")
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(b))
}

func assertNoPrivate(t *testing.T, payload map[string]any, private string) {
	t.Helper()
	raw := fmt.Sprint(payload)
	if strings.Contains(raw, private) || strings.Contains(raw, "storage_key") {
		t.Fatalf("leaked %s", raw)
	}
}
