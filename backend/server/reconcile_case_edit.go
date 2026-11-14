package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	"github.com/3rdvn/affiliate-saas/backend/internal/conversion"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Sửa case trong tab Conversion của app Đối soát (owner, 2026-11-13: "mục đích t làm cái conversion để thay đổi thông
// tin nếu cần mà sao k cho sửa gì luôn"). An admin of the whole unit edits a case: order code, status, amounts,
// approval day and the lead fields, always with a reason. Status and money go through the same path as a partner's
// update (applyOrder): what was booked or paid is never changed silently — a case on a locked / paid member statement
// or with paid-out commission is refused. Lead edits are kept apart from the partner's data ("_edit.<field>" in the
// order's params) so the next sync does not write over them. Every edit is in Lịch sử sửa (audit finance.case.edit).

const caseEditPrefix = "_edit."

type caseChange struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// PATCH /reconcile/conversions/{id} {order?, status?, sale_amount?, advertiser_payout?, approved_on?, lead?, note}
func (s *Server) editCase(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") {
		return
	}
	if !s.canManualCase(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin sửa được case")
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Order      *string           `json:"order"`
		Status     *string           `json:"status"`
		SaleAmount *int64            `json:"sale_amount"`
		Payout     *int64            `json:"advertiser_payout"`
		ApprovedOn *string           `json:"approved_on"`
		Lead       map[string]string `json:"lead"`
		Note       string            `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	note := strings.TrimSpace(body.Note)
	if note == "" || utf8.RuneCountInString(note) > 500 {
		badRequest(w, r, "ghi lý do sửa (tối đa 500 ký tự)")
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	if _, err := tx.Exec(ctx, `SELECT 1 FROM conversions WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, id, tenant); err != nil {
		writeInternal(w, r, err)
		return
	}
	row, err := q.GetConversion(ctx, dbgen.GetConversionParams{ID: id, TenantID: tenant})
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Không tìm thấy case")
		return
	}
	var changes []caseChange
	money := func(v int64) string { return strconv.FormatInt(v, 10) }

	// Mã đơn
	if body.Order != nil {
		order := strings.TrimSpace(*body.Order)
		if order == "" || utf8.RuneCountInString(order) > 120 {
			badRequest(w, r, "mã đơn không được trống (tối đa 120 ký tự)")
			return
		}
		if order != row.ExternalOrderID {
			var dup bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conversions WHERE tenant_id = $1 AND campaign_id = $2 AND external_order_id = $3 AND id <> $4)`, tenant, row.CampaignID, order, id).Scan(&dup); err != nil {
				writeInternal(w, r, err)
				return
			}
			if dup {
				badRequest(w, r, "đơn "+order+" đã có trong chiến dịch này")
				return
			}
			if _, err := tx.Exec(ctx, `UPDATE conversions SET external_order_id = $2, updated_at = now() WHERE id = $1`, id, order); err != nil {
				writeInternal(w, r, err)
				return
			}
			changes = append(changes, caseChange{"Mã đơn", row.ExternalOrderID, order})
			row.ExternalOrderID = order
		}
	}

	// Thông tin lead
	if len(body.Lead) > 0 {
		fields := s.leadFields(ctx, tenant)
		before := leadValues(fields, s.campaignFieldMap(ctx, tenant, row.CampaignID), row.Metadata, false)
		meta := map[string]any{}
		_ = json.Unmarshal([]byte(row.Metadata), &meta)
		params, _ := meta["params"].(map[string]any)
		if params == nil {
			params = map[string]any{}
		}
		for _, f := range fields {
			v, sent := body.Lead[f.Key]
			if !sent {
				continue
			}
			v = strings.TrimSpace(v)
			if utf8.RuneCountInString(v) > 300 {
				badRequest(w, r, f.Label+": tối đa 300 ký tự")
				return
			}
			if v == before[f.Key] {
				continue
			}
			// An emptied field stays empty (" " hides the partner's value; leadValues trims it to nothing).
			if v == "" {
				params[caseEditPrefix+f.Key] = " "
			} else {
				params[caseEditPrefix+f.Key] = v
			}
			changes = append(changes, caseChange{f.Label, before[f.Key], v})
		}
		meta["params"] = params
		raw, _ := json.Marshal(meta)
		row.Metadata = string(raw)
		if _, err := tx.Exec(ctx, `UPDATE conversions SET metadata = $2, updated_at = now() WHERE id = $1`, id, row.Metadata); err != nil {
			writeInternal(w, r, err)
			return
		}
	}

	// Trạng thái và số tiền
	status := row.Status
	if body.Status != nil {
		status = strings.TrimSpace(*body.Status)
		switch status {
		case conversion.Pending, conversion.Hold, conversion.Approved, conversion.Rejected, conversion.Cancelled, conversion.Paid:
		default:
			badRequest(w, r, "trạng thái không hợp lệ")
			return
		}
	}
	sale, payout := row.SaleAmount, row.AdvertiserPayout
	if body.SaleAmount != nil {
		sale = *body.SaleAmount
	}
	if body.Payout != nil {
		payout = *body.Payout
	}
	if sale < 0 || sale > 1_000_000_000_000 || payout < 0 || payout > 1_000_000_000_000 {
		badRequest(w, r, "số tiền không hợp lệ")
		return
	}
	if status != row.Status || sale != row.SaleAmount || payout != row.AdvertiserPayout {
		if msg, err := s.caseMoneyLocked(ctx, q, row); err != nil {
			writeInternal(w, r, err)
			return
		} else if msg != "" {
			badRequest(w, r, msg)
			return
		}
	}
	if status != row.Status {
		if row.Status == conversion.Paid || status == conversion.Paid {
			badRequest(w, r, "trạng thái Đã giải ngân do đối tác cập nhật, không đổi tay được")
			return
		}
		camp, err := q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: row.CampaignID, TenantID: tenant})
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		p := payout
		if _, err := s.applyOrder(ctx, q, dbgen.GetCampaignByTokenHashRow(camp), integration.Normalized{
			ExternalOrderID: row.ExternalOrderID, Status: status, SaleAmount: sale, AdvertiserPayout: &p, CustomerGroup: row.CustomerGroup,
		}); err != nil {
			badRequest(w, r, caseEditError(err))
			return
		}
		changes = append(changes, caseChange{"Trạng thái", row.Status, status})
		if sale != row.SaleAmount {
			changes = append(changes, caseChange{"Giải ngân", money(row.SaleAmount), money(sale)})
		}
		if payout != row.AdvertiserPayout && status != conversion.Rejected && status != conversion.Cancelled {
			changes = append(changes, caseChange{"Hoa hồng đối tác trả", money(row.AdvertiserPayout), money(payout)})
		}
	} else if sale != row.SaleAmount || payout != row.AdvertiserPayout {
		if row.Status == conversion.Rejected || row.Status == conversion.Cancelled {
			if payout != row.AdvertiserPayout {
				badRequest(w, r, "case từ chối / hủy không có hoa hồng đối tác")
				return
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE conversions SET sale_amount = $2, advertiser_payout = $3, network_revenue = $3 - publisher_commission, updated_at = now() WHERE id = $1`, id, sale, payout); err != nil {
			writeInternal(w, r, err)
			return
		}
		if sale != row.SaleAmount {
			changes = append(changes, caseChange{"Giải ngân", money(row.SaleAmount), money(sale)})
		}
		if payout != row.AdvertiserPayout {
			changes = append(changes, caseChange{"Hoa hồng đối tác trả", money(row.AdvertiserPayout), money(payout)})
		}
	}

	// Ngày duyệt
	if body.ApprovedOn != nil && strings.TrimSpace(*body.ApprovedOn) != "" {
		now := time.Now().In(vnZone)
		d, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(*body.ApprovedOn), vnZone)
		if err != nil || d.After(now) {
			badRequest(w, r, "ngày duyệt không hợp lệ (không được ở tương lai)")
			return
		}
		var cur *time.Time
		var st string
		if err := tx.QueryRow(ctx, `SELECT approved_at, status FROM conversions WHERE id = $1`, id).Scan(&cur, &st); err != nil {
			writeInternal(w, r, err)
			return
		}
		if cur == nil || cur.In(vnZone).Format("2006-01-02") != d.Format("2006-01-02") {
			if st != conversion.Approved && st != conversion.Paid {
				badRequest(w, r, "chỉ case đã duyệt mới có ngày duyệt")
				return
			}
			at := d.Add(12 * time.Hour)
			if _, err := tx.Exec(ctx, `UPDATE conversions SET approved_at = $2, created_at = LEAST(created_at, $2), updated_at = now() WHERE id = $1`, id, at); err != nil {
				writeInternal(w, r, err)
				return
			}
			from := ""
			if cur != nil {
				from = cur.In(vnZone).Format("2006-01-02")
			}
			changes = append(changes, caseChange{"Ngày duyệt", from, d.Format("2006-01-02")})
		}
	}

	if len(changes) == 0 {
		badRequest(w, r, "chưa có gì thay đổi")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	// Commission follows the new amount / day (Khoán, managers' shares), as a pricing change does.
	if camp, err := s.q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: row.CampaignID, TenantID: tenant}); err == nil {
		if spec, err := commission.Parse(camp.Commission); err == nil {
			if _, err := s.repriceOrder(ctx, tenant, row.CampaignID, camp.ProjectID, spec, id); err != nil {
				s.log.Warn("case edit reprice", "case", id, "err", err)
			}
		}
	}
	s.financeAudit(ctx, tenant, "finance.case.edit", id.String(), map[string]any{"note": note, "changes": changes})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "changes": changes})
}

