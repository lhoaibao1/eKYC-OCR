package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Nhật ký định danh & hợp đồng (owner, 2026-12-10: "eKYC và Hợp đồng là cài đặt và config luôn á m ơi … cài đặt xem
// log rồi này kia chứ?"). Every eKYC and contract event writes one audit row through idLog (actions kyc.*, ekyc.*,
// contract.*; target = the person's login id for eKYC, the member record id for contracts; actor = whoever acted,
// admin or the member). The metadata is small and never holds OTP codes, links or tokens, file bytes or CCCD numbers
// (a contract number carries the CCCD, so it is never logged either).
//
// GET /tenant/identity-log lists them, newest first, paged, with filters (q = member name / code / email, kind =
// ekyc | contract, action, from / to = YYYY-MM-DD in Vietnam time, member = a login or member record id). Events from
// before the log existed are derived from the rows already kept (kyc_request, kyc_exempt, contract_doc) and marked
// legacy ("từ dữ liệu cũ"); only those older than the first logged event are derived, so nothing shows twice. The same
// code runs on HUB and on Admin (Admin imports HUB's audit_logs and those tables).

// idLogHere: this process keeps the log. Admin (the shadow copy) does not: everything it does takes effect on HUB,
// whose rows come back with the import — a row written on Admin too would show twice (shadow_hub_commands.go).
var idLogHere = func() bool { return true }

// idLog writes one event; tenant / actor default to the request's. Best effort: a failed write never fails the action.
func (s *Server) idLog(ctx context.Context, tenant, actor uuid.UUID, action string, target uuid.UUID, meta map[string]any) {
	if !idLogHere() {
		return
	}
	if tenant == uuid.Nil {
		tenant, _ = platformhttp.TenantID(ctx)
	}
	if actor == uuid.Nil {
		actor, _ = platformhttp.UserID(ctx)
	}
	if tenant == uuid.Nil {
		return
	}
	raw := "{}"
	if len(meta) > 0 {
		if b, err := json.Marshal(meta); err == nil {
			raw = string(b)
		}
	}
	t := ""
	if target != uuid.Nil {
		t = target.String()
	}
	if err := s.q.InsertTenantAudit(context.WithoutCancel(ctx), dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: action, Target: t, Metadata: raw,
		RequestID: platformhttp.RequestID(ctx),
	}); err != nil && s.log != nil {
		s.log.Warn("identity log", "action", action, "err", err.Error())
	}
}

type idLogMember struct {
	UserID      string `json:"user_id,omitempty"`
	PublisherID string `json:"publisher_id,omitempty"`
	Name        string `json:"name"`
	Code        string `json:"code"`
	Email       string `json:"email"`
}

type idLogEvent struct {
	ID     string         `json:"id"`
	At     time.Time      `json:"at"`
	Action string         `json:"action"`
	Kind   string         `json:"kind"`
	Legacy bool           `json:"legacy,omitempty"`
	Member *idLogMember   `json:"member,omitempty"`
	Actor  string         `json:"actor"`
	Meta   map[string]any `json:"meta,omitempty"`
	target string
	actor  string // the actor's user id (or a name kept by old rows)
}

func idLogKind(action string) string {
	if strings.HasPrefix(action, "contract.") {
		return "contract"
	}
	return "ekyc"
}

// idLogMaxRows: the most audit rows read per request (the unit's whole history is far below this).
const idLogMaxRows = 20000

