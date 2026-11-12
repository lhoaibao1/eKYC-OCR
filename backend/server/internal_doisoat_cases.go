package server

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// GET /internal/doisoat/v1/cases?updated_since=&cursor=&limit= — the read side of the separate Đối soát app
// (docs/DOISOAT_TACH_RIENG.md §5). Called after the internal guard (bearer token + loopback): there is no user
// session, so no s.allow/s.can/s.dataScope here; it serves the unit's single tenant. Read-only. Same case set as the
// current Đối soát report (status approved|paid). Publishers appear by id and name only — never bank, mail, phone.

const (
	idCasesDefaultLimit = 200
	idCasesMaxLimit     = 500
)

// idCasesSQL: $1 tenant, $2 updated_since (timestamptz, NULL = none), $3 cursor updated_at (NULL = first page),
// $4 cursor id, $5 limit+1 (one extra row tells whether another page exists), $6 projects left out (Mời CTV: the HUB's
// own orders, no partner — they are paid through the member statements). Order is always (updated_at, id).
const idCasesSQL = `
SELECT c.id, COALESCE(c.external_order_id, ''), c.campaign_id, upper(cp.slug), cp.name,
  pr.id, pr.name, COALESCE(a.name, ''), pr.advertiser_id,
  c.publisher_id, COALESCE(p.name, ''),
  c.status, COALESCE(c.sale_amount, 0)::bigint, COALESCE(c.advertiser_payout, 0)::bigint,
  c.created_at, c.approved_at, c.updated_at, COALESCE(c.metadata, '{}'),
  asg.assigned_at, asg.from_publisher, asg.to_publisher, COALESCE(asg.n, 0)
FROM conversions c
JOIN campaigns cp ON cp.id = c.campaign_id AND cp.tenant_id = c.tenant_id
JOIN projects pr ON pr.id = c.project_id AND pr.tenant_id = c.tenant_id
LEFT JOIN advertisers a ON a.id = pr.advertiser_id
LEFT JOIN publishers p ON p.id = c.publisher_id
LEFT JOIN LATERAL (
  SELECT x.assigned_at, x.from_publisher, x.to_publisher, count(*) OVER () AS n
  FROM conversion_assignments x WHERE x.conversion_id = c.id
  ORDER BY x.assigned_at DESC, x.id DESC LIMIT 1
) asg ON true
WHERE c.tenant_id = $1 AND c.status IN ('approved', 'paid') AND NOT (c.project_id = ANY($6::uuid[]))
  AND ($2::timestamptz IS NULL OR c.updated_at >= $2::timestamptz)
  AND ($3::timestamptz IS NULL OR (c.updated_at, c.id) > ($3::timestamptz, $4::uuid))
ORDER BY c.updated_at, c.id
LIMIT $5`

// idCaseRow is one scanned row.
type idCaseRow struct {
	ID                         uuid.UUID
	Order                      string
	CampaignID                 uuid.UUID
	CampaignCode, CampaignName string
	ProjectID                  uuid.UUID
	ProjectName, PartnerName   string
	PartnerID                  *uuid.UUID
	PublisherID                *uuid.UUID
	PublisherName              string
	Status                     string
	SaleAmount, AdvertiserPay  int64
	CreatedAt                  time.Time
	ApprovedAt                 *time.Time
	UpdatedAt                  time.Time
	Metadata                   string
	AssignedAt                 *time.Time
	AssignFrom, AssignTo       *uuid.UUID
	AssignCount                int64
}

// idCasesParams: validated query.
type idCasesParams struct {
	Since     *time.Time
	CursorAt  *time.Time
	CursorID  uuid.UUID
	Limit     int
	HasCursor bool
}

var errIDCases = errors.New("invalid cursor")

func idCursorSum(ts, id string) string {
	h := sha256.Sum256([]byte("idcases|" + ts + "|" + id))
	return hex.EncodeToString(h[:6])
}

// idCursorEncode: opaque cursor = base64url("<updated_at RFC3339Nano UTC>|<id>|<checksum>").
func idCursorEncode(at time.Time, id uuid.UUID) string {
	ts := at.UTC().Format(time.RFC3339Nano)
	return base64.RawURLEncoding.EncodeToString([]byte(ts + "|" + id.String() + "|" + idCursorSum(ts, id.String())))
}

func idCursorDecode(c string) (time.Time, uuid.UUID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, uuid.Nil, errIDCases
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 3 || parts[2] != idCursorSum(parts[0], parts[1]) {
		return time.Time{}, uuid.Nil, errIDCases
	}
	at, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, uuid.Nil, errIDCases
	}
	id, err := uuid.Parse(parts[1])
	if err != nil {
		return time.Time{}, uuid.Nil, errIDCases
	}
	return at.UTC(), id, nil
}

