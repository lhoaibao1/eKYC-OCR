package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Domains (owner, 2026-10-01): which addresses the install hands out.
//   - link: tracking links Publishers share (https://<link>/t/<code>)
//   - postback: where partners report orders and call the API (one or two)
//   - endpoint: reserved for later use
// Each kind has one main domain, used when the app builds an address. Pointing a domain at this server (DNS,
// HTTPS certificate, web server) is done outside the app; the check button tells whether it already reaches here.

type domainEntry struct {
	Host    string `json:"host"`
	Primary bool   `json:"primary"`
	Note    string `json:"note"`
}

type domainConfig struct {
	Link     []domainEntry `json:"link"`
	Postback []domainEntry `json:"postback"`
	Endpoint []domainEntry `json:"endpoint"`
}

const domainsSetting = "domains"
const domainProbeSetting = "domain_probe"

var hostRe = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

// cleanHost accepts "https://go.3rdvn.io.vn/" and keeps "go.3rdvn.io.vn".
func cleanHost(raw string) string {
	h := strings.ToLower(strings.TrimSpace(raw))
	h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
	if i := strings.IndexAny(h, "/?#"); i >= 0 {
		h = h[:i]
	}
	return strings.TrimSuffix(h, ".")
}

func cleanDomainList(in []domainEntry, max int) ([]domainEntry, string) {
	out := make([]domainEntry, 0, len(in))
	seen := map[string]bool{}
	primary := -1
	for _, d := range in {
		d.Host = cleanHost(d.Host)
		d.Note = strings.TrimSpace(d.Note)
		if d.Host == "" {
			continue
		}
		if !hostRe.MatchString(d.Host) {
			return nil, "Tên miền không hợp lệ: " + d.Host
		}
		if seen[d.Host] {
			continue
		}
		if len([]rune(d.Note)) > 80 {
			d.Note = string([]rune(d.Note)[:80])
		}
		seen[d.Host] = true
		if d.Primary && primary < 0 {
			primary = len(out)
		}
		d.Primary = false
		out = append(out, d)
	}
	if len(out) > max {
		return nil, "Quá nhiều tên miền trong một nhóm"
	}
	if len(out) > 0 {
		if primary < 0 {
			primary = 0
		}
		out[primary].Primary = true
	}
	return out, ""
}

func (s *Server) domainConfig(ctx context.Context, tenant uuid.UUID) domainConfig {
	var c domainConfig
	if raw, _ := s.lite.TenantSetting(ctx, tenant, domainsSetting); raw != "" {
		_ = json.Unmarshal([]byte(raw), &c)
	}
	return c
}

func primaryHost(list []domainEntry) string {
	for _, d := range list {
		if d.Primary {
			return d.Host
		}
	}
	return ""
}

// domainBases: the addresses the app builds links with; the app's own address when a kind has no domain yet.
func (s *Server) domainBases(r *http.Request) map[string]string {
	c := s.domainConfig(r.Context(), s.tenantOf(r))
	app := strings.TrimSuffix(s.appBase(r), "/")
	base := func(list []domainEntry) string {
		if h := primaryHost(list); h != "" {
			return "https://" + h
		}
		return app
	}
	link := base(c.Link)
	if UATMode && r.Host != "" {
		// UAT carries Prod's domain settings (go.3rdvn.io.vn), so its links opened the Prod API and failed with
		// "tracking link not found" (owner, 2026-11-06). UAT links use UAT's own address.
		link = "https://" + r.Host
	}
	return map[string]string{"app": app, "link": link, "postback": base(c.Postback), "endpoint": base(c.Endpoint)}
}

// getDomains: GET /tenant/domain-config — every member gets the bases (the link page needs them); settings.manage
// also gets the lists.
func (s *Server) getDomains(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"bases": s.domainBases(r)}
	if s.can(r, "settings.manage") {
		out["config"] = s.domainConfig(r.Context(), s.tenantOf(r))
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) putDomains(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body domainConfig
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	var clean domainConfig
	var msg string
	if clean.Link, msg = cleanDomainList(body.Link, 10); msg != "" {
		badRequest(w, r, msg)
		return
	}
	if clean.Postback, msg = cleanDomainList(body.Postback, 5); msg != "" {
		badRequest(w, r, msg)
		return
	}
	if clean.Endpoint, msg = cleanDomainList(body.Endpoint, 5); msg != "" {
		badRequest(w, r, msg)
		return
	}
	b, _ := json.Marshal(clean)
	if err := s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), domainsSetting, string(b)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"bases": s.domainBases(r), "config": clean})
}

// domainProbeID is a random value only this install knows; a domain that answers with it points here.
func (s *Server) domainProbeID(ctx context.Context) string {
	v, _ := s.lite.TenantSetting(ctx, uuid.Nil, domainProbeSetting)
	if v != "" {
		return v
	}
	var b [12]byte
	_, _ = rand.Read(b[:])
	v = hex.EncodeToString(b[:])
	_ = s.lite.SaveTenantSetting(ctx, uuid.Nil, domainProbeSetting, v)
	return v
}

// domainProbe: GET /domain-probe (public) — answers the check below.
func (s *Server) domainProbe(w http.ResponseWriter, r *http.Request) {
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"install": s.domainProbeID(r.Context())})
}

// checkDomain: POST /tenant/domain-config/check {host} — does https://host reach this install?
func (s *Server) checkDomain(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Host string `json:"host"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	host := cleanHost(body.Host)
	if !hostRe.MatchString(host) {
		badRequest(w, r, "Tên miền không hợp lệ")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	res := map[string]any{"host": host, "dns": false, "https": false, "here": false, "message": ""}
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		res["message"] = "Chưa trỏ DNS: tên miền chưa có địa chỉ IP."
		platformhttp.WriteData(w, http.StatusOK, res)
		return
	}
	res["dns"] = true
	ips := make([]string, 0, len(addrs))
	for _, a := range addrs {
		ips = append(ips, a.IP.String())
	}
	res["ips"] = ips
	// Only public addresses are fetched (the check must not become a way to reach internal services).
	client := &http.Client{
		Timeout: 8 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			h, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ipAddrs, err := net.DefaultResolver.LookupIPAddr(ctx, h)
			if err != nil {
				return nil, err
			}
			for _, a := range ipAddrs {
				if a.IP.IsLoopback() || a.IP.IsPrivate() || a.IP.IsLinkLocalUnicast() || a.IP.IsUnspecified() {
					continue
				}
				return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, net.JoinHostPort(a.IP.String(), port))
			}
			return nil, errors.New("no public address")
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+"/api/v1/domain-probe", nil)
	resp, err := client.Do(req)
	if err != nil {
		res["message"] = "DNS đã trỏ nhưng chưa mở được HTTPS (chưa có chứng chỉ, hoặc máy chủ web chưa nhận tên miền này)."
		platformhttp.WriteData(w, http.StatusOK, res)
		return
	}
	defer resp.Body.Close()
	res["https"] = true
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var probe struct {
		Data struct {
			Install string `json:"install"`
		} `json:"data"`
	}
	if resp.StatusCode == http.StatusOK && json.Unmarshal(raw, &probe) == nil && probe.Data.Install == s.domainProbeID(r.Context()) {
		res["here"] = true
		res["message"] = "Tên miền đã chạy về hệ thống này."
	} else {
		res["message"] = "HTTPS mở được nhưng tên miền đang trỏ tới máy chủ khác, hoặc máy chủ web chưa chuyển tên miền này vào hệ thống."
	}
	platformhttp.WriteData(w, http.StatusOK, res)
}
