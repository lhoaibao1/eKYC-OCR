package server

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Comments and ratings on a campaign (owner, 2026-09-30). Anyone who can see the campaign may comment and reply;
// only members who joined it (accepted) may give stars, one rating each, so the catalog's stars are real.
// Authors delete their own comments; people who manage campaigns can delete any. Content lives in SQLite.

var commentsReady sync.Map

func (l *liteDB) ensureComments(ctx context.Context) error {
	if _, ok := commentsReady.Load(l.db); ok {
		return nil
	}
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS campaign_comment (
  id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, campaign_id TEXT NOT NULL, user_id TEXT NOT NULL,
  parent_id TEXT NOT NULL DEFAULT '', body TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS campaign_comment_by_campaign ON campaign_comment(campaign_id, created_at);
CREATE TABLE IF NOT EXISTS campaign_rating (
  campaign_id TEXT NOT NULL, user_id TEXT NOT NULL, tenant_id TEXT NOT NULL, stars INTEGER NOT NULL, updated_at INTEGER NOT NULL,
  PRIMARY KEY (campaign_id, user_id));`)
	if err == nil {
		commentsReady.Store(l.db, struct{}{})
	}
	return err
}

type ratingSummary struct {
	Avg   float64 `json:"avg"`
	Count int     `json:"count"`
}

// campaignRatings: average and count per campaign of this unit.
func (l *liteDB) campaignRatings(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]ratingSummary {
	out := map[uuid.UUID]ratingSummary{}
	if l.ensureComments(ctx) != nil {
		return out
	}
	rows, err := l.db.QueryContext(ctx, `SELECT campaign_id, AVG(stars), COUNT(*) FROM campaign_rating WHERE tenant_id = ? GROUP BY campaign_id`, tenant.String())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var r ratingSummary
		if rows.Scan(&id, &r.Avg, &r.Count) == nil {
			if u, err := uuid.Parse(id); err == nil {
				out[u] = r
			}
		}
	}
	return out
}

// commentCampaign checks the campaign belongs to this unit.
func (s *Server) commentCampaign(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	if !s.allow(w, r, "campaigns", "campaigns.read") {
		return uuid.Nil, false
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return uuid.Nil, false
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetCampaign(r.Context(), dbgen.GetCampaignParams{ID: id, TenantID: tenant}); err != nil || s.campaignHiddenFrom(r, id) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return uuid.Nil, false
	}
	if err := s.lite.ensureComments(r.Context()); err != nil {
		writeInternal(w, r, err)
		return uuid.Nil, false
	}
	return id, true
}

type commentView struct {
	ID        string `json:"id"`
	ParentID  string `json:"parent_id"`
	Body      string `json:"body"`
	CreatedAt int64  `json:"created_at"`
	Author    string `json:"author"`
	AvatarURL string `json:"avatar_url"`
	Stars     int    `json:"stars"` // the author's rating of this campaign, 0 if none
	Mine      bool   `json:"mine"`
	CanDelete bool   `json:"can_delete"`
}

func (s *Server) listComments(w http.ResponseWriter, r *http.Request) {
	id, ok := s.commentCampaign(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	me, _ := platformhttp.UserID(ctx)
	manage := s.can(r, "campaigns.manage")
	stars := map[string]int{}
	var sum, n int
	myStars := 0
	if rows, err := s.lite.db.QueryContext(ctx, `SELECT user_id, stars FROM campaign_rating WHERE campaign_id = ?`, id.String()); err == nil {
		for rows.Next() {
			var u string
			var st int
			if rows.Scan(&u, &st) == nil {
				stars[u] = st
				sum += st
				n++
				if u == me.String() {
					myStars = st
				}
			}
		}
		rows.Close()
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT id, parent_id, user_id, body, created_at FROM campaign_comment WHERE campaign_id = ? ORDER BY created_at LIMIT 500`, id.String())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	type raw struct {
		commentView
		user string
	}
	var list []raw
	userIDs := map[uuid.UUID]bool{}
	for rows.Next() {
		var c raw
		if rows.Scan(&c.ID, &c.ParentID, &c.user, &c.Body, &c.CreatedAt) == nil {
			list = append(list, c)
			if u, err := uuid.Parse(c.user); err == nil {
				userIDs[u] = true
			}
		}
	}
	rows.Close()
	names := map[string]string{}
	for u := range userIDs {
		if user, err := s.q.GetUserByID(ctx, u); err == nil {
			name := user.DisplayName
			if name == "" {
				name = user.Email[:strings.Index(user.Email, "@")]
			}
			names[u.String()] = name
		}
	}
	out := make([]commentView, 0, len(list))
	for _, c := range list {
		v := c.commentView
		v.Author = names[c.user]
		if v.Author == "" {
			v.Author = "Thành viên"
		}
		if u, err := uuid.Parse(c.user); err == nil {
			v.AvatarURL = s.avatarURL(u)
		}
		v.Stars = stars[c.user]
		v.Mine = c.user == me.String()
		v.CanDelete = v.Mine || manage
		out = append(out, v)
	}
	summary := ratingSummary{Count: n}
	if n > 0 {
		summary.Avg = float64(sum) / float64(n)
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"comments": out, "rating": summary, "my_stars": myStars, "can_rate": s.joinedCampaign(ctx, id)})
}

