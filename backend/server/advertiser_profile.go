package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Advertiser profile (owner, 2026-10-01): the partner's company, address, the AM on their side and how to reach
// them, the company logo, and the API key for connecting to the partner — all in SQLite. The API key is stored
// encrypted (same key file as the eKYC photos) and never sent back; only its last four characters are shown.

var advProfileReady sync.Map

func (l *liteDB) ensureAdvertiserProfile(ctx context.Context) error {
	if _, ok := advProfileReady.Load(l.db); ok {
		return nil
	}
	_, err := l.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS advertiser_profile (
  advertiser_id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL,
  company_name TEXT NOT NULL DEFAULT '', tax_code TEXT NOT NULL DEFAULT '', address TEXT NOT NULL DEFAULT '', website TEXT NOT NULL DEFAULT '',
  am_name TEXT NOT NULL DEFAULT '', am_phone TEXT NOT NULL DEFAULT '', am_email TEXT NOT NULL DEFAULT '', am_zalo TEXT NOT NULL DEFAULT '',
  logo_url TEXT NOT NULL DEFAULT '', api_url TEXT NOT NULL DEFAULT '', api_key BLOB, api_key_tail TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '', updated_at INTEGER NOT NULL DEFAULT 0)`)
	if err != nil {
		return err
	}
	// Added later: the partner's account id (pub_id …) and how the key is sent.
	// …and the list of the partner's AMs (owner, 2026-10-22: "advertiser thường có 2-3 người AM hỗ trợ"), JSON.
	for _, col := range []string{"api_pub_id", "api_auth", "ams"} {
		var n int
		_ = l.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('advertiser_profile') WHERE name = ?`, col).Scan(&n)
		if n == 0 {
			if _, err := l.db.ExecContext(ctx, `ALTER TABLE advertiser_profile ADD COLUMN `+col+` TEXT NOT NULL DEFAULT ''`); err != nil {
				return err
			}
		}
	}
	advProfileReady.Store(l.db, struct{}{})
	return nil
}

// apiAuthModes: how a partner expects the key (shown in the form; used by a future sync).
var apiAuthModes = map[string]bool{"": true, "query:token": true, "query:token_private": true, "query:api-key": true, "header:x-api-key": true, "header:authorization-token": true, "header:authorization-bearer": true, "unknown": true}

type advertiserProfile struct {
	CompanyName string         `json:"company_name"`
	TaxCode     string         `json:"tax_code"`
	Address     string         `json:"address"`
	Website     string         `json:"website"`
	AMName      string         `json:"am_name"`
	AMPhone     string         `json:"am_phone"`
	AMEmail     string         `json:"am_email"`
	AMZalo      string         `json:"am_zalo"`
	LogoURL     string         `json:"logo_url"`
	APIURL      string         `json:"api_url"`
	APIPubID    string         `json:"api_pub_id"`
	APIAuth     string         `json:"api_auth"`
	HasAPIKey   bool           `json:"has_api_key"`
	APIKeyTail  string         `json:"api_key_tail"`
	Note        string         `json:"note"`
	AMs         []advertiserAM `json:"ams"`
}

// advertiserAM: one AM on the partner's side. The first one is also kept in am_name … am_zalo.
type advertiserAM struct {
	Name  string `json:"name"`
	Role  string `json:"role"`
	Phone string `json:"phone"`
	Email string `json:"email"`
	Zalo  string `json:"zalo"`
}

// amList: the stored list, or the single AM saved before the list existed.
func amList(raw string, p advertiserProfile) []advertiserAM {
	var list []advertiserAM
	if raw != "" && json.Unmarshal([]byte(raw), &list) == nil && len(list) > 0 {
		return list
	}
	if p.AMName != "" || p.AMPhone != "" || p.AMEmail != "" || p.AMZalo != "" {
		return []advertiserAM{{Name: p.AMName, Phone: p.AMPhone, Email: p.AMEmail, Zalo: p.AMZalo}}
	}
	return []advertiserAM{}
}

