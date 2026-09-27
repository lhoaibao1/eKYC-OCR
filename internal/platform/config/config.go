package config

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
)

type Config struct {
	AppEnv                string
	HTTPAddr              string
	WorkerAddr            string
	DatabaseURL           string
	RedisURL              string
	SessionSecret         string
	APILicenseSecret      string
	BaseURL               string
	PublicAppURL          string
	ControlURL            string
	Storage               string
	MigrationsDir         string
	BootstrapEmail        string
	BootstrapPassword     string
	OTELEndpoint          string
	OTELServiceName       string
	ArtifactDir           string
	SigningKeySource      string
	SigningKeyID          string
	SigningPrivateKey     string
	SigningPrivateKeyFile string
	HubInstallRoot        string
	HubHealthCommand      string
}

func Load() (Config, error) {
	_ = loadEnvFile(".env")
	cfg := Config{
		AppEnv:                getenv("APP_ENV", "development"),
		HTTPAddr:              getenv("HTTP_ADDR", "127.0.0.1:3410"),
		WorkerAddr:            getenv("WORKER_ADDR", "127.0.0.1:3411"),
		DatabaseURL:           os.Getenv("DATABASE_URL"),
		RedisURL:              os.Getenv("REDIS_URL"),
		SessionSecret:         os.Getenv("SESSION_SECRET"),
		APILicenseSecret:      os.Getenv("API_LICENSE_SECRET"),
		BaseURL:               getenv("BASE_URL", "http://127.0.0.1:3410"),
		PublicAppURL:          getenv("PUBLIC_APP_URL", "http://127.0.0.1:3412"),
		ControlURL:            getenv("CONTROL_URL", "http://127.0.0.1:3412/control"),
		Storage:               getenv("STORAGE", "local"),
		MigrationsDir:         getenv("MIGRATIONS_DIR", "migrations"),
		BootstrapEmail:        strings.ToLower(strings.TrimSpace(os.Getenv("BOOTSTRAP_PLATFORM_EMAIL"))),
		BootstrapPassword:     os.Getenv("BOOTSTRAP_PLATFORM_PASSWORD"),
		OTELEndpoint:          os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
		OTELServiceName:       getenv("OTEL_SERVICE_NAME", "affiliate-saas"),
		ArtifactDir:           os.Getenv("ARTIFACT_DIR"),
		SigningKeySource:      getenv("SIGNING_KEY_SOURCE", "none"),
		SigningKeyID:          os.Getenv("SIGNING_KEY_ID"),
		SigningPrivateKey:     os.Getenv("SIGNING_PRIVATE_KEY"),
		SigningPrivateKeyFile: os.Getenv("SIGNING_PRIVATE_KEY_FILE"),
		HubInstallRoot:        os.Getenv("HUB_INSTALL_ROOT"),
		HubHealthCommand:      os.Getenv("HUB_HEALTH_CMD"),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	if len(cfg.SessionSecret) < 32 {
		return Config{}, errors.New("SESSION_SECRET must be at least 32 characters")
	}
	if len(cfg.APILicenseSecret) < 32 {
		return Config{}, errors.New("API_LICENSE_SECRET must be at least 32 characters")
	}
	if cfg.SessionSecret == cfg.APILicenseSecret {
		return Config{}, errors.New("SESSION_SECRET and API_LICENSE_SECRET must differ")
	}
	return cfg, nil
}

// RequireLoopback rejects any listen address that is not localhost or a loopback IP.
func RequireLoopback(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("listen address must be loopback, got %s", addr)
	}
	return nil
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func loadEnvFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return nil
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
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`)
		if err := os.Setenv(key, val); err != nil {
			return fmt.Errorf("set %s: %w", key, err)
		}
	}
	return sc.Err()
}
