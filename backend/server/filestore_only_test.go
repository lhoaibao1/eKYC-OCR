package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/3rdvn/affiliate-saas/backend/internal/platform/config"
	"github.com/google/uuid"
)

// files-mode "only" (owner, 2026-11-14): no local copy; lookups, backup and export work from RustFS.
func TestFileStoreOnly(t *testing.T) {
	tmp := t.TempDir()
	s := &Server{cfg: config.Config{ArtifactDir: filepath.Join(tmp, "artifacts")}}
	fake := &fakeS3{objs: map[string][]byte{}}
	ts := httptest.NewServer(fake)
	defer ts.Close()
	storeOnce.Do(func() {})
	storeC, storeRead, storeOnly = &s3Client{endpoint: ts.URL, region: "us-east-1", access: "k", secret: "s", http: ts.Client()}, true, false
	defer func() { storeC, storeRead, storeOnly = nil, false, false }()
	ctx := context.Background()

	// Before the switch: a contract written with the local copy.
	if err := s.putFile(ctx, areaContracts, "c.pdf", []byte("%PDF contract"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(s.contractDir(), "only-local.pdf"), []byte("not uploaded"), 0o600)
	if _, err := s.DropLocalFiles(ctx); err == nil {
		t.Fatal("drop must refuse unless files-mode is only")
	}
	storeOnly = true
	reps, err := s.DropLocalFiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reps {
		if r.Area == "contracts" && (r.Removed != 1 || len(r.Kept) != 1 || r.Kept[0] != "only-local.pdf") {
			t.Fatalf("drop %+v", r)
		}
	}
	if _, err := os.Stat(filepath.Join(s.contractDir(), "c.pdf")); !os.IsNotExist(err) {
		t.Fatal("verified local copy not removed")
	}
	if got, _, err := s.getFile(ctx, areaContracts, "c.pdf"); err != nil || string(got) != "%PDF contract" {
		t.Fatalf("read after drop: %q %v", got, err)
	}

	// New writes go to RustFS only; avatars are found without a local file.
	user := uuid.New()
	if err := s.putFile(ctx, areaAvatars, user.String()+".jpg", []byte("jpg"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.avatarDir(), user.String()+".jpg")); !os.IsNotExist(err) {
		t.Fatal("only mode wrote a local copy")
	}
	if u := s.avatarURL(user); !strings.HasPrefix(u, "/api/v1/avatars/"+user.String()) {
		t.Fatalf("avatar url %q", u)
	}
	s.deleteFile(ctx, areaAvatars, user.String()+".jpg")
	if u := s.avatarURL(user); u != "" {
		t.Fatalf("deleted avatar still listed: %q", u)
	}
	// RustFS down: the upload fails instead of pretending.
	fake.down = true
	if err := s.putFile(ctx, areaBrand, "x.png", []byte("png"), 0o640); err == nil {
		t.Fatal("upload to a dead RustFS succeeded")
	}
	fake.down = false

	// The backup packs RustFS files; the export writes them back out unsealed.
	if err := s.putFile(ctx, areaBrand, "logo.png", []byte("png"), 0o640); err != nil {
		t.Fatal(err)
	}
	tgz, err := tarDirs(nil, s.storedFilesForBackup(ctx))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	zr, _ := gzip.NewReader(bytes.NewReader(tgz))
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		names[h.Name] = string(b)
	}
	if names["data/contracts/c.pdf"] != "%PDF contract" || names["data/branding/logo.png"] != "png" {
		t.Fatalf("backup content %v", names)
	}
	out := filepath.Join(tmp, "uat")
	if n, err := s.ExportFiles(ctx, out); err != nil || n != 2 {
		t.Fatalf("export %d %v", n, err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "contracts", "c.pdf")); string(b) != "%PDF contract" {
		t.Fatalf("exported contract %q", b)
	}
	if n, _ := s.ExportFiles(ctx, out); n != 0 {
		t.Fatalf("second export rewrote %d files", n)
	}
}