// joinedCampaign: the signed-in person is accepted on this campaign (the condition for giving stars).
func (s *Server) joinedCampaign(ctx context.Context, campaign uuid.UUID) bool {
	pub, ok := s.selfPublisher(ctx)
	if !ok {
		return false
	}
	tenant, _ := platformhttp.TenantID(ctx)
	m, err := s.q.GetMembershipPair(ctx, dbgen.GetMembershipPairParams{TenantID: tenant, CampaignID: campaign, PublisherID: pub})
	return err == nil && m.Status == "approved"
}

func (s *Server) postComment(w http.ResponseWriter, r *http.Request) {
	id, ok := s.commentCampaign(w, r)
	if !ok {
		return
	}
	var body struct {
		Body     string `json:"body"`
		ParentID string `json:"parent_id"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	text := strings.TrimSpace(body.Body)
	if text == "" || utf8.RuneCountInString(text) > 2000 {
		badRequest(w, r, "bình luận từ 1 đến 2000 ký tự")
		return
	}
	ctx := r.Context()
	me, _ := platformhttp.UserID(ctx)
	if !signupLimiter.allow("comment:"+me.String(), 10, time.Minute) {
		tooMany(w, r)
		return
	}
	if body.ParentID != "" { // replies attach to a top-level comment of the same campaign
		var parent, grand string
		err := s.lite.db.QueryRowContext(ctx, `SELECT campaign_id, parent_id FROM campaign_comment WHERE id = ?`, body.ParentID).Scan(&parent, &grand)
		if err != nil || parent != id.String() {
			badRequest(w, r, "bình luận gốc không còn")
			return
		}
		if grand != "" {
			body.ParentID = grand
		}
	}
	tenant, _ := platformhttp.TenantID(ctx)
	if body.ParentID != "" {
		var author string
		if s.lite.db.QueryRowContext(ctx, `SELECT user_id FROM campaign_comment WHERE id = ?`, body.ParentID).Scan(&author) == nil && author != me.String() {
			if au, err := uuid.Parse(author); err == nil {
				who := "Một thành viên"
				if u, err := s.q.GetUserByID(ctx, me); err == nil && u.DisplayName != "" {
					who = u.DisplayName
				}
				s.notifyUsers(tenant, "comment_reply", []uuid.UUID{au}, map[string]string{"nguoi_tra_loi": who, "noi_dung": text, "chien_dich": s.campaignLabel(ctx, tenant, id), "link": s.appBase(r) + "/campaigns/" + id.String()})
			}
		}
	}
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO campaign_comment(id, tenant_id, campaign_id, user_id, parent_id, body, created_at) VALUES (?,?,?,?,?,?,?)`,
		uuid.NewString(), tenant.String(), id.String(), me.String(), body.ParentID, text, time.Now().Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.listComments(w, r)
}

func (s *Server) deleteComment(w http.ResponseWriter, r *http.Request) {
	id, ok := s.commentCampaign(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	cid := chi.URLParam(r, "cid")
	var author string
	err := s.lite.db.QueryRowContext(ctx, `SELECT user_id FROM campaign_comment WHERE id = ? AND campaign_id = ?`, cid, id.String()).Scan(&author)
	if errors.Is(err, sql.ErrNoRows) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "comment not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	me, _ := platformhttp.UserID(ctx)
	if author != me.String() && !s.can(r, "campaigns.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ người viết hoặc quản trị mới xóa được")
		return
	}
	if _, err := s.lite.db.ExecContext(ctx, `DELETE FROM campaign_comment WHERE campaign_id = ? AND (id = ? OR parent_id = ?)`, id.String(), cid, cid); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.listComments(w, r)
}

// putRating: PUT /campaigns/{id}/rating {stars} — 1–5, or 0 to take it back. Joined members only.
func (s *Server) putRating(w http.ResponseWriter, r *http.Request) {
	id, ok := s.commentCampaign(w, r)
	if !ok {
		return
	}
	var body struct {
		Stars int `json:"stars"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.Stars < 0 || body.Stars > 5 {
		badRequest(w, r, "số sao từ 1 đến 5")
		return
	}
	ctx := r.Context()
	if !s.joinedCampaign(ctx, id) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "not_joined", "chỉ thành viên đã tham gia chiến dịch mới chấm sao được")
		return
	}
	me, _ := platformhttp.UserID(ctx)
	tenant, _ := platformhttp.TenantID(ctx)
	var err error
	if body.Stars == 0 {
		_, err = s.lite.db.ExecContext(ctx, `DELETE FROM campaign_rating WHERE campaign_id = ? AND user_id = ?`, id.String(), me.String())
	} else {
		_, err = s.lite.db.ExecContext(ctx, `INSERT INTO campaign_rating(campaign_id, user_id, tenant_id, stars, updated_at) VALUES (?,?,?,?,?)
ON CONFLICT(campaign_id, user_id) DO UPDATE SET stars = excluded.stars, updated_at = excluded.updated_at`, id.String(), me.String(), tenant.String(), body.Stars, time.Now().Unix())
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	s.listComments(w, r)
}
