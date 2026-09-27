package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/3rdvn/affiliate-saas/backend/internal/signing"
)

func TestApplySuccessRollbackAndPreserve(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := signing.Load("env", "k", base64.StdEncoding.EncodeToString(priv), "")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "VERSION"), "1.2.3\n")
	writeFile(t, filepath.Join(root, "app", "marker"), "old")
	writeFile(t, filepath.Join(root, "data", "customers.txt"), "keep-me")
	writeFile(t, filepath.Join(root, "config", "api-license"), "ak_test.sk_secret")
	writeFile(t, filepath.Join(root, "data", "schema-version"), "2")

	ok := pack(t, map[string]string{"hub/VERSION": "1.3.0\n", "hub/app/marker": "new", "hub/SCHEMA": "2"})
	out := Apply(root, ok, input(signer, pub, ok, "1.3.0"))
	if out.Result != Succeeded || out.Failure != "" {
		t.Fatalf("%#v", out)
	}
	if read(t, filepath.Join(root, "VERSION")) != "1.3.0" || read(t, filepath.Join(root, "app", "marker")) != "new" {
		t.Fatal("install did not apply")
	}
	if read(t, filepath.Join(root, "data", "customers.txt")) != "keep-me" || read(t, filepath.Join(root, "config", "api-license")) != "ak_test.sk_secret" {
		t.Fatal("customer data changed")
	}

	bad := pack(t, map[string]string{"hub/VERSION": "1.4.0\n", "hub/app/marker": "bad", "hub/app/FAIL_HEALTH": "x", "hub/SCHEMA": "2"})
	rolled := Apply(root, bad, input(signer, pub, bad, "1.4.0"))
	if rolled.Result != RolledBack || rolled.Rollback != "succeeded" || rolled.Failure != "health_failed" {
		t.Fatalf("%#v", rolled)
	}
	if read(t, filepath.Join(root, "VERSION")) != "1.3.0" || read(t, filepath.Join(root, "app", "marker")) != "new" {
		t.Fatal("rollback did not restore")
	}
	if _, err := os.Stat(filepath.Join(root, "app", "FAIL_HEALTH")); !os.IsNotExist(err) {
		t.Fatal("failed release left in place")
	}
	if read(t, filepath.Join(root, "data", "customers.txt")) != "keep-me" {
		t.Fatal("rollback touched data")
	}
}

func TestApplyHealthCommandRestartsAfterRollback(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := signing.Load("env", "k", base64.StdEncoding.EncodeToString(priv), "")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "VERSION"), "1.0.0\n")
	writeFile(t, filepath.Join(root, "app", "marker"), "old")
	logPath := filepath.Join(root, "health.log")
	cmd := `printf 'start\n' >> "$HUB_INSTALL_ROOT/health.log"; if [ -f "$HUB_INSTALL_ROOT/app/FAIL_HEALTH" ]; then printf 'bad\n' >> "$HUB_INSTALL_ROOT/health.log"; exit 1; fi; printf 'ok\n' >> "$HUB_INSTALL_ROOT/health.log"`
	ok := pack(t, map[string]string{"hub/VERSION": "1.0.1\n", "hub/app/marker": "new"})
	in := input(signer, pub, ok, "1.0.1")
	in.HealthCommand = cmd
	if got := Apply(root, ok, in); got.Result != Succeeded {
		t.Fatalf("%#v", got)
	}
	bad := pack(t, map[string]string{"hub/VERSION": "1.0.2\n", "hub/app/marker": "bad", "hub/app/FAIL_HEALTH": "x"})
	in = input(signer, pub, bad, "1.0.2")
	in.HealthCommand = cmd
	got := Apply(root, bad, in)
	if got.Result != RolledBack || got.Failure != "health_failed" {
		t.Fatalf("%#v", got)
	}
	if read(t, filepath.Join(root, "VERSION")) != "1.0.1" || read(t, filepath.Join(root, "app", "marker")) != "new" {
		t.Fatal("process health rollback did not restore")
	}
	body := read(t, logPath)
	if !strings.Contains(body, "bad") || !strings.Contains(body, "ok") {
		t.Fatalf("health log %s", body)
	}
}