// identityMembers: every person of the unit, by login id and by member record id.
func (s *Server) identityMembers(ctx context.Context, tenant uuid.UUID) (map[string]*idLogMember, error) {
	out := map[string]*idLogMember{}
	codes := s.memberCodes(ctx, tenant)
	rows, err := s.pool.Query(ctx, `SELECT u.id, u.email, u.display_name, tu.id, coalesce(p.id::text, ''), coalesce(p.name, '')
		FROM tenant_users tu JOIN users u ON u.id = tu.user_id
		LEFT JOIN publishers p ON p.tenant_id = tu.tenant_id AND lower(p.email) = lower(u.email)
		WHERE tu.tenant_id = $1`, tenant)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid, member uuid.UUID
		var email, display, pub, pname string
		if err := rows.Scan(&uid, &email, &display, &member, &pub, &pname); err != nil {
			rows.Close()
			return nil, err
		}
		m := &idLogMember{UserID: uid.String(), PublisherID: pub, Name: display, Code: codes[member], Email: email}
		if m.Name == "" {
			m.Name = pname
		}
		out[m.UserID] = m
		if pub != "" {
			out[pub] = m
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.pool.Query(ctx, `SELECT id, name, email FROM publishers WHERE tenant_id = $1`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var name, email string
		if err := rows.Scan(&id, &name, &email); err != nil {
			return nil, err
		}
		if _, ok := out[id.String()]; !ok {
			out[id.String()] = &idLogMember{PublisherID: id.String(), Name: name, Email: email}
		}
	}
	return out, rows.Err()
}

// identityLogEvents: the logged events and the derived older ones, newest first.
func (s *Server) identityLogEvents(ctx context.Context, tenant uuid.UUID) ([]idLogEvent, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, created_at, action, target, metadata, coalesce(actor_user_id::text, '')
		FROM audit_logs WHERE tenant_id = $1 AND (action LIKE 'kyc.%' OR action LIKE 'ekyc.%' OR action LIKE 'contract.%')
		ORDER BY created_at DESC LIMIT $2`, tenant, idLogMaxRows)
	if err != nil {
		return nil, err
	}
	var out []idLogEvent
	first := time.Time{}
	for rows.Next() {
		var id int64
		var at time.Time
		var e idLogEvent
		var meta string
		if err := rows.Scan(&id, &at, &e.Action, &e.target, &meta, &e.actor); err != nil {
			rows.Close()
			return nil, err
		}
		e.ID, e.At, e.Kind = strconv.FormatInt(id, 10), at.UTC(), idLogKind(e.Action)
		if meta != "" && meta != "{}" {
			_ = json.Unmarshal([]byte(meta), &e.Meta)
		}
		if first.IsZero() || at.Before(first) {
			first = at
		}
		out = append(out, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	old, err := s.identityLegacy(ctx, tenant, first)
	if err != nil {
		return nil, err
	}
	out = append(out, old...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

// identityLegacy derives the events kept before the log began (all of them when nothing is logged yet).
func (s *Server) identityLegacy(ctx context.Context, tenant uuid.UUID, before time.Time) ([]idLogEvent, error) {
	var out []idLogEvent
	add := func(id string, at int64, action, target, actor string, meta map[string]any) {
		if at <= 0 {
			return
		}
		t := time.Unix(at, 0).UTC()
		if !before.IsZero() && !t.Before(before.Truncate(time.Second)) { // old rows keep whole seconds
			return
		}
		out = append(out, idLogEvent{ID: "old:" + id, At: t, Action: action, Kind: idLogKind(action), Legacy: true, Meta: meta, target: target, actor: actor})
	}
	if err := s.lite.ensureKYC(ctx); err != nil {
		return nil, err
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT user_id, status, note, submitted_at, reviewed_by, reviewed_at FROM kyc_request WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid, status, note, by string
		var sub, rev int64
		if err := rows.Scan(&uid, &status, &note, &sub, &by, &rev); err != nil {
			rows.Close()
			return nil, err
		}
		add("kyc:s:"+uid, sub, "kyc.submitted", uid, uid, nil)
		switch status {
		case "approved":
			add("kyc:r:"+uid, rev, "kyc.approved", uid, by, nil)
		case "rejected":
			add("kyc:r:"+uid, rev, "kyc.rejected", uid, by, map[string]any{"note": note})
		case "requested":
			add("kyc:q:"+uid, rev, "kyc.requested", uid, by, map[string]any{"note": note})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.lite.ensureKYCExempt(ctx); err != nil {
		return nil, err
	}
	rows, err = s.lite.db.QueryContext(ctx, `SELECT user_id, granted_by, granted_at, note FROM kyc_exempt WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var uid, by, note string
		var at int64
		if err := rows.Scan(&uid, &by, &at, &note); err != nil {
			rows.Close()
			return nil, err
		}
		add("exempt:"+uid, at, "kyc.exempt_on", uid, by, map[string]any{"note": note})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.lite.ensureContracts(ctx); err != nil {
		return nil, err
	}
	rows, err = s.lite.db.QueryContext(ctx, `SELECT id, publisher_id, version, status, requested_at, requested_by, signed_at, ip, device,
		closed_at, closed_by, close_reason, approved_at, approved_by, company_file_name FROM contract_doc WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, pub, status, reqBy, ip, device, closedBy, reason, apprBy, file string
		var version int
		var reqAt, signAt, closeAt, apprAt int64
		if err := rows.Scan(&id, &pub, &version, &status, &reqAt, &reqBy, &signAt, &ip, &device, &closeAt, &closedBy, &reason, &apprAt, &apprBy, &file); err != nil {
			return nil, err
		}
		v := map[string]any{"version": version}
		add("c:q:"+id, reqAt, "contract.requested", pub, reqBy, v)
		add("c:s:"+id, signAt, "contract.signed", pub, "", map[string]any{"version": version, "ip": ip, "device": device})
		add("c:a:"+id, apprAt, "contract.approved", pub, apprBy, map[string]any{"version": version, "file": file})
		switch status {
		case "cancelled":
			add("c:c:"+id, closeAt, "contract.cancelled", pub, closedBy, v)
		case "void":
			add("c:c:"+id, closeAt, "contract.reissued", pub, closedBy, map[string]any{"version": version, "reason": reason})
		}
	}
	return out, rows.Err()
}

// GET /tenant/identity-log — see the top of the file.
func (s *Server) identityLog(w http.ResponseWriter, r *http.Request) {
	if !(s.can(r, "settings.manage") || s.can(r, "publishers.manage")) || !s.dataScope(r).All {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "Chỉ quản trị đơn vị xem được nhật ký định danh và hợp đồng")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	qv := r.URL.Query()
	offset, _ := strconv.Atoi(qv.Get("offset"))
	limit, _ := strconv.Atoi(qv.Get("limit"))
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var from, to time.Time
	if v := qv.Get("from"); v != "" {
		t, err := time.ParseInLocation("2006-01-02", v, vnLocation())
		if err != nil {
			badRequest(w, r, "ngày không hợp lệ")
			return
		}
		from = t
	}
	if v := qv.Get("to"); v != "" {
		t, err := time.ParseInLocation("2006-01-02", v, vnLocation())
		if err != nil {
			badRequest(w, r, "ngày không hợp lệ")
			return
		}
		to = t.AddDate(0, 0, 1)
	}
	kind, action, member := qv.Get("kind"), qv.Get("action"), qv.Get("member")
	q := strings.ToLower(strings.TrimSpace(qv.Get("q")))
	members, err := s.identityMembers(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	events, err := s.identityLogEvents(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var who *idLogMember
	if member != "" {
		who = members[member]
		if who == nil {
			platformhttp.WriteData(w, http.StatusOK, map[string]any{"items": []idLogEvent{}, "total": 0})
			return
		}
	}
	names := map[string]string{}
	actorName := func(a string) string {
		if a == "" {
			return ""
		}
		if n, ok := names[a]; ok {
			return n
		}
		n := a // old rows keep a name
		if id, err := uuid.Parse(a); err == nil {
			n = ""
			if m := members[id.String()]; m != nil {
				n = m.Name
			}
			if n == "" {
				if u, err := s.q.GetUserByID(ctx, id); err == nil {
					n = u.DisplayName
					if n == "" {
						n = u.Email
					}
				}
			}
		}
		names[a] = n
		return n
	}
	items := []idLogEvent{}
	total := 0
	for _, e := range events {
		if (kind != "" && e.Kind != kind) || (action != "" && e.Action != action) ||
			(!from.IsZero() && e.At.Before(from)) || (!to.IsZero() && !e.At.Before(to)) {
			continue
		}
		m := members[e.target]
		if who != nil && m != who {
			continue
		}
		if q != "" && (m == nil || !(strings.Contains(strings.ToLower(m.Name), q) || strings.Contains(strings.ToLower(m.Code), q) || strings.Contains(strings.ToLower(m.Email), q))) {
			continue
		}
		total++
		if total <= offset || len(items) >= limit {
			continue
		}
		e.Member = m
		if e.actor == "" && e.Legacy && m != nil { // a signature: the member did it
			e.Actor = m.Name
		} else {
			e.Actor = actorName(e.actor)
		}
		items = append(items, e)
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"items": items, "total": total})
}
