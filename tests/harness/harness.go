package harness

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/server"
	"github.com/3rdvn/affiliate-saas/internal/platform/config"
	"github.com/3rdvn/affiliate-saas/internal/platform/db"
	"github.com/jackc/pgx/v5/pgxpool"
)

var once sync.Once
var migrateErr error

type Env struct {
	T           *testing.T
	Base        string
	Client      *http.Client
	Pool        *pgxpool.Pool
	Root        string
	ArtifactDir string
	InstallRoot string
	KeyID       string
	PublicKey   string
	PrivateKey  string
}

func Boot(t *testing.T) *Env {
	t.Helper()
	root := findRoot(t)
	loadEnv(filepath.Join(root, ".env"))
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	once.Do(func() {
		migrateErr = db.Migrate(context.Background(), pool, filepath.Join(root, "migrations"))
	})
	if migrateErr != nil {
		t.Fatal(migrateErr)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyID := "test-" + hex.EncodeToString(pub[:4])
	privB64 := base64.StdEncoding.EncodeToString(priv)
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	artifactDir := t.TempDir()
	installRoot := t.TempDir()
	cfg := config.Config{
		AppEnv:            "test",
		DatabaseURL:       url,
		SessionSecret:     os.Getenv("SESSION_SECRET"),
		APILicenseSecret:  os.Getenv("API_LICENSE_SECRET"),
		MigrationsDir:     filepath.Join(root, "migrations"),
		ArtifactDir:       artifactDir,
		SigningKeySource:  "env",
		SigningKeyID:      keyID,
		SigningPrivateKey: privB64,
		HubInstallRoot:    installRoot,
	}
	if len(cfg.SessionSecret) < 32 || len(cfg.APILicenseSecret) < 32 {
		t.Fatal("secrets missing from .env")
	}
	srv, err := server.New(cfg, nil, pool)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &Env{
		T: t, Base: ts.URL, Client: &http.Client{Jar: jar, Timeout: 20 * time.Second}, Pool: pool, Root: root,
		ArtifactDir: artifactDir, InstallRoot: installRoot, KeyID: keyID, PublicKey: pubB64, PrivateKey: privB64,
	}
}

func findRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("go.mod not found")
		}
		dir = parent
	}
}

func loadEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		_ = os.Setenv(key, strings.Trim(strings.TrimSpace(val), `"'`))
	}
}
