package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var ErrExists = errors.New("installation already exists")

type Options struct {
	Root        string
	DatabaseURL string
	ListenAddr  string
	ControlURL  string
	LicenseID   string
	APIToken    string
	Domain      string
	Version     string
	Channel     string
}

func Run(opts Options) error {
	if err := validate(opts); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(opts.Root, "VERSION")); err == nil {
		return ErrExists
	}
	if err := pingDB(opts.DatabaseURL); err != nil {
		return fmt.Errorf("database unavailable")
	}
	if err := portFree(opts.ListenAddr); err != nil {
		return fmt.Errorf("port conflict")
	}
	if err := os.MkdirAll(filepath.Join(opts.Root, "app"), 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(opts.Root, "data"), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(opts.Root, "VERSION"), []byte(opts.Version+"\n"), 0o600); err != nil {
		os.RemoveAll(opts.Root)
		return err
	}
	secretPath := filepath.Join(opts.Root, "config", "api-license")
	if err := os.MkdirAll(filepath.Dir(secretPath), 0o700); err != nil {
		os.RemoveAll(opts.Root)
		return err
	}
	if err := os.WriteFile(secretPath, []byte(opts.APIToken), 0o600); err != nil {
		os.RemoveAll(opts.Root)
		return err
	}
	if err := register(opts); err != nil {
		os.RemoveAll(opts.Root)
		return err
	}
	return nil
}

func validate(opts Options) error {
	if opts.Root == "" || opts.DatabaseURL == "" || opts.ListenAddr == "" || opts.ControlURL == "" {
		return errors.New("invalid configuration")
	}
	if opts.LicenseID == "" || opts.Domain == "" || opts.Version == "" || opts.Channel == "" {
		return errors.New("invalid configuration")
	}
	if !strings.HasPrefix(opts.APIToken, "ak_") || !strings.Contains(opts.APIToken, ".sk_") {
		return errors.New("invalid api license")
	}
	return nil
}

func pingDB(url string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	return conn.Ping(ctx)
}

func portFree(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return ln.Close()
}

func register(opts Options) error {
	body, _ := json.Marshal(map[string]string{
		"license_id": opts.LicenseID, "domain": opts.Domain, "current_version": opts.Version, "channel": opts.Channel,
	})
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(opts.ControlURL, "/")+"/api/v1/open/instance/register", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+opts.APIToken)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		return errors.New("invalid license")
	}
	return nil
}
