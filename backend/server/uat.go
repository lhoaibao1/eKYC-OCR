package server

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// UAT (owner, 2026-10-25: "muốn có UAT … test xong rồi từ UAT sẽ bấm áp dụng cho Prod"): a second copy of HUB at
// uat-app.3rdvn.io.vn — its own API (:3411), web (:3421), folder /opt/3rdvn-uat and database (a copy of Prod's
// data, refreshed on demand). It runs with HUB_ENV=uat, and then nothing leaves the box: no Zalo message, phone
// notification or e-mail to real people, no partner sync, payout, backup or other background job (cmd/api main).
// Releasing is the separate console at /phat-hanh (release_console.go), shown in the app as Hệ thống → Phát hành.
var UATMode = os.Getenv("HUB_ENV") == "uat"

// uatPublicURL: UAT's own address. Its settings are a copy of Prod's, so the public address saved there (sign-in
// with Google / Microsoft, sign-up and mail links) would send people back to Prod (owner, 2026-10-28: "UAT … login
// gg xong tự quay về bản prod"); in UAT mode that address is always this one. The Đối soát app (Prod and its UAT,
// one address told apart by a cookie) signs in on doisoat.3rdvn.io.vn itself (owner, 2026-10-31: "login bằng gg hay
// ms là đều bay về app"); its callbacks must be registered with Google and Microsoft.
func uatPublicURL(saved string) string {
	if DoisoatApp && saved != "" {
		return "https://doisoat.3rdvn.io.vn"
	}
	if !UATMode || saved == "" {
		return saved
	}
	if v := os.Getenv("HUB_PUBLIC_URL"); v != "" {
		return v
	}
	return "https://uat-app.3rdvn.io.vn"
}

const (
	uatNotes      = "/opt/3rdvn-uat/data/promote-notes.json"
	uatRepo       = "/opt/3rdvn-affiliate-saas"
	uatPromoteLog = "/opt/3rdvn-uat/data/promote.log"
	uatRefreshLog = "/opt/3rdvn-uat/data/refresh.log"
)

// A job runs as its own systemd unit (3rdvn-uat-promote / 3rdvn-uat-refresh), outside this API: the refresh
// restarts the UAT API, which would otherwise take the job down with it. The scripts write their own log.
func uatUnitActive(job string) bool {
	return exec.Command("systemctl", "is-active", "--quiet", "3rdvn-uat-"+job+".service").Run() == nil
}

type buildInfo struct {
	Build   string   `json:"build"`
	Version string   `json:"version"`
	Date    string   `json:"date"`
	Notes   []string `json:"notes"`
}

func fetchBuild(url string) *buildInfo {
	c := &http.Client{Timeout: 3 * time.Second}
	res, err := c.Get(url)
	if err != nil {
		return nil
	}
	defer res.Body.Close()
	var b buildInfo
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&b) != nil {
		return nil
	}
	return &b
}

func tailFile(path string, n int) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return []string{}
	}
	lines := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

var versionRe = regexp.MustCompile(`^\d{1,3}\.\d{1,3}\.\d{1,4}$`)
