package server

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Bảng phát hành at uat-app.3rdvn.io.vn/phat-hanh (owner, 2026-10-26: "bê nguyên PROD qua UAT để có bản dev …
// tách PWA ra PWA, Desktop ra Desktop"). Its own little service (`api release-console`, unit 3rdvn-release-console,
// :3430), so it works whatever build UAT runs — even a straight copy of Prod. It lets in an Admin signed in on UAT
// (their UAT session is checked against UAT's API) and shows UAT's build next to Prod's two web builds — Desktop
// (:3420) and phones / PWA (:3422) — and the shared API. The owner ticks Desktop and/or PWA, writes each one's
// version and notes, and presses Áp dụng cho Prod (scripts/promote-uat); or makes UAT a copy of Prod again
// (scripts/uat-from-prod) or only refreshes its data (scripts/uat-refresh).

//go:embed release_console.html
var releaseConsoleHTML []byte

const (
	uatAPI        = "http://127.0.0.1:3411"
	consoleCopyLg = "/opt/3rdvn-uat/data/copy.log"
)

// consoleAdmin: the caller's UAT session belongs to someone with settings.manage over the whole unit.
func consoleAdmin(r *http.Request) (string, bool) {
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, uatAPI+"/api/v1/tenant/context", nil)
	req.Header.Set("Cookie", r.Header.Get("Cookie"))
	req.Header.Set("Accept", "application/json")
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return "", false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", false
	}
	var body struct {
		Data struct {
			Permissions map[string]string `json:"permissions"`
			Scope       string            `json:"scope"`
			RoleName    string            `json:"role_name"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&body) != nil {
		return "", false
	}
	_, ok := body.Data.Permissions["settings.manage"]
	return body.Data.RoleName, ok && (body.Data.Scope == "TENANT" || body.Data.Scope == "ALL" || body.Data.Scope == "")
}

func consoleJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func consoleRunning() string {
	for _, job := range []string{"promote", "refresh", "copy", "doisoat"} {
		if uatUnitActive(job) {
			return job
		}
	}
	return ""
}

func consoleStart(job, script, by string, extra ...consoleExtra) error {
	argv := []string{"--quiet", "--collect", "--unit=3rdvn-uat-" + job, "--working-directory=" + uatRepo, "--setenv=HUB_BY=" + by}
	for _, x := range extra {
		for _, e := range x.Env {
			argv = append(argv, "--setenv="+e)
		}
	}
	argv = append(argv, uatRepo+"/scripts/"+script)
	for _, x := range extra {
		argv = append(argv, x.Args...)
	}
	out, err := exec.Command("systemd-run", argv...).CombinedOutput()
	if err != nil {
		return &consoleErr{strings.TrimSpace(string(out))}
	}
	return nil
}

type consoleErr struct{ msg string }

func (e *consoleErr) Error() string { return e.msg }

// ReleaseConsoleHandler serves the page and its three actions under /phat-hanh.
func ReleaseConsoleHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/phat-hanh", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/phat-hanh/", http.StatusFound)
	})
	mux.HandleFunc("/phat-hanh/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Robots-Tag", "noindex")
		_, _ = w.Write(releaseConsoleHTML)
	})
	mux.HandleFunc("/phat-hanh/api/status", func(w http.ResponseWriter, r *http.Request) {
		who, ok := consoleAdmin(r)
		if !ok {
			consoleJSON(w, http.StatusUnauthorized, map[string]string{"error": "Đăng nhập UAT bằng tài khoản Admin trước (mở uat-app.3rdvn.io.vn, đăng nhập, rồi quay lại trang này)."})
			return
		}
		rel := map[string]appRelease{}
		if raw, err := os.ReadFile(uatRepo + "/" + releaseFile); err == nil {
			_ = json.Unmarshal(raw, &rel)
		}
		refreshed := ""
		for _, line := range append(tailFile(uatRefreshLog, 40), tailFile(consoleCopyLg, 40)...) {
			if strings.HasPrefix(line, "done ") {
				refreshed = strings.TrimPrefix(line, "done ")
			}
		}
		consoleJSON(w, http.StatusOK, map[string]any{
			"who": who, "running": consoleRunning(),
			"uat":          fetchBuild("http://127.0.0.1:3421/app-version"),
			"prod_desktop": fetchBuild("http://127.0.0.1:3420/app-version"),
			"prod_mobile":  fetchBuild("http://127.0.0.1:3422/app-version"),
			"release":      map[string]any{"desktop": rel["desktop"], "mobile": rel["mobile"]},
			"promote_log":  tailFile(uatPromoteLog, 40), "refresh_log": tailFile(uatRefreshLog, 20), "copy_log": tailFile(consoleCopyLg, 20),
			"data_from": refreshed,
			"items":     releaseItemsAt(uatRepo), "prod_items": prodReleaseItems(),
			"doisoat": doisoatStatus(),
		})
	})
	mux.HandleFunc("/phat-hanh/api/promote", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		who, ok := consoleAdmin(r)
		if !ok {
			consoleJSON(w, http.StatusUnauthorized, map[string]string{"error": "Chỉ Admin"})
			return
		}
		if job := consoleRunning(); job != "" {
			consoleJSON(w, http.StatusConflict, map[string]string{"error": "Đang chạy một việc khác, chờ xong đã"})
			return
		}
		var in struct {
			Desktop *appRelease `json:"desktop"`
			Mobile  *appRelease `json:"mobile"`
			Items   []string    `json:"items"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil || (in.Desktop == nil && in.Mobile == nil) {
			consoleJSON(w, http.StatusBadRequest, map[string]string{"error": "Chọn Desktop và/hoặc PWA"})
			return
		}
		out := map[string]any{}
		targets := []string{}
		for _, ch := range []struct {
			key, name string
			rel       *appRelease
		}{{"desktop", "Desktop", in.Desktop}, {"mobile", "PWA", in.Mobile}} {
			if ch.rel == nil {
				continue
			}
			ch.rel.Version = strings.TrimSpace(ch.rel.Version)
			if !versionRe.MatchString(ch.rel.Version) {
				consoleJSON(w, http.StatusBadRequest, map[string]string{"error": ch.name + ": phiên bản dạng 2.1.4"})
				return
			}
			notes := []string{}
			for _, n := range ch.rel.Notes {
				if n = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(n), "-•*")); n != "" {
					notes = append(notes, n)
				}
			}
			if len(notes) == 0 || len(notes) > 20 {
				consoleJSON(w, http.StatusBadRequest, map[string]string{"error": ch.name + ": ghi 1–20 dòng nội dung cập nhật"})
				return
			}
			out[ch.key] = appRelease{Version: ch.rel.Version, Date: time.Now().Format("2006-01-02"), Notes: notes}
			targets = append(targets, ch.key)
		}
		out["targets"] = targets
		known := map[string]bool{}
		for _, it := range releaseItemsAt(uatRepo) {
			known[it.Key] = true
		}
		items := []string{}
		for _, k := range in.Items {
			if !known[k] {
				consoleJSON(w, http.StatusBadRequest, map[string]string{"error": "hạng mục không có: " + k})
				return
			}
			items = append(items, k)
		}
		out["items"] = items
		// HUB_PROMOTE_V2=1 only (default off): resolve the tag before anything is written; see release_console_v2.go.
		plan, perr := consolePromotePlan()
		if perr != nil {
			code := http.StatusInternalServerError
			var pr *promoteRefusal
			if errors.As(perr, &pr) {
				code = pr.Code
			}
			consoleJSON(w, code, map[string]string{"error": perr.Error()})
			return
		}
		raw, _ := json.Marshal(out)
		if err := os.WriteFile(uatNotes, raw, 0o600); err != nil {
			consoleJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if err := consoleStart("promote", plan.Script, who, plan.Extra); err != nil {
			consoleJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		consoleJSON(w, http.StatusAccepted, map[string]any{"started": "promote", "targets": targets})
	})
	// App Đối soát → Áp dụng cho Prod: the Đối soát app's UAT build replaces its Prod (scripts/promote-doisoat); HUB is
	// not touched (owner, 2026-10-31: "tách").
	mux.HandleFunc("/phat-hanh/api/doisoat/promote", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		who, ok := consoleAdmin(r)
		if !ok {
			consoleJSON(w, http.StatusUnauthorized, map[string]string{"error": "Chỉ Admin"})
			return
		}
		if job := consoleRunning(); job != "" {
			consoleJSON(w, http.StatusConflict, map[string]string{"error": "Đang chạy một việc khác, chờ xong đã"})
			return
		}
		var in appRelease
		if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil {
			consoleJSON(w, http.StatusBadRequest, map[string]string{"error": "dữ liệu không đúng"})
			return
		}
		in.Version = strings.TrimSpace(in.Version)
		if !versionRe.MatchString(in.Version) {
			consoleJSON(w, http.StatusBadRequest, map[string]string{"error": "Đối soát: phiên bản dạng 1.0.0"})
			return
		}
		notes := []string{}
		for _, n := range in.Notes {
			if n = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(n), "-•*")); n != "" {
				notes = append(notes, n)
			}
		}
		if len(notes) == 0 || len(notes) > 20 {
			consoleJSON(w, http.StatusBadRequest, map[string]string{"error": "Đối soát: ghi 1–20 dòng nội dung cập nhật"})
			return
		}
		if _, err := os.Stat(doisoatDir + "/uat/bin/api"); err != nil {
			consoleJSON(w, http.StatusConflict, map[string]string{"error": "UAT Đối soát chưa có bản dựng"})
			return
		}
		raw, _ := json.Marshal(map[string]any{"version": in.Version, "notes": notes})
		if err := os.WriteFile(doisoatDir+"/promote-notes.json", raw, 0o600); err != nil {
			consoleJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if err := consoleStart("doisoat", "promote-doisoat", who); err != nil {
			consoleJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		consoleJSON(w, http.StatusAccepted, map[string]any{"started": "doisoat"})
	})
	// Bật / tắt one hạng mục on Prod without a new build (its code must already be on Prod to show anything).
	mux.HandleFunc("/phat-hanh/api/item", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST", http.StatusMethodNotAllowed)
			return
		}
		who, ok := consoleAdmin(r)
		if !ok {
			consoleJSON(w, http.StatusUnauthorized, map[string]string{"error": "Chỉ Admin"})
			return
		}
		var in struct {
			Key string `json:"key"`
			On  bool   `json:"on"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in) != nil {
			consoleJSON(w, http.StatusBadRequest, map[string]string{"error": "dữ liệu không đúng"})
			return
		}
		found := false
		for _, it := range releaseItemsAt(uatRepo) {
			found = found || it.Key == in.Key
		}
		if !found {
			consoleJSON(w, http.StatusBadRequest, map[string]string{"error": "hạng mục không có"})
			return
		}
		mode := map[bool]string{true: "on", false: "off"}[in.On]
		if out, err := exec.Command(uatRepo+"/scripts/release-item", mode, in.Key).CombinedOutput(); err != nil {
			consoleJSON(w, http.StatusInternalServerError, map[string]string{"error": strings.TrimSpace(string(out))})
			return
		}
		appendLog(uatPromoteLog, time.Now().Format("2006-01-02 15:04:05")+" hạng mục "+in.Key+" "+map[bool]string{true: "BẬT", false: "TẮT"}[in.On]+" trên Prod (bởi "+who+")")
		consoleJSON(w, http.StatusOK, map[string]any{"key": in.Key, "on": in.On, "prod_items": prodReleaseItems()})
	})
	for _, act := range []struct{ path, job, script string }{{"/phat-hanh/api/refresh", "refresh", "uat-refresh"}, {"/phat-hanh/api/copy", "copy", "uat-from-prod"}} {
		act := act
		mux.HandleFunc(act.path, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "POST", http.StatusMethodNotAllowed)
				return
			}
			who, ok := consoleAdmin(r)
			if !ok {
				consoleJSON(w, http.StatusUnauthorized, map[string]string{"error": "Chỉ Admin"})
				return
			}
			if job := consoleRunning(); job != "" {
				consoleJSON(w, http.StatusConflict, map[string]string{"error": "Đang chạy một việc khác, chờ xong đã"})
				return
			}
			if err := consoleStart(act.job, act.script, who); err != nil {
				consoleJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			consoleJSON(w, http.StatusAccepted, map[string]any{"started": act.job})
		})
	}
	return mux
}

// prodReleaseItems: the hạng mục switched on in Prod (its SQLite, read-only).
func prodReleaseItems() []string {
	out := []string{}
	db, err := sql.Open("sqlite", "file:"+uatRepo+"/data/hub.sqlite?mode=ro&_pragma=busy_timeout(3000)")
	if err != nil {
		return out
	}
	defer db.Close()
	var raw string
	if db.QueryRow(`SELECT value FROM tenant_setting WHERE tenant_id = '00000000-0000-0000-0000-000000000000' AND key = ?`, releaseItemsKey).Scan(&raw) != nil {
		return out
	}
	var v struct {
		On []string `json:"on"`
	}
	if json.Unmarshal([]byte(raw), &v) == nil && v.On != nil {
		out = v.On
	}
	return out
}

func appendLog(path, line string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o640)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}

const doisoatDir = "/opt/3rdvn-doisoat"

// doisoatStatus: the Đối soát app's two builds, its current release and its promote log, for Phát hành.
func doisoatStatus() map[string]any {
	var rel map[string]any
	if raw, err := os.ReadFile(doisoatDir + "/release.json"); err == nil {
		_ = json.Unmarshal(raw, &rel)
	}
	return map[string]any{
		"uat":     fetchBuild("http://127.0.0.1:3461/app-version"),
		"prod":    fetchBuild("http://127.0.0.1:3460/app-version"),
		"release": rel, "log": tailFile(doisoatDir+"/promote.log", 30),
	}
}
