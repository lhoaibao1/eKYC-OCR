package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// copyRepoConfigs copies the repository's config/projects/*.json into a temp folder; tests never write the real ones.
func copyRepoConfigs(t *testing.T) (string, []string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join("..", "..", "config", "projects", "*.json"))
	if len(files) == 0 {
		t.Skip("no project config files")
	}
	dir := t.TempDir()
	var out []string
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, filepath.Base(f))
		if err := os.WriteFile(p, raw, 0o644); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return dir, out
}

func strPtr(v string) *string { return &v }

func noTemps(t *testing.T, dir string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(dir, ".*.tmp*")); len(left) > 0 {
		t.Fatalf("temp files left: %v", left)
	}
}

// Every real file: an empty patch writes nothing, and writing back each sync key's own value gives the same bytes.
func TestProjectConfigWriteRoundTrip(t *testing.T) {
	_, files := copyRepoConfigs(t)
	withSync := 0
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		c := parseProjectConfig(f, raw)
		if c.err != nil {
			t.Fatalf("%s: %v", filepath.Base(f), c.err)
		}
		if c.Sync == nil {
			continue
		}
		withSync++
		res, err := writeProjectSync(f, configStamp(raw), syncPatch{})
		if err != nil || len(res.Changed) != 0 || res.Stamp != configStamp(raw) {
			t.Fatalf("%s: empty patch %+v %v", filepath.Base(f), res, err)
		}
		if now, _ := os.ReadFile(f); !bytes.Equal(now, raw) {
			t.Fatalf("%s: empty patch changed the file", filepath.Base(f))
		}
		// Same values written through the encoder: byte-for-byte (non-ASCII merchant names stay as they are).
		var block struct {
			Sync map[string]json.RawMessage `json:"sync"`
		}
		_ = json.Unmarshal(raw, &block)
		values := map[string]any{}
		for _, k := range syncEditKeys {
			if _, ok := block.Sync[k]; ok {
				values[k] = syncKeyValue(c.Sync, k)
			}
		}
		out, err := patchSyncBytes(raw, values)
		if err != nil || !bytes.Equal(out, raw) {
			t.Fatalf("%s: rewrite of the same values differs (%v)", filepath.Base(f), err)
		}
	}
	if withSync == 0 {
		t.Fatal("no file with a sync block")
	}
}

func syncFixture(t *testing.T, dir, code, sync string) string {
	t.Helper()
	p := filepath.Join(dir, code+".json")
	body := "{\n  \"code\": \"" + code + "\",\n  \"note\": \"Thử <b> & ký tự\",\n  \"sync\": {\n" + sync + "\n  },\n  \"order_date\": true\n}\n"
	if err := os.WriteFile(p, []byte(body), 0o640); err != nil {
		t.Fatal(err)
	}
	return p
}

const atSyncBlock = `    "enabled": false,
    "source": "accesstrade",
    "merchant": "tnex_vay",
    "since": "2026-11-01",
    "member_sub": "sub1",
    "click_sub": "aff_sub",
    "last_run": "",
    "api": {
      "endpoint": ""
    }`

func TestProjectConfigWritePatch(t *testing.T) {
	dir := t.TempDir()
	p := syncFixture(t, dir, "TPATCH", atSyncBlock)
	raw, _ := os.ReadFile(p)

	// Merchant only: exactly that line changes.
	res, err := writeProjectSync(p, configStamp(raw), syncPatch{Merchant: strPtr("TNEX VAY--902")})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.Changed["merchant"]; got[0] != "tnex_vay" || got[1] != "TNEX VAY--902" || len(res.Changed) != 1 {
		t.Fatalf("changed %+v", res.Changed)
	}
	after, _ := os.ReadFile(p)
	if res.Stamp != configStamp(after) {
		t.Fatal("stamp not of the new file")
	}
	a, b := strings.Split(string(raw), "\n"), strings.Split(string(after), "\n")
	if len(a) != len(b) {
		t.Fatalf("line count %d → %d", len(a), len(b))
	}
	diff := 0
	for i := range a {
		if a[i] != b[i] {
			diff++
			if b[i] != `    "merchant": "TNEX VAY--902",` {
				t.Fatalf("changed line %q", b[i])
			}
		}
	}
	if diff != 1 {
		t.Fatalf("%d lines changed", diff)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", st.Mode().Perm())
	}

	// A key the file lacks (until) is added inside the block; turning on works with a merchant set.
	on := true
	res, err = writeProjectSync(p, res.Stamp, syncPatch{Enabled: &on, Until: strPtr("2026-12-31")})
	if err != nil {
		t.Fatal(err)
	}
	after, _ = os.ReadFile(p)
	c := parseProjectConfig(p, after)
	if c.err != nil || !c.Sync.Enabled || c.Sync.Until != "2026-12-31" || c.Sync.Merchant != "TNEX VAY--902" || !c.OrderDate || c.Note != "Thử <b> & ký tự" {
		t.Fatalf("after insert: %+v %v\n%s", c.Sync, c.err, after)
	}
	if !strings.Contains(string(after), "\n    \"until\": \"2026-12-31\"\n  },") {
		t.Fatalf("until not added at the block's indent:\n%s", after)
	}
	noTemps(t, dir)
}

