package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// memberView: GET /publishers/{id}/profile — everything about the person behind a member record, for the
// member page: numbers, role, line and groups, contact, identity and payment details, the login (status, sign-in
// methods, last sign-in), eKYC (photos only for Admin / Sale Admin) and the access history.
func (s *Server) memberView(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "publishers", "publishers.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tenantID, _ := platformhttp.TenantID(ctx)
	row, err := s.q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: id, TenantID: tenantID})
	if isNotFound(err) || (err == nil && !s.dataScope(r).Publisher(row.ID)) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	item := publisherJSON(row)
	profiles, err := s.memberProfiles(ctx, []uuid.UUID{row.ID})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	applyProfile(item, profiles[row.ID])
	s.enrichMembers(ctx, tenantID, []dbgen.Publisher{row}, []map[string]any{item})
	item["no_tax"] = s.lite.noTaxMembers(ctx, tenantID)[row.ID]
	out := map[string]any{"member": item, "login": nil, "kyc": nil, "access": []accessRow{}, "can_review": false}

	var user dbgen.User
	var joined time.Time
	err = s.pool.QueryRow(ctx, `SELECT u.id, tu.created_at FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND u.email = $2`, tenantID, row.Email).Scan(&user.ID, &joined)
	if err == nil {
		user, err = s.q.GetUserByID(ctx, user.ID)
	}
	if err != nil { // a member record without a login
		platformhttp.WriteData(w, http.StatusOK, out)
		return
	}
	login := map[string]any{"user_id": user.ID, "email": user.Email, "display_name": user.DisplayName, "status": user.Status, "joined_at": joined, "methods": []string{}, "avatar_url": s.avatarURL(user.ID)}
	if user.PasswordHash != "" {
		login["methods"] = []string{"password"}
	}
	if ids, err := s.lite.UserIdentities(ctx, user.ID); err == nil {
		methods := login["methods"].([]string)
		for _, i := range ids {
			methods = append(methods, i.Provider)
		}
		login["methods"] = methods
	}
	var last time.Time
	if s.pool.QueryRow(ctx, `SELECT created_at FROM access_log WHERE user_id = $1 AND event = 'login' ORDER BY created_at DESC LIMIT 1`, user.ID).Scan(&last) == nil {
		login["last_login_at"] = last
	}
	var seen time.Time
	if s.pool.QueryRow(ctx, `SELECT created_at FROM access_log WHERE user_id = $1 ORDER BY created_at DESC LIMIT 1`, user.ID).Scan(&seen) == nil {
		login["last_seen_at"] = seen
	}
	out["login"] = login
	out["kyc_exempt"] = s.lite.kycExempt(ctx, user.ID)
	if k, found, err := s.lite.KYC(ctx, user.ID); err == nil {
		if found || k.Status != "" {
			out["kyc"] = k
		}
	}
	// Photos, review and the access history: Admin / Sale Admin, and managers who may edit this member.
	review := s.can(r, "publishers.manage") && s.dataScope(r).All
	out["can_review"] = review
	if s.can(r, "publishers.manage") {
		if list, err := s.accessHistory(ctx, user.ID, 300); err == nil {
			out["access"] = list
		}
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// requestKYC: POST /kyc/{userID}/request {note} — Admin / Sale Admin ask a member to (re)do eKYC. They are
// sent to the eKYC step on their next page, with the note shown.
func (s *Server) requestKYC(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.kycSubject(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	s.lite.clearKYCExempt(ctx, uid) // asking for eKYC ends an exemption
	var body struct {
		Note string `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body.Note = strings.TrimSpace(body.Note)
	if len(body.Note) > 500 {
		badRequest(w, r, "note is too long")
		return
	}
	k, err := s.askKYCAgain(r, uid, body.Note)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, k)
}

// askKYCAgain sends the person back to the eKYC step with the note and tells them (the exemption is ended by the
// caller first); requestKYC and Admin's changes applied on HUB (admin_apply.go) share it.
func (s *Server) askKYCAgain(r *http.Request, uid uuid.UUID, note string) (kycRecord, error) {
	ctx := r.Context()
	if err := s.lite.ensureKYC(ctx); err != nil {
		return kycRecord{}, err
	}
	tenant, _ := platformhttp.TenantID(ctx)
	actor, _ := platformhttp.UserID(ctx)
	_, err := s.lite.db.ExecContext(ctx, `
INSERT INTO kyc_request (user_id, tenant_id, status, id_number, full_name, front_file, back_file, note, submitted_at, reviewed_by, reviewed_at)
VALUES (?,?,'requested','','','','',?,0,?,?)
ON CONFLICT(user_id) DO UPDATE SET status = 'requested', note = excluded.note, reviewed_by = excluded.reviewed_by, reviewed_at = excluded.reviewed_at`,
		uid.String(), tenant.String(), note, actor.String(), time.Now().Unix())
	if err != nil {
		return kycRecord{}, err
	}
	s.idLog(ctx, tenant, actor, "kyc.requested", uid, map[string]any{"note": note}) // identity_log.go
	k, _, _ := s.lite.KYC(ctx, uid)
	s.notifyUsers(tenant, "kyc_requested", []uuid.UUID{uid}, map[string]string{"ly_do": note, "link": s.appBase(r)})
	return k, nil
}
