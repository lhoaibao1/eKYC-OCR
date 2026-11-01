package server

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDoisoatReleaseOwnFile(t *testing.T) {
	f := filepath.Join(t.TempDir(), "release.json")
	if err := os.WriteFile(f, []byte(`{"prod":{"version":"1.0.2","date":"2026-10-31","notes":["Tiêu đề"],"build":"x"},"history":[{"version":"1.0.1","date":"2026-10-31","notes":["OAuth"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUB_RELEASE_FILE", f)
	rel, err := readDoisoatRelease()
	if err != nil {
		t.Fatal(err)
	}
	if d := rel["desktop"]; d.Version != "1.0.2" || len(d.Notes) != 1 || len(d.History) != 1 || d.History[0].Version != "1.0.1" {
		t.Fatalf("desktop channel %+v", d)
	}
	t.Setenv("HUB_RELEASE_FILE", filepath.Join(t.TempDir(), "none.json"))
	if rel, err := readDoisoatRelease(); err != nil || len(rel) != 0 {
		t.Fatal("missing file should be empty", rel, err)
	}
}

func TestUATReleaseOnTop(t *testing.T) {
	f := filepath.Join(t.TempDir(), "uat.json")
	if err := os.WriteFile(f, []byte(`{"uat":{"version":"1.0.3-uat.2","date":"2026-10-31","notes":["VAT"]},"history":[{"version":"1.0.3-uat.1","notes":["Lịch chi"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HUB_UAT_RELEASE_FILE", f)
	got := withUATRelease(map[string]appRelease{"desktop": {Version: "1.0.2", Notes: []string{"Tiêu đề"}, History: []appRelease{{Version: "1.0.1"}}}})
	d := got["desktop"]
	if d.Version != "1.0.3-uat.2" || len(d.History) != 3 || d.History[0].Version != "1.0.3-uat.1" || d.History[1].Version != "1.0.2 (Prod)" || d.History[2].Version != "1.0.1" {
		t.Fatalf("%+v", d)
	}
}
