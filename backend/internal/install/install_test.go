package install

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateAndRefuseExisting(t *testing.T) {
	if err := Run(Options{}); err == nil {
		t.Fatal("empty config accepted")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "VERSION"), []byte("1.0.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := Run(Options{
		Root: root, DatabaseURL: "postgres://invalid", ListenAddr: "127.0.0.1:1",
		ControlURL: "http://127.0.0.1:9", LicenseID: "x", APIToken: "ak_a.sk_b",
		Domain: "hub.example.test", Version: "1.0.0", Channel: "PARTNER",
	})
	if !errors.Is(err, ErrExists) {
		t.Fatalf("%v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "VERSION")); statErr != nil {
		t.Fatal(statErr)
	}
	err = Run(Options{
		Root: t.TempDir(), DatabaseURL: "postgres://invalid", ListenAddr: "127.0.0.1:1",
		ControlURL: "http://127.0.0.1:9", LicenseID: "x", APIToken: "not-a-token",
		Domain: "hub.example.test", Version: "1.0.0", Channel: "PARTNER",
	})
	if err == nil || err.Error() != "invalid api license" {
		t.Fatalf("%v", err)
	}
}
