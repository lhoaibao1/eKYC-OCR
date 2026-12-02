package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Tracking links (owner, 2026-10-03): kept in SQLite, not Postgres. A link belongs to whoever makes it — nobody
// picks a member; only Admin and Sale Admin may make one for someone else. A member keeps at most
// maxLinksPerCampaign working links per campaign (one per place they post: Facebook, a Zalo group, …), each with
// a name. Clicks stay in Postgres; clicks.tracking_link_id holds the SQLite link id (its foreign key is dropped).

const maxLinksPerCampaign = 4

type trackingLink struct {
	ID, TenantID, CampaignID, ProjectID, PublisherID uuid.UUID
	CreatedBy                                        string
	Code, Name, Status                               string
	Sub1, Sub2, Sub3, Sub4, Sub5                     string
	UtmSource, UtmMedium, UtmCampaign, UtmContent    string
	UtmTerm                                          string
	CreatedAt                                        int64
}

func (l *liteDB) ensureTrackingLinks(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS tracking_link (
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  campaign_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  publisher_id TEXT NOT NULL,
  created_by TEXT NOT NULL DEFAULT '',
  code TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'active',
  sub1 TEXT NOT NULL DEFAULT '', sub2 TEXT NOT NULL DEFAULT '', sub3 TEXT NOT NULL DEFAULT '', sub4 TEXT NOT NULL DEFAULT '', sub5 TEXT NOT NULL DEFAULT '',
  utm_source TEXT NOT NULL DEFAULT '', utm_medium TEXT NOT NULL DEFAULT '', utm_campaign TEXT NOT NULL DEFAULT '',
  utm_content TEXT NOT NULL DEFAULT '', utm_term TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS tracking_link_owner ON tracking_link (tenant_id, campaign_id, publisher_id);`)
	return err
}

const trackingLinkCols = `id, tenant_id, campaign_id, project_id, publisher_id, created_by, code, name, status, sub1, sub2, sub3, sub4, sub5,
utm_source, utm_medium, utm_campaign, utm_content, utm_term, created_at`

func scanTrackingLink(sc interface{ Scan(...any) error }) (trackingLink, error) {
	var t trackingLink
	var id, tenant, camp, project, pub string
	err := sc.Scan(&id, &tenant, &camp, &project, &pub, &t.CreatedBy, &t.Code, &t.Name, &t.Status, &t.Sub1, &t.Sub2, &t.Sub3, &t.Sub4, &t.Sub5,
		&t.UtmSource, &t.UtmMedium, &t.UtmCampaign, &t.UtmContent, &t.UtmTerm, &t.CreatedAt)
	if err != nil {
		return t, err
	}
	t.ID, t.TenantID, t.CampaignID, t.ProjectID, t.PublisherID = uuid.MustParse(id), uuid.MustParse(tenant), uuid.MustParse(camp), uuid.MustParse(project), uuid.MustParse(pub)
	return t, nil
}

func (l *liteDB) trackingLinkByCode(ctx context.Context, code string) (trackingLink, error) {
	if err := l.ensureTrackingLinks(ctx); err != nil {
		return trackingLink{}, err
	}
	return scanTrackingLink(l.db.QueryRowContext(ctx, `SELECT `+trackingLinkCols+` FROM tracking_link WHERE code = ?`, code))
}

func (l *liteDB) trackingLinks(ctx context.Context, tenant uuid.UUID) ([]trackingLink, error) {
	if err := l.ensureTrackingLinks(ctx); err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT `+trackingLinkCols+` FROM tracking_link WHERE tenant_id = ? ORDER BY created_at DESC`, tenant.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []trackingLink
	for rows.Next() {
		t, err := scanTrackingLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ensureClickLinkKey: clicks keep the SQLite link id, so the old foreign key to the Postgres table goes.
func (s *Server) ensureClickLinkKey(ctx context.Context) {
	_, _ = s.pool.Exec(ctx, `ALTER TABLE clicks DROP CONSTRAINT IF EXISTS clicks_tracking_link_id_fkey`)
	// migrations/0027: the query string each click arrived with (Đối soát → Nhật ký → Lượt click).
	_, _ = s.pool.Exec(ctx, `ALTER TABLE clicks ADD COLUMN IF NOT EXISTS raw_query text NOT NULL DEFAULT ''`)
}

// ownMember: the member record (publishers.id) of the signed-in person in this unit.
func (s *Server) ownMember(r *http.Request) (uuid.UUID, bool) {
	tenant, _ := platformhttp.TenantID(r.Context())
	uid, ok := platformhttp.UserID(r.Context())
	if !ok {
		return uuid.Nil, false
	}
	var pub uuid.UUID
	err := s.pool.QueryRow(r.Context(), `SELECT p.id FROM publishers p JOIN users u ON lower(u.email) = lower(p.email) WHERE p.tenant_id = $1 AND u.id = $2`, tenant, uid).Scan(&pub)
	return pub, err == nil
}

// makesLinksForOthers: Admin and Sale Admin may make a link in someone else's name.
func (s *Server) makesLinksForOthers(r *http.Request) bool {
	if platformhttp.PlatformRole(r.Context()) != "" {
		return true
	}
	member, ok := platformhttp.TenantUserID(r.Context())
	if !ok {
		return false
	}
	code := s.lite.memberRoleCode(r.Context(), member)
	return code == "admin" || code == "sale_admin"
}

func trackingLinkJSON(t trackingLink, base string) map[string]any {
	return map[string]any{
		"id": t.ID, "code": t.Code, "name": t.Name, "campaign_id": t.CampaignID, "publisher_id": t.PublisherID, "status": t.Status,
		"url": base + "/t/" + t.Code, "sub1": t.Sub1, "sub2": t.Sub2, "sub3": t.Sub3, "utm_source": t.UtmSource, "utm_medium": t.UtmMedium,
		"utm_campaign": t.UtmCampaign, "utm_content": t.UtmContent, "utm_term": t.UtmTerm, "created_at": time.Unix(t.CreatedAt, 0).UTC(),
	}
}

// POST /tracking-links {campaign_id, name, sub…, utm…, publisher_id (Admin / Sale Admin only)}
func (s *Server) createTrackingLink(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "tracking", "tracking.manage") {
		return
	}
	var body linkInput
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	code, msg, t := s.makeTrackingLink(r, body)
	switch {
	case code == http.StatusInternalServerError:
		writeInternal(w, r, errors.New(msg))
		return
	case code != http.StatusCreated:
		platformhttp.WriteError(w, r, code, map[int]string{http.StatusBadRequest: "bad_request", http.StatusNotFound: "not_found", http.StatusForbidden: "not_joined", http.StatusConflict: "link_limit"}[code], msg)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, trackingLinkJSON(t, s.domainBases(r)["link"]))
}

type linkInput struct {
	CampaignID  uuid.UUID `json:"campaign_id"`
	PublisherID string    `json:"publisher_id"`
	Name        string    `json:"name"`
	Sub1        string    `json:"sub1"`
	Sub2        string    `json:"sub2"`
	Sub3        string    `json:"sub3"`
	Sub4        string    `json:"sub4"`
	Sub5        string    `json:"sub5"`
	UTMSource   string    `json:"utm_source"`
	UTMMedium   string    `json:"utm_medium"`
	UTMCampaign string    `json:"utm_campaign"`
	UTMContent  string    `json:"utm_content"`
	UTMTerm     string    `json:"utm_term"`
}

// makeTrackingLink does the work of createTrackingLink for the signed-in person — (status, message, link).
func (s *Server) makeTrackingLink(r *http.Request, body linkInput) (int, string, trackingLink) {
	var t trackingLink
	ctx := r.Context()
	tenantID, _ := platformhttp.TenantID(ctx)
	camp, err := s.q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: body.CampaignID, TenantID: tenantID})
	// Hidden from HUB: no new links; the links made before keep working (owner, 2026-12-02).
	if err != nil || !s.dataScope(r).Campaign(camp.ID) || s.campaignHiddenFrom(r, camp.ID) {
		return http.StatusNotFound, "Không có chiến dịch này", t
	}
	if !campaignOpen(camp, time.Now()) {
		return http.StatusConflict, "Chiến dịch đang tạm dừng hoặc đã hết hạn, chưa tạo được link mới", t
	}
	// Whose link: always the person making it, unless Admin / Sale Admin names someone.
	pubID, ok := s.ownMember(r)
	if other := strings.TrimSpace(body.PublisherID); other != "" && s.makesLinksForOthers(r) {
		if pubID, err = uuid.Parse(other); err != nil {
			return http.StatusBadRequest, "invalid member", t
		}
		ok = true
	}
	if !ok {
		return http.StatusBadRequest, "Tài khoản chưa có hồ sơ thành viên nên chưa tạo được link", t
	}
	pub, err := s.q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: pubID, TenantID: tenantID})
	if err != nil || pub.Status != "approved" {
		return http.StatusBadRequest, "Tài khoản chưa được duyệt (định danh) nên chưa tạo được link", t
	}
	// A link needs the member registered and accepted on the campaign, whatever its eligibility (owner, 2026-09-30).
	// Admin / Sale Admin making the link enrol the member themselves (owner, 2026-10-03: no error for "Tạo hộ").
	if s.makesLinksForOthers(r) {
		if _, err := s.q.UpsertMembership(ctx, dbgen.UpsertMembershipParams{TenantID: tenantID, CampaignID: camp.ID, PublisherID: pub.ID, Status: "approved"}); err != nil {
			return http.StatusInternalServerError, err.Error(), t
		}
	}
	mem, err := s.q.GetMembershipPair(ctx, dbgen.GetMembershipPairParams{TenantID: tenantID, CampaignID: camp.ID, PublisherID: pub.ID})
	if isNotFound(err) || (err == nil && mem.Status != "approved") {
		return http.StatusForbidden, "Chưa đăng ký hoặc chưa được duyệt tham gia chiến dịch này", t
	}
	if err != nil {
		return http.StatusInternalServerError, err.Error(), t
	}
	if err := s.lite.ensureTrackingLinks(ctx); err != nil {
		return http.StatusInternalServerError, err.Error(), t
	}
	var active int
	_ = s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM tracking_link WHERE tenant_id = ? AND campaign_id = ? AND publisher_id = ? AND status = 'active'`,
		tenantID.String(), camp.ID.String(), pub.ID.String()).Scan(&active)
	if active >= maxLinksPerCampaign {
		return http.StatusConflict, "Mỗi chiến dịch tối đa 4 link đang chạy. Tắt bớt một link cũ rồi tạo lại.", t
	}
	// No made-up "Link 1, Link 2…" names (owner, 2026-10-11).
	name := strings.TrimSpace(body.Name)
	if len([]rune(name)) > 60 {
		return http.StatusBadRequest, "Tên link tối đa 60 ký tự", t
	}
	uid, _ := platformhttp.UserID(ctx)
	clean := func(v string) string { return trim(strings.TrimSpace(v), 200) }
	t = trackingLink{
		ID: uuid.New(), TenantID: tenantID, CampaignID: camp.ID, ProjectID: camp.ProjectID, PublisherID: pub.ID, CreatedBy: uid.String(),
		Name: name, Status: "active", Sub1: clean(body.Sub1), Sub2: clean(body.Sub2), Sub3: clean(body.Sub3), Sub4: clean(body.Sub4), Sub5: clean(body.Sub5),
		UtmSource: clean(body.UTMSource), UtmMedium: clean(body.UTMMedium), UtmCampaign: clean(body.UTMCampaign), UtmContent: clean(body.UTMContent),
		UtmTerm: clean(body.UTMTerm), CreatedAt: time.Now().Unix(),
	}
	for range 5 {
		if t.Code, err = newCode(); err != nil {
			return http.StatusInternalServerError, err.Error(), t
		}
		_, err = s.lite.db.ExecContext(ctx, `INSERT INTO tracking_link (`+trackingLinkCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			t.ID.String(), t.TenantID.String(), t.CampaignID.String(), t.ProjectID.String(), t.PublisherID.String(), t.CreatedBy, t.Code, t.Name, t.Status,
			t.Sub1, t.Sub2, t.Sub3, t.Sub4, t.Sub5, t.UtmSource, t.UtmMedium, t.UtmCampaign, t.UtmContent, t.UtmTerm, t.CreatedAt)
		if err == nil || !strings.Contains(err.Error(), "UNIQUE") {
			break
		}
	}
	if err != nil {
		return http.StatusInternalServerError, err.Error(), t
	}
	return http.StatusCreated, "", t
}

// GET /tracking-links — the links in the person's reach (their own; a manager's team; everything for the unit).
func (s *Server) listTrackingLinks(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "tracking", "tracking.manage") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	links, err := s.lite.trackingLinks(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	scope := s.dataScope(r)
	base := s.domainBases(r)["link"]
	own, _ := s.ownMember(r)
	out := make([]map[string]any, 0, len(links))
	for _, t := range links {
		if scope.Publisher(t.PublisherID) {
			row := trackingLinkJSON(t, base)
			row["mine"] = t.PublisherID == own
			out = append(out, row)
		}
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// PUT /tracking-links/{id} {status, name?} — the owner of the link, or whoever can see it and makes links for others.
func (s *Server) setTrackingLinkStatus(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "tracking", "tracking.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Status string  `json:"status"`
		Name   *string `json:"name"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || (body.Status != "active" && body.Status != "inactive") {
		badRequest(w, r, "status must be active or inactive")
		return
	}
	ctx := r.Context()
	tenantID, _ := platformhttp.TenantID(ctx)
	if err := s.lite.ensureTrackingLinks(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	t, err := scanTrackingLink(s.lite.db.QueryRowContext(ctx, `SELECT `+trackingLinkCols+` FROM tracking_link WHERE id = ? AND tenant_id = ?`, id.String(), tenantID.String()))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !s.dataScope(r).Publisher(t.PublisherID)) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "tracking link not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if own, _ := s.ownMember(r); own != t.PublisherID && !s.makesLinksForOthers(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "Chỉ người tạo link được bật / tắt link")
		return
	}
	if body.Status == "active" && t.Status != "active" {
		var active int
		_ = s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM tracking_link WHERE tenant_id = ? AND campaign_id = ? AND publisher_id = ? AND status = 'active'`,
			tenantID.String(), t.CampaignID.String(), t.PublisherID.String()).Scan(&active)
		if active >= maxLinksPerCampaign {
			platformhttp.WriteError(w, r, http.StatusConflict, "link_limit", "Mỗi chiến dịch tối đa 4 link đang chạy. Tắt bớt một link trước.")
			return
		}
	}
	t.Status = body.Status
	if body.Name != nil {
		if n := strings.TrimSpace(*body.Name); n != "" && len([]rune(n)) <= 60 {
			t.Name = n
		}
	}
	if _, err := s.lite.db.ExecContext(ctx, `UPDATE tracking_link SET status = ?, name = ? WHERE id = ?`, t.Status, t.Name, t.ID.String()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, trackingLinkJSON(t, s.domainBases(r)["link"]))
}

// memberCodeOf: the RD code of a member record ("" when the member has no login yet).
func (s *Server) memberCodeOf(ctx context.Context, tenant, publisher uuid.UUID) string {
	var member uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tu.id FROM publishers p JOIN users u ON lower(u.email) = lower(p.email) JOIN tenant_users tu ON tu.user_id = u.id AND tu.tenant_id = p.tenant_id WHERE p.tenant_id = $1 AND p.id = $2`, tenant, publisher).Scan(&member); err != nil {
		return ""
	}
	var code string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT rd FROM member_number WHERE tenant_user_id = ?`, member.String()).Scan(&code)
	return code
}
