package server

import (
	"context"
	"database/sql"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Sự đồng ý xử lý dữ liệu cá nhân (owner, 2026-11-15: "ok xử đi" on the consent gap). Nghị định 356/2025/NĐ-CP
// Điều 6: consent must be provable (who, when, to what), never set by default, given per purpose, and the person is
// told when data is sensitive. So every consent is a row here — person, purpose, the legal text's version, time, IP,
// browser, where it was given — and the screens that ask use unticked boxes:
//   - "dieu_khoan": Điều khoản sử dụng + Chính sách bảo vệ dữ liệu cá nhân, asked once per text version on a page
//     of its own (/account/consent) before anything else in the app (tenant context consent_required);
//   - "sinh_trac":  face photos and card images, asked on the eKYC site before submitting (form field consent=1);
//   - "ngan_hang":  bank account details, asked where the account is typed in (body consent_bank).
// All behind the release item "dong_y_du_lieu"; while it is off nothing is asked or refused.

const (
	consentTerms     = "dieu_khoan"
	consentBiometric = "sinh_trac"
	consentBank      = "ngan_hang"
	consentFeature   = "dong_y_du_lieu"
)

// consentVersion: the legal texts' date; a new date asks everyone again for "dieu_khoan".
var consentVersion = legalUpdated

var consentTableOnce sync.Once

func (s *Server) ensureConsentTable(ctx context.Context) error {
	var err error
	consentTableOnce.Do(func() {
		_, err = s.lite.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS data_consent (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id TEXT NOT NULL,
  purpose TEXT NOT NULL,
  version TEXT NOT NULL,
  accepted_at INTEGER NOT NULL,
  ip TEXT NOT NULL DEFAULT '',
  user_agent TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL DEFAULT '',
  withdrawn_at INTEGER
);
CREATE INDEX IF NOT EXISTS data_consent_user ON data_consent(user_id, purpose);`)
		if err != nil {
			consentTableOnce = sync.Once{}
		}
	})
	return err
}

// hasConsent: the person's latest consent for purpose stands (not withdrawn); for the terms it must be the current
// version. A storage error counts as "has it" so a hiccup never locks anyone out.
func (s *Server) hasConsent(ctx context.Context, uid uuid.UUID, purpose string) bool {
	if err := s.ensureConsentTable(ctx); err != nil {
		return true
	}
	var version string
	var withdrawn sql.NullInt64
	err := s.lite.db.QueryRowContext(ctx, `SELECT version, withdrawn_at FROM data_consent WHERE user_id = ? AND purpose = ? ORDER BY id DESC LIMIT 1`, uid.String(), purpose).Scan(&version, &withdrawn)
	switch {
	case err == sql.ErrNoRows:
		return false
	case err != nil:
		return true
	}
	if withdrawn.Valid {
		return false
	}
	return purpose != consentTerms || version == consentVersion
}

func (s *Server) recordConsent(r *http.Request, uid uuid.UUID, purpose, source string) error {
	ctx := r.Context()
	if err := s.ensureConsentTable(ctx); err != nil {
		return err
	}
	_, err := s.lite.db.ExecContext(ctx, `INSERT INTO data_consent(user_id, purpose, version, accepted_at, ip, user_agent, source) VALUES (?,?,?,?,?,?,?)`,
		uid.String(), purpose, consentVersion, time.Now().Unix(), platformhttp.ClientIP(r), trim(r.UserAgent(), 300), source)
	return err
}

// consentRequired: the terms page must be agreed before the app opens (tenant context).
func (s *Server) consentRequired(r *http.Request) bool {
	// The Đối soát app is the company's own staff tool (and its release items are all on): no member gate there.
	uid, ok := platformhttp.UserID(r.Context())
	return ok && !DoisoatApp && s.featureOn(r.Context(), consentFeature) && !s.hasConsent(r.Context(), uid, consentTerms)
}

// needConsent: the feature is on and the person has not given this consent yet.
func (s *Server) needConsent(ctx context.Context, uid uuid.UUID, purpose string) bool {
	return s.featureOn(ctx, consentFeature) && !s.hasConsent(ctx, uid, purpose)
}

type consentRow struct {
	Purpose    string `json:"purpose"`
	Version    string `json:"version"`
	AcceptedAt string `json:"accepted_at"`
	Source     string `json:"source"`
	Withdrawn  string `json:"withdrawn_at,omitempty"`
}

// GET /account/consents — the person's own consents and which are still needed.
func (s *Server) myConsents(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	items := []consentRow{}
	if err := s.ensureConsentTable(r.Context()); err == nil {
		rows, err := s.lite.db.QueryContext(r.Context(), `SELECT purpose, version, accepted_at, source, withdrawn_at FROM data_consent WHERE user_id = ? ORDER BY id DESC LIMIT 50`, uid.String())
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var c consentRow
				var at int64
				var wd sql.NullInt64
				if rows.Scan(&c.Purpose, &c.Version, &at, &c.Source, &wd) == nil {
					c.AcceptedAt = time.Unix(at, 0).UTC().Format(time.RFC3339)
					if wd.Valid {
						c.Withdrawn = time.Unix(wd.Int64, 0).UTC().Format(time.RFC3339)
					}
					items = append(items, c)
				}
			}
		}
	}
	need := []string{}
	for _, p := range []string{consentTerms, consentBiometric, consentBank} {
		if s.needConsent(r.Context(), uid, p) {
			need = append(need, p)
		}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"version": consentVersion, "need": need, "items": items})
}

// POST /account/consents {purpose} — agreeing on the consent page (only the terms are given this way; the other two
// come with the data they cover).
func (s *Server) giveConsent(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	var body struct {
		Purpose string `json:"purpose"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.Purpose != consentTerms {
		badRequest(w, r, "unknown consent")
		return
	}
	if err := s.recordConsent(r, uid, consentTerms, "trang_dong_y"); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.myConsents(w, r)
}