func (s *Server) advertiserProfiles(ctx context.Context, tenant uuid.UUID) map[string]advertiserProfile {
	out := map[string]advertiserProfile{}
	if s.lite.ensureAdvertiserProfile(ctx) != nil {
		return out
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT advertiser_id, company_name, tax_code, address, website, am_name, am_phone, am_email, am_zalo, logo_url, api_url, api_pub_id, api_auth, api_key IS NOT NULL AND length(api_key) > 0, api_key_tail, note, ams FROM advertiser_profile WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var p advertiserProfile
		var ams string
		if rows.Scan(&id, &p.CompanyName, &p.TaxCode, &p.Address, &p.Website, &p.AMName, &p.AMPhone, &p.AMEmail, &p.AMZalo, &p.LogoURL, &p.APIURL, &p.APIPubID, &p.APIAuth, &p.HasAPIKey, &p.APIKeyTail, &p.Note, &ams) == nil {
			p.AMs = amList(ams, p)
			out[id] = p
		}
	}
	return out
}

// advertiserFor checks {id} belongs to this unit.
func (s *Server) advertiserFor(w http.ResponseWriter, r *http.Request, perm string) (uuid.UUID, bool) {
	if !s.allow(w, r, "advertisers", perm) {
		return uuid.Nil, false
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return uuid.Nil, false
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetAdvertiser(r.Context(), dbgen.GetAdvertiserParams{ID: id, TenantID: tenant}); err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "advertiser not found")
		return uuid.Nil, false
	}
	if err := s.lite.ensureAdvertiserProfile(r.Context()); err != nil {
		writeInternal(w, r, err)
		return uuid.Nil, false
	}
	return id, true
}

func (s *Server) getAdvertiserProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := s.advertiserFor(w, r, "advertisers.read")
	if !ok {
		return
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	p := s.advertiserProfiles(r.Context(), tenant)[id.String()]
	if !s.can(r, "advertisers.manage") { // people who only read do not learn anything about the connection
		p.APIURL, p.APIPubID, p.APIAuth, p.HasAPIKey, p.APIKeyTail = "", "", "", false, ""
	}
	platformhttp.WriteData(w, http.StatusOK, p)
}