func TestRecoverInterruptedInstall(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "VERSION"), "1.0.2\n")
	writeFile(t, filepath.Join(root, "app", "marker"), "partial")
	writeFile(t, filepath.Join(root, "data", "customers.txt"), "keep-me")
	writeFile(t, filepath.Join(root, "backup", "1.0.1", "VERSION"), "1.0.1\n")
	writeFile(t, filepath.Join(root, "backup", "1.0.1", "app", "marker"), "good")
	writeFile(t, filepath.Join(root, ".updating"), "1\n")
	recoverInterrupted(root)
	if read(t, filepath.Join(root, "VERSION")) != "1.0.1" || read(t, filepath.Join(root, "app", "marker")) != "good" {
		t.Fatal("interrupted install was not restored")
	}
	if read(t, filepath.Join(root, "data", "customers.txt")) != "keep-me" {
		t.Fatal("recovery touched customer data")
	}
	if _, err := os.Stat(filepath.Join(root, ".updating")); !os.IsNotExist(err) {
		t.Fatal("marker left behind")
	}
}

func TestApplyRefusesUnsafeChanges(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := signing.Load("env", "k", base64.StdEncoding.EncodeToString(priv), "")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "VERSION"), "1.0.0\n")
	writeFile(t, filepath.Join(root, "app", "marker"), "old")
	writeFile(t, filepath.Join(root, "data", "schema-version"), "2")
	raw := pack(t, map[string]string{"hub/VERSION": "1.1.0\n", "hub/app/marker": "new", "hub/SCHEMA": "2"})
	in := input(signer, pub, raw, "1.1.0")
	in.ExpectedChecksum = stringsRepeat('a', 64)
	if got := Apply(root, raw, in); got.Failure != "checksum_mismatch" || read(t, filepath.Join(root, "app", "marker")) != "old" {
		t.Fatalf("%#v", got)
	}
	in = input(signer, pub, raw, "1.1.0")
	in.Signature = []byte("nope")
	if got := Apply(root, raw, in); got.Failure != "signature_invalid" || read(t, filepath.Join(root, "VERSION")) != "1.0.0" {
		t.Fatalf("%#v", got)
	}
	down := pack(t, map[string]string{"hub/VERSION": "1.1.0\n", "hub/app/marker": "new", "hub/SCHEMA": "1"})
	if got := Apply(root, down, input(signer, pub, down, "1.1.0")); got.Failure != "schema_downgrade" || read(t, filepath.Join(root, "app", "marker")) != "old" {
		t.Fatalf("%#v", got)
	}
	up := pack(t, map[string]string{"hub/VERSION": "1.1.0\n", "hub/app/marker": "new", "hub/SCHEMA": "3"})
	if got := Apply(root, up, input(signer, pub, up, "1.1.0")); got.Failure != "migration_required" || read(t, filepath.Join(root, "app", "marker")) != "old" {
		t.Fatalf("%#v", got)
	}
	if _, err := os.Stat(filepath.Join(root, "backup")); !os.IsNotExist(err) {
		t.Fatal("blocked update created a backup")
	}
}

func input(signer *signing.Signer, pub ed25519.PublicKey, raw []byte, version string) Input {
	sum := sha256.Sum256(raw)
	return Input{
		ExpectedVersion: version, ExpectedChecksum: hex.EncodeToString(sum[:]), Signature: signer.Sign(raw),
		PublicKey: pub, KeyID: "k", SignatureKeyID: "k",
	}
}

func pack(t *testing.T, files map[string]string) []byte {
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

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(bytes.TrimSpace(b))
}

func stringsRepeat(c byte, n int) string {
	return string(bytes.Repeat([]byte{c}, n))
}
