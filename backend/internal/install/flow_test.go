package install_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/internal/install"
	"github.com/3rdvn/affiliate-saas/backend/server"
	"github.com/3rdvn/affiliate-saas/tests/harness"
)

func TestInstallerRegistersAndRefuses(t *testing.T) {
	env := harness.Boot(t)
	n := time.Now().UnixNano()
	email := fmt.Sprintf("ins-owner-%d@example.test", n)
	ownerID, err := server.CreateActiveUser(context.Background(), env.Pool, email, "platform-pass-1", "Install Owner")
	if err != nil {
		t.Fatal(err)
	}
	if err := server.GrantPlatform(context.Background(), env.Pool, ownerID, "owner"); err != nil {
		t.Fatal(err)
	}
	login(t, env, email, "platform-pass-1")
	plan := fmt.Sprintf("ip%d", n)
	if status, body := do(t, env, http.MethodPost, "/api/v1/control/plans", map[string]any{
		"code": plan, "name": "Install", "modules": []string{"dashboard"},
	}); status != 201 {
		t.Fatalf("plan %d %#v", status, body)
	}
	status, created := do(t, env, http.MethodPost, "/api/v1/control/tenants", map[string]any{
		"name": "Install Co", "slug": fmt.Sprintf("ins%d", n), "owner_email": fmt.Sprintf("ins-%d@example.test", n),
		"owner_password": "tenant-owner-1", "owner_name": "Install Co", "plan_code": plan, "license_status": "ACTIVE",
	})
	if status != 201 {
		t.Fatalf("tenant %d %#v", status, created)
	}
	tenant := created["data"].(map[string]any)
	licenseID := tenant["license_id"].(string)
	status, issued := do(t, env, http.MethodPost, "/api/v1/control/api-licenses", map[string]any{
		"tenant_id": tenant["id"], "name": "install", "scopes": []string{"api.ping"}, "modules": []string{"api"},
		"rate_limit_per_minute": 30, "quota_per_day": 1000,
	})
	if status != 201 {
		t.Fatalf("api %d %#v", status, issued)
	}
	key := issued["data"].(map[string]any)
	token := key["client_id"].(string) + "." + key["secret"].(string)
	root := t.TempDir()
	domain := fmt.Sprintf("fresh-%d.example.test", n)
	if err := runInstall(root, env.Base, os.Getenv("TEST_DATABASE_URL"), "127.0.0.1:0", licenseID, token, domain, "PARTNER"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(root, "config", "api-license"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v %v", info, err)
	}
	stored, err := os.ReadFile(filepath.Join(root, "config", "api-license"))
	if err != nil || string(stored) != token {
		t.Fatal("token not stored")
	}
	if treeContains(t, root, env.PrivateKey) {
		t.Fatal("installer wrote the signing key")
	}
	var got string
	if err := env.Pool.QueryRow(context.Background(), "SELECT current_version FROM hub_instances WHERE domain = $1", domain).Scan(&got); err != nil || got != "1.0.0" {
		t.Fatalf("registered %s %v", got, err)
	}
	if err := runInstall(root, env.Base, os.Getenv("TEST_DATABASE_URL"), "127.0.0.1:0", licenseID, token, domain, "PARTNER"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("overwrite %v", err)
	}

	badRoot := t.TempDir()
	err = runInstall(badRoot, env.Base, os.Getenv("TEST_DATABASE_URL"), "127.0.0.1:0", licenseID, "ak_nope.sk_nope", fmt.Sprintf("bad-%d.example.test", n), "PARTNER")
	if err == nil {
		t.Fatal("bad token installed")
	}
	if _, statErr := os.Stat(badRoot); !os.IsNotExist(statErr) {
		t.Fatal("failed install left files")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	portRoot := t.TempDir()
	err = runInstall(portRoot, env.Base, os.Getenv("TEST_DATABASE_URL"), ln.Addr().String(), licenseID, token, fmt.Sprintf("port-%d.example.test", n), "PARTNER")
	if err == nil || !strings.Contains(err.Error(), "port conflict") {
		t.Fatalf("port %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(portRoot, "VERSION")); !os.IsNotExist(statErr) {
		t.Fatal("port conflict wrote an install")
	}
}

func login(t *testing.T, env *harness.Env, email, pass string) {
	t.Helper()
	do(t, env, http.MethodPost, "/api/v1/auth/logout", nil)
	status, body := do(t, env, http.MethodPost, "/api/v1/auth/login", map[string]string{"email": email, "password": pass})
	if status != 200 {
		t.Fatalf("login %s %d %#v", email, status, body)
	}
}

func do(t *testing.T, env *harness.Env, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var buf io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		buf = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, env.Base+path, buf)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := env.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	payload := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&payload)
	return res.StatusCode, payload
}

func runInstall(root, control, database, addr, license, token, domain, channel string) error {
	return install.Run(install.Options{
		Root: root, DatabaseURL: database, ListenAddr: addr, ControlURL: control,
		LicenseID: license, APIToken: token, Domain: domain, Version: "1.0.0", Channel: channel,
	})
}

func treeContains(t *testing.T, root, needle string) bool {
	t.Helper()
	found := false
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		b, readErr := os.ReadFile(path)
		if readErr == nil && strings.Contains(string(b), needle) {
			found = true
		}
		return nil
	})
	return found
}