// putAdvertiserProfile: PUT /advertisers/{id}/profile — text fields; api_key "" keeps it, clear_api_key removes it.
func (s *Server) putAdvertiserProfile(w http.ResponseWriter, r *http.Request) {
	id, ok := s.advertiserFor(w, r, "advertisers.manage")
	if !ok {
		return
	}
	var body struct {
		advertiserProfile
		APIKey      string `json:"api_key"`
		ClearAPIKey bool   `json:"clear_api_key"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	p := body.advertiserProfile
	fields := []*string{&p.CompanyName, &p.TaxCode, &p.Address, &p.Website, &p.AMName, &p.AMPhone, &p.AMEmail, &p.AMZalo, &p.APIURL, &p.APIPubID, &p.Note}
	if !apiAuthModes[p.APIAuth] {
		badRequest(w, r, "cách gửi API key không hợp lệ")
		return
	}
	for _, f := range fields {
		*f = strings.TrimSpace(*f)
		if utf8.RuneCountInString(*f) > 500 {
			badRequest(w, r, "mỗi ô tối đa 500 ký tự")
			return
		}
	}
	// The AM list wins over the single fields; empty rows are dropped, at most 10.
	ams := make([]advertiserAM, 0, len(p.AMs))
	for _, a := range p.AMs {
		for _, f := range []*string{&a.Name, &a.Role, &a.Phone, &a.Email, &a.Zalo} {
			*f = strings.TrimSpace(*f)
			if utf8.RuneCountInString(*f) > 200 {
				badRequest(w, r, "thông tin AM tối đa 200 ký tự mỗi ô")
				return
			}
		}
		if a.Name == "" && a.Phone == "" && a.Email == "" && a.Zalo == "" {
			continue
		}
		if a.Email != "" {
			if _, ok := validSignupEmail(a.Email); !ok {
				badRequest(w, r, "email AM không hợp lệ: "+a.Email)
				return
			}
		}
		ams = append(ams, a)
	}
	if len(ams) > 10 {
		badRequest(w, r, "tối đa 10 AM")
		return
	}
	if p.AMs != nil {
		p.AMName, p.AMPhone, p.AMEmail, p.AMZalo = "", "", "", ""
		if len(ams) > 0 {
			p.AMName, p.AMPhone, p.AMEmail, p.AMZalo = ams[0].Name, ams[0].Phone, ams[0].Email, ams[0].Zalo
		}
	} else if p.AMName != "" || p.AMPhone != "" || p.AMEmail != "" || p.AMZalo != "" {
		ams = []advertiserAM{{Name: p.AMName, Phone: p.AMPhone, Email: p.AMEmail, Zalo: p.AMZalo}}
	}
	if p.AMEmail != "" {
		if _, ok := validSignupEmail(p.AMEmail); !ok {
			badRequest(w, r, "email AM không hợp lệ")
			return
		}
	}
	amsJSON, _ := json.Marshal(ams)
	for _, u := range []string{p.Website, p.APIURL} {
		if u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			badRequest(w, r, "website / địa chỉ API phải bắt đầu bằng http(s)://")
			return
		}
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO advertiser_profile(advertiser_id, tenant_id, company_name, tax_code, address, website, am_name, am_phone, am_email, am_zalo, api_url, api_pub_id, api_auth, note, ams, updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(advertiser_id) DO UPDATE SET company_name = excluded.company_name, tax_code = excluded.tax_code, address = excluded.address, website = excluded.website,
  am_name = excluded.am_name, am_phone = excluded.am_phone, am_email = excluded.am_email, am_zalo = excluded.am_zalo, api_url = excluded.api_url, api_pub_id = excluded.api_pub_id, api_auth = excluded.api_auth, note = excluded.note, ams = excluded.ams, updated_at = excluded.updated_at`,
		id.String(), tenant.String(), p.CompanyName, p.TaxCode, p.Address, p.Website, p.AMName, p.AMPhone, p.AMEmail, p.AMZalo, p.APIURL, p.APIPubID, p.APIAuth, p.Note, string(amsJSON), time.Now().Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	key := strings.TrimSpace(body.APIKey)
	switch {
	case body.ClearAPIKey:
		_, _ = s.lite.db.ExecContext(ctx, `UPDATE advertiser_profile SET api_key = NULL, api_key_tail = '' WHERE advertiser_id = ?`, id.String())
		_, _ = s.pool.Exec(ctx, `UPDATE advertisers SET integration_status = 'unconfigured', updated_at = now() WHERE id = $1 AND tenant_id = $2`, id, tenant)
	case key != "":
		if len(key) > 2000 {
			badRequest(w, r, "API key quá dài")
			return
		}
		sealed, err := s.sealSecret([]byte(key))
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		tail := key
		if len(tail) > 4 {
			tail = tail[len(tail)-4:]
		}
		if _, err := s.lite.db.ExecContext(ctx, `UPDATE advertiser_profile SET api_key = ?, api_key_tail = ? WHERE advertiser_id = ?`, sealed, tail, id.String()); err != nil {
			writeInternal(w, r, err)
			return
		}
		_, _ = s.pool.Exec(ctx, `UPDATE advertisers SET integration_status = 'configured', updated_at = now() WHERE id = $1 AND tenant_id = $2`, id, tenant)
	}
	s.getAdvertiserProfile(w, r)
}

// advertiserAPIKey returns the stored key (for a future sync with the partner's API).
func (s *Server) advertiserAPIKey(ctx context.Context, advertiser uuid.UUID) (string, error) {
	if err := s.lite.ensureAdvertiserProfile(ctx); err != nil {
		return "", err
	}
	var blob []byte
	err := s.lite.db.QueryRowContext(ctx, `SELECT api_key FROM advertiser_profile WHERE advertiser_id = ?`, advertiser.String()).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) || len(blob) == 0 {
		return "", errors.New("no api key")
	}
	if err != nil {
		return "", err
	}
	key, err := s.openSecret(blob)
	return string(key), err
}