// idCasesParse validates updated_since / cursor / limit; any problem is a 400 message.
func idCasesParse(r *http.Request) (idCasesParams, string) {
	q := r.URL.Query()
	p := idCasesParams{Limit: idCasesDefaultLimit}
	if v := q.Get("limit"); v != "" || q.Has("limit") {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > idCasesMaxLimit {
			return p, "limit phải từ 1 đến 500"
		}
		p.Limit = n
	}
	if v := q.Get("updated_since"); v != "" || q.Has("updated_since") {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return p, "updated_since phải là RFC3339"
		}
		t = t.UTC()
		p.Since = &t
	}
	if v := q.Get("cursor"); v != "" || q.Has("cursor") {
		at, id, err := idCursorDecode(v)
		if err != nil {
			return p, "cursor không hợp lệ"
		}
		p.CursorAt, p.CursorID, p.HasCursor = &at, id, true
	}
	return p, ""
}

func idOptTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func idOptUUID(u *uuid.UUID) any {
	if u == nil {
		return nil
	}
	return u.String()
}

// idCaseJSON maps a row to the wire shape. Money is int64 đồng. No publisher contact or bank fields exist here.
func idCaseJSON(x idCaseRow) map[string]any {
	params := metadataParams(x.Metadata)
	item := map[string]any{
		"id": x.ID.String(), "order": x.Order,
		"campaign_id": x.CampaignID.String(), "campaign_code": x.CampaignCode, "campaign_name": x.CampaignName,
		"project_id": x.ProjectID.String(), "project_name": x.ProjectName,
		"partner": x.PartnerName, "partner_id": idOptUUID(x.PartnerID),
		"publisher_id": idOptUUID(x.PublisherID), "publisher_name": x.PublisherName,
		"status": x.Status, "biz_status": params["_biz_status"], "manual": params["manual"] == "1",
		"sale_amount": x.SaleAmount, "advertiser_payout": x.AdvertiserPay,
		"order_at": x.CreatedAt.UTC().Format(time.RFC3339Nano), "approved_at": idOptTime(x.ApprovedAt),
		// The current report's "Ngày giải ngân" is approved_at; sent under both names so Đối soát need not guess.
		"disbursed_at": idOptTime(x.ApprovedAt),
		"updated_at":   x.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
	item["assignment"] = map[string]any{"count": x.AssignCount, "last_at": idOptTime(x.AssignedAt),
		"from_publisher_id": idOptUUID(x.AssignFrom), "to_publisher_id": idOptUUID(x.AssignTo)}
	return item
}

// idCasesPage turns up to limit+1 rows into the response body (pure).
func idCasesPage(rows []idCaseRow, limit int, now time.Time) map[string]any {
	var next any
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		next = idCursorEncode(last.UpdatedAt, last.ID)
	}
	cases := make([]map[string]any, 0, len(rows))
	for _, x := range rows {
		cases = append(cases, idCaseJSON(x))
	}
	return map[string]any{"cases": cases, "next_cursor": next, "server_time": now.UTC().Format(time.RFC3339)}
}

// idTenant: the context tenant if a guard set one, else the unit's only tenant.
func (s *Server) idTenant(ctx context.Context, r *http.Request) (uuid.UUID, error) {
	if t := s.tenantOf(r); t != uuid.Nil {
		return t, nil
	}
	var t uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT id FROM tenants ORDER BY id LIMIT 1`).Scan(&t)
	return t, err
}

func (s *Server) idCases(w http.ResponseWriter, r *http.Request) {
	p, msg := idCasesParse(r)
	if msg != "" {
		badRequest(w, r, msg)
		return
	}
	ctx := r.Context()
	tenant, err := s.idTenant(ctx, r)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	s.ensureCaseAssignments(ctx) // existing idempotent first-use schema; the LATERAL join needs the table
	now := time.Now()
	rows, err := s.pool.Query(ctx, idCasesSQL, tenant, p.Since, p.CursorAt, p.CursorID, p.Limit+1, s.referralProjects(ctx, tenant))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	var list []idCaseRow
	for rows.Next() {
		var x idCaseRow
		if err := rows.Scan(&x.ID, &x.Order, &x.CampaignID, &x.CampaignCode, &x.CampaignName, &x.ProjectID, &x.ProjectName, &x.PartnerName, &x.PartnerID,
			&x.PublisherID, &x.PublisherName, &x.Status, &x.SaleAmount, &x.AdvertiserPay, &x.CreatedAt, &x.ApprovedAt, &x.UpdatedAt, &x.Metadata,
			&x.AssignedAt, &x.AssignFrom, &x.AssignTo, &x.AssignCount); err != nil {
			writeInternal(w, r, err)
			return
		}
		list = append(list, x)
	}
	if err := rows.Err(); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, idCasesPage(list, p.Limit, now))
}
