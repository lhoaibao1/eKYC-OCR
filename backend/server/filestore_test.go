package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/3rdvn/affiliate-saas/backend/internal/platform/config"
)

// fakeS3 keeps objects in memory and answers PUT / GET / DELETE / ListObjectsV2 (signatures are not checked here;
// the real signing is exercised against RustFS by `bin/api files-selftest`).
type fakeS3 struct {
	mu   sync.Mutex
	objs map[string][]byte
	down bool
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Header.Get("Authorization") == "" || r.Header.Get("x-amz-content-sha256") == "" {
		http.Error(w, "unsigned", http.StatusForbidden)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	switch {
	case r.Method == http.MethodGet && r.URL.Query().Get("list-type") == "2":
		bucket, prefix := path, r.URL.Query().Get("prefix")
		var keys []string
		for k := range f.objs {
			if strings.HasPrefix(k, bucket+"/"+prefix) {
				keys = append(keys, strings.TrimPrefix(k, bucket+"/"))
			}
		}
		sort.Strings(keys)
		fmt.Fprint(w, "<ListBucketResult>")
		for _, k := range keys {
			fmt.Fprintf(w, "<Contents><Key>%s</Key></Contents>", k)
		}
		fmt.Fprint(w, "<IsTruncated>false</IsTruncated></ListBucketResult>")
	case r.Method == http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		f.objs[path] = b
	case r.Method == http.MethodGet:
		b, ok := f.objs[path]
		if !ok {
			http.Error(w, "NoSuchKey", http.StatusNotFound)
			return
		}
		_, _ = w.Write(b)
	case r.Method == http.MethodDelete:
		delete(f.objs, path)
		w.WriteHeader(http.StatusNoContent)
	}
}

func TestFileStore(t *testing.T) {
	tmp := t.TempDir()
	s := &Server{cfg: config.Config{ArtifactDir: filepath.Join(tmp, "artifacts")}}
	fake := &fakeS3{objs: map[string][]byte{}}
	ts := httptest.NewServer(fake)
	defer ts.Close()
	storeOnce.Do(func() {})
	storeC, storeRead = &s3Client{endpoint: ts.URL, region: "us-east-1", access: "k", secret: "s", http: ts.Client()}, true
	defer func() { storeC, storeRead = nil, false }()
	ctx := context.Background()

	// A file written before the move (only on disk) is copied up by the sync and compared byte for byte.
	old := []byte("%PDF-old contract")
	if err := os.MkdirAll(s.contractDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.contractDir(), "old.pdf"), old, 0o600); err != nil {
		t.Fatal(err)
	}
	reps, err := s.SyncFiles(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reps {
		if r.Area == "contracts" && (r.Uploaded != 1 || r.Verified != 1 || len(r.Mismatched)+len(r.Missing) > 0) {
			t.Fatalf("sync contracts %+v", r)
		}
	}
	// Private files are sealed on RustFS, public ones are stored as they are.
	if b := fake.objs["hub-private/contracts/old.pdf"]; len(b) == 0 || bytes.Contains(b, []byte("%PDF")) {
		t.Fatalf("contract not sealed on the bucket: %q", b)
	}
	logo := []byte("\x89PNG logo")
	if err := s.putFile(ctx, areaBrand, "logo.png", logo, 0o640); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(fake.objs["hub-public/branding/logo.png"], logo) {
		t.Fatal("public logo not stored as is")
	}
	if _, err := os.Stat(filepath.Join(s.brandDir(), "logo.png")); err != nil {
		t.Fatal("the local copy (rollback) is missing")
	}
	// Reads come from RustFS: change the local copy and the bucket's answer still wins.
	_ = os.WriteFile(filepath.Join(s.contractDir(), "old.pdf"), []byte("changed on disk"), 0o600)
	got, _, err := s.getFile(ctx, areaContracts, "old.pdf")
	if err != nil || !bytes.Equal(got, old) {
		t.Fatalf("read from bucket: %q %v", got, err)
	}
	// RustFS down: the local copy answers.
	fake.down = true
	got, _, err = s.getFile(ctx, areaBrand, "logo.png")
	if err != nil || !bytes.Equal(got, logo) {
		t.Fatalf("fallback to disk: %q %v", got, err)
	}
	fake.down = false
	// The eKYC key never leaves the server.
	if _, err := s.kycAEAD(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SyncFiles(ctx, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := fake.objs["hub-private/kyc/key"]; ok {
		t.Fatal("the eKYC key was uploaded")
	}
	// Delete removes both copies; a missing file is not found.
	s.deleteFile(ctx, areaBrand, "logo.png")
	if _, ok := fake.objs["hub-public/branding/logo.png"]; ok {
		t.Fatal("delete left the object")
	}
	if _, _, err := s.getFile(ctx, areaBrand, "logo.png"); !os.IsNotExist(err) {
		t.Fatalf("deleted file: %v", err)
	}
	// Path traversal in a name stays inside the area.
	if _, _, err := s.getFile(ctx, areaKYC, "../contracts/old.pdf"); !os.IsNotExist(err) {
		t.Fatalf("traversal: %v", err)
	}
}

func TestStorageAlertQuiet(t *testing.T) {
	s := &Server{}
	alertState.Lock()
	delete(alertState.last, "upload")
	alertState.count["upload"] = 0
	alertState.Unlock()
	s.storageAlert("upload", "x", "first")  // sent
	s.storageAlert("upload", "x", "second") // within the hour: counted, not sent
	s.storageAlert("upload", "x", "third")
	alertState.Lock()
	n, last := alertState.count["upload"], alertState.last["upload"]
	alertState.Unlock()
	if n != 2 || last.IsZero() {
		t.Fatalf("quiet period: count %d last %v", n, last)
	}
}
