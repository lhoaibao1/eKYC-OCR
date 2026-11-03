package server

import (
	"context"
	"database/sql"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Industries are the rail above the campaign catalog. Admins own the list; a campaign points at one by
// name (campaign_offer.category), so a rename carries over to its campaigns and a delete clears them.

const catalogIndustryMax = 40

var industryIconRE = regexp.MustCompile(`^[a-z][a-z0-9-]{0,29}$`)

type catalogIndustry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
}

func (l *liteDB) ensureIndustry(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS catalog_industry (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  name TEXT NOT NULL,
  icon TEXT NOT NULL DEFAULT '',
  position INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  UNIQUE (tenant_id, name)
);`)
	return err
}

func (l *liteDB) Industries(ctx context.Context, tenant uuid.UUID) ([]catalogIndustry, error) {
	if err := l.ensureIndustry(ctx); err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT id, name, icon FROM catalog_industry WHERE tenant_id = ? ORDER BY position, created_at`, tenant.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []catalogIndustry{}
	for rows.Next() {
		var it catalogIndustry
		if err := rows.Scan(&it.ID, &it.Name, &it.Icon); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

type industryBody struct {
	Name string `json:"name"`
	Icon string `json:"icon"`
}

func (b industryBody) cleaned() (industryBody, error) {
	b.Name = strings.Join(strings.Fields(b.Name), " ")
	b.Icon = strings.TrimSpace(b.Icon)
	if b.Name == "" || utf8.RuneCountInString(b.Name) > 80 {
		return b, errString("name is required and at most 80 characters")
	}
	if b.Icon != "" && !industryIconRE.MatchString(b.Icon) {
		return b, errString("invalid icon")
	}
	return b, nil
}

func (s *Server) industryTenant(r *http.Request) uuid.UUID {
	tenantID, _ := platformhttp.TenantID(r.Context())
	return tenantID
}

func (s *Server) writeIndustries(w http.ResponseWriter, r *http.Request, status int) {
	out, err := s.lite.Industries(r.Context(), s.industryTenant(r))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, status, out)
}

func (s *Server) listIndustries(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.read") {
		return
	}
	s.writeIndustries(w, r, http.StatusOK)
}

func (s *Server) createIndustry(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	var body industryBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body, err := body.cleaned()
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	tenant := s.industryTenant(r)
	ctx := r.Context()
	if err := s.lite.ensureIndustry(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	var count, next int
	if err := s.lite.db.QueryRowContext(ctx, `SELECT count(*), COALESCE(max(position), -1) + 1 FROM catalog_industry WHERE tenant_id = ?`, tenant.String()).Scan(&count, &next); err != nil {
		writeInternal(w, r, err)
		return
	}
	if count >= catalogIndustryMax {
		badRequest(w, r, "at most 40 industries")
		return
	}
	_, err = s.lite.db.ExecContext(ctx, `INSERT INTO catalog_industry(id, tenant_id, name, icon, position, created_at) VALUES (?,?,?,?,?,?)`,
		uuid.NewString(), tenant.String(), body.Name, body.Icon, next, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "industry already exists")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeIndustries(w, r, http.StatusCreated)
}

func (s *Server) updateIndustry(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	var body industryBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body, err := body.cleaned()
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	tenant := s.industryTenant(r).String()
	id := chi.URLParam(r, "iid")
	ctx := r.Context()
	if err := s.lite.ensureIndustry(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.ensureOffer(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	tx, err := s.lite.db.BeginTx(ctx, nil)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback()
	var old string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM catalog_industry WHERE id = ? AND tenant_id = ?`, id, tenant).Scan(&old); err == sql.ErrNoRows {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "industry not found")
		return
	} else if err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `UPDATE catalog_industry SET name = ?, icon = ? WHERE id = ? AND tenant_id = ?`, body.Name, body.Icon, id, tenant); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "industry already exists")
			return
		}
		writeInternal(w, r, err)
		return
	}
	if old != body.Name {
		if _, err := tx.ExecContext(ctx, `UPDATE campaign_offer SET category = ? WHERE tenant_id = ? AND category = ?`, body.Name, tenant, old); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeIndustries(w, r, http.StatusOK)
}

func (s *Server) deleteIndustry(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	tenant := s.industryTenant(r).String()
	id := chi.URLParam(r, "iid")
	ctx := r.Context()
	if err := s.lite.ensureIndustry(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.ensureOffer(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	tx, err := s.lite.db.BeginTx(ctx, nil)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback()
	var name string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM catalog_industry WHERE id = ? AND tenant_id = ?`, id, tenant).Scan(&name); err == sql.ErrNoRows {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "industry not found")
		return
	} else if err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM catalog_industry WHERE id = ? AND tenant_id = ?`, id, tenant); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := tx.ExecContext(ctx, `UPDATE campaign_offer SET category = '' WHERE tenant_id = ? AND category = ?`, tenant, name); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeIndustries(w, r, http.StatusOK)
}

func (s *Server) orderIndustries(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	var body struct {
		IDs []string `json:"ids"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || len(body.IDs) > catalogIndustryMax {
		badRequest(w, r, "invalid order")
		return
	}
	tenant := s.industryTenant(r).String()
	ctx := r.Context()
	if err := s.lite.ensureIndustry(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	tx, err := s.lite.db.BeginTx(ctx, nil)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback()
	for i, id := range body.IDs {
		if _, err := tx.ExecContext(ctx, `UPDATE catalog_industry SET position = ? WHERE id = ? AND tenant_id = ?`, i, id, tenant); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeIndustries(w, r, http.StatusOK)
}
