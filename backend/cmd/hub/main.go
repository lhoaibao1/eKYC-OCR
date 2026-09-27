package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// hub is the UAT installation process. It serves the install root.
// It does not log the API license or any signing key.
func main() {
	root := strings.TrimSpace(os.Getenv("HUB_INSTALL_ROOT"))
	addr := strings.TrimSpace(os.Getenv("HUB_HTTP_ADDR"))
	if addr == "" {
		addr = "127.0.0.1:3422"
	}
	if root == "" || !strings.HasPrefix(addr, "127.0.0.1:") {
		os.Exit(1)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		code, body := health(root)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	})
	mux.HandleFunc("/essential", func(w http.ResponseWriter, r *http.Request) {
		version := strings.TrimSpace(read(filepath.Join(root, "VERSION")))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"product":"3rdvn-hub","route":"essential","version":"`+version+`"}`)
	})
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		os.Exit(1)
	}
}

func health(root string) (int, string) {
	version := strings.TrimSpace(read(filepath.Join(root, "VERSION")))
	if version == "" {
		return http.StatusServiceUnavailable, `{"status":"fail","reason":"version"}`
	}
	if _, err := os.Stat(filepath.Join(root, "app", "FAIL_HEALTH")); err == nil {
		return http.StatusServiceUnavailable, `{"status":"fail","reason":"health","version":"` + version + `"}`
	}
	build := strings.TrimSpace(read(filepath.Join(root, "app", "BUILD_VERSION")))
	if build != "" && build != version {
		return http.StatusServiceUnavailable, `{"status":"fail","reason":"version_mismatch","version":"` + version + `"}`
	}
	if strings.TrimSpace(read(filepath.Join(root, "config", "api-license"))) == "" {
		return http.StatusServiceUnavailable, `{"status":"fail","reason":"license_file"}`
	}
	if err := ping(os.Getenv("DATABASE_URL")); err != nil {
		return http.StatusServiceUnavailable, `{"status":"fail","reason":"database"}`
	}
	if err := license(root); err != nil {
		return http.StatusServiceUnavailable, `{"status":"fail","reason":"license"}`
	}
	return http.StatusOK, `{"status":"ok","version":"` + version + `","database":"ok","license":"ok"}`
}

func license(root string) error {
	control := strings.TrimRight(strings.TrimSpace(os.Getenv("CONTROL_URL")), "/")
	if control == "" {
		return nil
	}
	token := strings.TrimSpace(read(filepath.Join(root, "config", "api-license")))
	req, err := http.NewRequest(http.MethodGet, control+"/api/v1/open/instance/update-policy", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 5 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	if res.StatusCode != http.StatusOK {
		return os.ErrInvalid
	}
	return nil
}

func ping(url string) error {
	if strings.TrimSpace(url) == "" {
		return os.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	return conn.Ping(ctx)
}

func read(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}