func TestProjectConfigWriteRefuses(t *testing.T) {
	dir := t.TempDir()
	p := syncFixture(t, dir, "TBAD", atSyncBlock)
	raw, _ := os.ReadFile(p)
	stamp := configStamp(raw)
	on := true
	for name, patch := range map[string]syncPatch{
		"bad date":         {Since: strPtr("2026-13-01")},
		"until before":     {Until: strPtr("2026-10-01")},
		"bad sub":          {MemberSub: strPtr("sub9")},
		"on, no merchant":  {Enabled: &on, Merchant: strPtr("  ")},
		"merchant too big": {Merchant: strPtr(strings.Repeat("x", 300))},
	} {
		if _, err := writeProjectSync(p, stamp, patch); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if now, _ := os.ReadFile(p); !bytes.Equal(now, raw) {
			t.Fatalf("%s: file changed", name)
		}
	}
	if _, err := writeProjectSync(p, "abc", syncPatch{Merchant: strPtr("x")}); !errors.Is(err, errConfigStale) {
		t.Fatalf("stale stamp: %v", err)
	}
	if _, err := writeProjectSync(p, "", syncPatch{Merchant: strPtr("x")}); !errors.Is(err, errConfigStale) {
		t.Fatalf("empty stamp: %v", err)
	}
	// A file without a sync block, and a broken file, are not edited.
	plain := filepath.Join(dir, "TPLAIN.json")
	_ = os.WriteFile(plain, []byte("{\n  \"code\": \"TPLAIN\"\n}\n"), 0o644)
	praw, _ := os.ReadFile(plain)
	if _, err := writeProjectSync(plain, configStamp(praw), syncPatch{Merchant: strPtr("x")}); err == nil {
		t.Fatal("file without sync edited")
	}
	broken := filepath.Join(dir, "TBROKEN.json")
	_ = os.WriteFile(broken, []byte(`{"code":"TBROKEN","reprot":1,"sync":{"source":"accesstrade"}}`), 0o644)
	braw, _ := os.ReadFile(broken)
	if _, err := writeProjectSync(broken, configStamp(braw), syncPatch{Merchant: strPtr("x")}); err == nil {
		t.Fatal("broken file edited")
	}
	noTemps(t, dir)
}

// 20 people saving at once: each save either wins or is told the file changed; after retries all 20 land and the
// file is whole.
func TestProjectConfigWriteConcurrent(t *testing.T) {
	dir := t.TempDir()
	p := syncFixture(t, dir, "TCONC", atSyncBlock)
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins, stale := 0, 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for try := 0; try < 500; try++ {
				raw, _ := os.ReadFile(p)
				_, err := writeProjectSync(p, configStamp(raw), syncPatch{Merchant: strPtr("m" + strconv.Itoa(i))})
				if errors.Is(err, errConfigStale) {
					mu.Lock()
					stale++
					mu.Unlock()
					continue
				}
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				wins++
				mu.Unlock()
				return
			}
		}(i)
	}
	wg.Wait()
	if wins != 20 {
		t.Fatalf("%d of 20 saves landed (%d stale)", wins, stale)
	}
	raw, _ := os.ReadFile(p)
	if c := parseProjectConfig(p, raw); c.err != nil || !strings.HasPrefix(c.Sync.Merchant, "m") {
		t.Fatalf("final file %v %+v", c.err, c.Sync)
	}
	noTemps(t, dir)
}

// The loader sees a saved value at once (no 5 s wait).
func TestProjectConfigWriteCache(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(projectConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	reset := func() {
		projectConfigs.Lock()
		projectConfigs.byCode, projectConfigs.stamp, projectConfigs.checked = nil, "", time.Time{}
		projectConfigs.Unlock()
	}
	reset()
	t.Cleanup(reset)
	p := syncFixture(t, projectConfigDir, "TCACHE", atSyncBlock)
	if c := loadProjectConfigs()["TCACHE"]; c == nil || c.Sync.Merchant != "tnex_vay" {
		t.Fatalf("loaded %+v", c)
	}
	raw, _ := os.ReadFile(p)
	if _, err := writeProjectSync(p, configStamp(raw), syncPatch{Merchant: strPtr("tnex_new")}); err != nil {
		t.Fatal(err)
	}
	if c := loadProjectConfigs()["TCACHE"]; c == nil || c.Sync.Merchant != "tnex_new" {
		t.Fatalf("cache still old: %+v", c.Sync)
	}
}

func TestAtMerchantList(t *testing.T) {
	var offsets []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		offsets = append(offsets, r.URL.Query().Get("offset"))
		var rows []map[string]any
		n := 100
		if r.URL.Query().Get("offset") != "0" {
			n = 5
		}
		for i := 0; i < n; i++ {
			m := "tnex_vay"
			if i%4 == 0 {
				m = "TNEX VAY--902"
			}
			rows = append(rows, map[string]any{"merchant": m, "transaction_time": fmt.Sprintf("2026-11-%02dT10:00:00+00:00", 1+i%9)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": rows})
	}))
	defer srv.Close()
	list, total, err := atMerchantList(context.Background(), srv.Client(), srv.URL, "k", 14, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if total != 105 || strings.Join(offsets, ",") != "0,100" || len(list) != 2 {
		t.Fatalf("total %d offsets %v list %+v", total, offsets, list)
	}
	if list[0].Code != "tnex_vay" || list[0].Count != 78 || list[1].Count != 27 || list[0].First != "2026-11-01" || list[0].Last != "2026-11-09" {
		t.Fatalf("list %+v", list)
	}
	if _, _, err := atMerchantList(context.Background(), srv.Client(), srv.URL, "bad", 14, 10, 0); err == nil {
		t.Fatal("401 not reported")
	}
}