// caseMoneyLocked: why the status / money of a case may not change by hand ("" = it may).
func (s *Server) caseMoneyLocked(ctx context.Context, q *dbgen.Queries, row dbgen.Conversion) (string, error) {
	held, err := onHeldStatement(ctx, q, row.ID)
	if err != nil {
		return "", err
	}
	if held {
		return "case nằm trong đối soát nhân sự đã chốt / đã chi — mở chốt đối soát trước khi sửa tiền hoặc trạng thái", nil
	}
	var settled bool
	if err := q.Conn().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM earnings WHERE tenant_id = $1 AND conversion_id = $2 AND status = 'settled')`, row.TenantID, row.ID).Scan(&settled); err != nil {
		return "", err
	}
	if settled {
		return "hoa hồng của case đã chi cho thành viên — không sửa tiền hoặc trạng thái được", nil
	}
	return "", nil
}

func caseEditError(err error) string {
	switch {
	case errors.Is(err, errOrderConflict):
		return "case đã ghi hoa hồng nên không đổi được sang trạng thái này; chọn Hủy để thu hồi hoa hồng"
	case strings.Contains(err.Error(), "illegal status transition"):
		return "không đổi được từ trạng thái hiện tại sang trạng thái này"
	case strings.Contains(err.Error(), "publisher"):
		return "sale của case đang bị khóa"
	case strings.Contains(err.Error(), "cap"):
		return "chiến dịch đã đủ số đơn duyệt tối đa"
	}
	return err.Error()
}

// GET /reconcile/cases/{id}/edits — Lịch sử sửa: each hand edit and the hand-made case itself, newest first.
func (s *Server) caseEdits(w http.ResponseWriter, r *http.Request) {
	if !s.featureGate(w, r, "doi_soat") || !s.allow(w, r, "finance", "reconcile.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	rows, err := s.pool.Query(r.Context(), `SELECT a.created_at, a.action, a.metadata, COALESCE(NULLIF(u.display_name,''), u.email, '')
FROM audit_logs a LEFT JOIN users u ON u.id = a.actor_user_id
WHERE a.tenant_id = $1 AND a.target = $2 AND a.action IN ('finance.case.edit', 'finance.case.manual') ORDER BY a.created_at DESC, a.id DESC LIMIT 200`, s.tenantOf(r), id.String())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var at time.Time
		var action, raw, by string
		if rows.Scan(&at, &action, &raw, &by) != nil {
			continue
		}
		var m struct {
			Note    string       `json:"note"`
			Changes []caseChange `json:"changes"`
		}
		_ = json.Unmarshal([]byte(raw), &m)
		if m.Changes == nil {
			m.Changes = []caseChange{}
		}
		out = append(out, map[string]any{"at": at, "by": by, "note": m.Note, "changes": m.Changes, "created": action == "finance.case.manual"})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}
