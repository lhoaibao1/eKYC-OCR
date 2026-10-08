package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Every project config file in the repository must parse and validate: a broken file is not applied, so the
// project would silently fall back to its older settings.
func TestProjectConfigFiles(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("..", "..", projectConfigDir, "*.json"))
	if len(files) == 0 {
		t.Skip("no project config files")
	}
	for _, f := range files {
		c := readProjectConfig(f)
		if c.err != nil {
			t.Errorf("%s: %v", filepath.Base(f), c.err)
		}
	}
}

func TestProjectConfigRejectsMistakes(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cases := map[string]string{
		"unknown field":   `{"code":"A","reprot":"orders"}`,
		"code ≠ file":     `{"code":"B"}`,
		"bad report":      `{"code":"A","report":"leads"}`,
		"bad source":      `{"code":"A","sync":{"source":"ftp"}}`,
		"duplicate value": `{"code":"A","statuses":{"values":[{"value":"1"},{"value":"1"}]}}`,
	}
	for name, body := range cases {
		if c := readProjectConfig(write("A.json", body)); c.err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if c := readProjectConfig(write("A.json", `{"code":"a","report":"deeplink"}`)); c.err != nil || !strings.EqualFold(c.Code, "A") {
		t.Errorf("valid file refused: %v", c.err)
	}
}