// uploadAdvertiserLogo: POST /advertisers/{id}/logo (multipart "file"); DELETE removes it. The plain background is
// cleared like the app's own logos.
func (s *Server) uploadAdvertiserLogo(w http.ResponseWriter, r *http.Request) {
	id, ok := s.advertiserFor(w, r, "advertisers.manage")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	if r.Method == http.MethodDelete {
		_, _ = s.lite.db.ExecContext(ctx, `UPDATE advertiser_profile SET logo_url = '' WHERE advertiser_id = ?`, id.String())
		s.getAdvertiserProfile(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, brandMaxBytes+64<<10)
	if err := r.ParseMultipartForm(brandMaxBytes); err != nil {
		badRequest(w, r, "ảnh tối đa 5 MB")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		badRequest(w, r, "file is required")
		return
	}
	defer file.Close()
	buf, err := io.ReadAll(io.LimitReader(file, brandMaxBytes+1))
	if err != nil || len(buf) == 0 || len(buf) > brandMaxBytes {
		badRequest(w, r, "ảnh tối đa 5 MB")
		return
	}
	ext := sniffImage(buf)
	if ext != "png" && ext != "jpg" && ext != "gif" {
		badRequest(w, r, "chỉ nhận png, jpeg, gif")
		return
	}
	if ext != "gif" { // a GIF keeps its frames
		if next, ok := removeLogoBackground(buf); ok {
			buf, ext = next, "png"
		}
	}
	if next, nextExt, ok := fitImage(buf, ext, 512); ok {
		buf, ext = next, nextExt
	}
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	name := hex.EncodeToString(raw[:]) + "." + ext
	dir := s.brandDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.putFile(ctx, areaBrand, name, buf, 0o640); err != nil {
		writeInternal(w, r, err)
		return
	}
	url := "/api/v1/brand-assets/" + name
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO advertiser_profile(advertiser_id, tenant_id, logo_url, updated_at) VALUES (?,?,?,?)
ON CONFLICT(advertiser_id) DO UPDATE SET logo_url = excluded.logo_url, updated_at = excluded.updated_at`, id.String(), tenant.String(), url, time.Now().Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.getAdvertiserProfile(w, r)
}

// deleteAdvertiser: DELETE /advertisers/{id}. An advertiser that still has projects (and so campaigns, clicks or
// orders) cannot be deleted — that history is money; set it to "disabled" instead. One without projects goes,
// together with its profile and logo reference.
func (s *Server) deleteAdvertiser(w http.ResponseWriter, r *http.Request) {
	id, ok := s.advertiserFor(w, r, "advertisers.manage")
	if !ok {
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	var projects int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM projects WHERE advertiser_id = $1 AND tenant_id = $2`, id, tenant).Scan(&projects)
	if projects > 0 {
		platformhttp.WriteError(w, r, http.StatusConflict, "has_projects", "Advertiser này còn dự án nên không xóa được — chuyển trạng thái sang Tạm ngưng thay vì xóa")
		return
	}
	actor, _ := platformhttp.UserID(ctx)
	var name string
	_ = s.pool.QueryRow(ctx, `SELECT name FROM advertisers WHERE id = $1 AND tenant_id = $2`, id, tenant).Scan(&name)
	if _, err := s.pool.Exec(ctx, `DELETE FROM advertisers WHERE id = $1 AND tenant_id = $2`, id, tenant); err != nil {
		writeInternal(w, r, err)
		return
	}
	_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM advertiser_profile WHERE advertiser_id = ?`, id.String())
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{TenantID: tenant, ActorUserID: pgUUID(actor), Action: "advertiser.delete", Target: name, Metadata: "{}", RequestID: platformhttp.RequestID(ctx)})
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"deleted": true})
}
