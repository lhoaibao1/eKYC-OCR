package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Khoán hoa hồng từ Admin (owner, 2026-12-11: "Admin khoán cho cố giá xong bên HUB vẫn k nhảy?"): on Admin (B, with
// SHADOW_PEOPLE_PUSH=on) the Khoán hoa hồng writes — PUT /pricing/members/{member} (action member), PUT /pricing/bulk
// (bulk), PUT /commission-split/{campaign}/{member} (split), DELETE the same (split_remove) and PUT
// /commission-split/bulk (split_bulk) — no longer save into Admin's member_price / member_rate, which the HUB → Admin
// import overwrote within seconds. They are checked as HUB's handler checks them and queued as op "pricing"
// (shadow_hub_commands.go), with `before` = the rows they touch on Admin now (pricingState).
//
// HUB (admin-apply) runs its own handler on the actor's behalf when its rows still equal `before` — so HUB's checks
// (a split no higher than the manager's own rate, the manager must be the member's direct manager…), the repricing of
// the touched campaigns (waited for: admin-apply is a short-lived process) and the Đối soát notice happen as on HUB.
// Rows already different → conflict "HUB đã đổi khác: giữ HUB". Behind the release item khoan_gia_admin. A Partner's
// own prices (Admin's Partner page) stay Admin's and are not sent.

const pricingCommandFeature = "khoan_gia_admin"

var pricingCommandActions = []string{"member", "bulk", "split", "split_bulk", "split_remove"}

// pricingCommand: `after.pricing` of a pricing op — the request body and path parameters.
type pricingCommand struct {
	Members  []uuid.UUID     `json:"members"`            // member / split / split_remove: exactly one
	Changes  []pricingChange `json:"changes,omitempty"`  // member / bulk
	Campaign uuid.UUID       `json:"campaign,omitempty"` // split / split_bulk / split_remove
	Level    string          `json:"level"`              // split / split_bulk / split_remove
	Rate     *splitRate      `json:"rate,omitempty"`     // split / split_bulk (unless Remove)
	Remove   bool            `json:"remove,omitempty"`   // split_bulk
}

func validPricingCommand(cmd adminCommand) bool {
	p := cmd.Pricing
	if p == nil || !slices.Contains(pricingCommandActions, cmd.Action) || len(p.Members) == 0 || len(p.Members) > 500 {
		return false
	}
	switch cmd.Action {
	case "member", "bulk":
		return (cmd.Action == "bulk" || len(p.Members) == 1) && len(p.Changes) > 0 && len(p.Changes) <= 500
	case "split", "split_remove":
		return len(p.Members) == 1 && p.Campaign != uuid.Nil && (cmd.Action == "split_remove" || p.Rate != nil)
	}
	return p.Campaign != uuid.Nil && (p.Remove || p.Rate != nil) // split_bulk
}

// pricingKey: the op's key — the member (member, split, split_remove), the campaign (split_bulk) or the unit (bulk).
func pricingKey(tenant uuid.UUID, cmd adminCommand) uuid.UUID {
	switch cmd.Action {
	case "bulk":
		return tenant
	case "split_bulk":
		return cmd.Pricing.Campaign
	}
	return cmd.Pricing.Members[0]
}

// pricingRow: one stored price (member_price) or split (member_rate), without who / when.
type pricingRow struct {
	Table    string `json:"t"`
	Campaign string `json:"c"`
	Member   string `json:"m"`
	Level    string `json:"l"`
	Kind     string `json:"k"`
	Amount   int64  `json:"a"`
	First    *int64 `json:"f"`
}

// pricingState: the rows the command touches (its members × its campaign levels; member_price and member_rate for
// Khoán, member_rate for Chia), sorted — `before` on Admin, compared with HUB's own rows.
func (s *Server) pricingState(ctx context.Context, tenant uuid.UUID, cmd adminCommand) (json.RawMessage, error) {
	if err := s.lite.ensureSplit(ctx); err != nil {
		return nil, err
	}
	p := cmd.Pricing
	type cl struct{ c, l string }
	pairs := map[cl]bool{}
	if cmd.Action == "member" || cmd.Action == "bulk" {
		for _, ch := range p.Changes {
			pairs[cl{ch.Campaign.String(), ch.Level}] = true
		}
	} else {
		pairs[cl{p.Campaign.String(), p.Level}] = true
	}
	tables := []string{"member_price", "member_rate"}
	if strings.HasPrefix(cmd.Action, "split") {
		tables = tables[1:]
	}
	members := make([]any, 0, len(p.Members))
	for _, m := range p.Members {
		members = append(members, m.String())
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(members)), ",")
	rows := []pricingRow{}
	for _, t := range tables {
		q, err := s.lite.db.QueryContext(ctx, `SELECT campaign_id, tenant_user_id, level, kind, amount, first_amount FROM `+t+`
			WHERE tenant_id = ? AND tenant_user_id IN (`+marks+`)`, append([]any{tenant.String()}, members...)...)
		if err != nil {
			return nil, err
		}
		for q.Next() {
			x := pricingRow{Table: t}
			if err := q.Scan(&x.Campaign, &x.Member, &x.Level, &x.Kind, &x.Amount, &x.First); err != nil {
				q.Close()
				return nil, err
			}
			if pairs[cl{x.Campaign, x.Level}] {
				rows = append(rows, x)
			}
		}
		err = q.Err()
		q.Close()
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		return a.Table+a.Campaign+a.Member+a.Level < b.Table+b.Campaign+b.Member+b.Level
	})
	return json.Marshal(rows)
}

// pricingRecompute counts the repricings started by recomputeAfterPricing, so admin-apply can wait for them.
var pricingRecompute sync.WaitGroup

// pricingRecomputeWait: admin-apply runs inside the pull unit's 120 s; a longer repricing is reported, not cut short
// here (the process exit ends it; the next pricing change or HUB's start-up catch-up reprices the rest).
var pricingRecomputeWait = 60 * time.Second

// runPricingCommand runs HUB's own Khoán / Chia handler for the command on r (the actor's request) and waits for the
// repricing it started.
func (s *Server) runPricingCommand(r *http.Request, cmd adminCommand) (int, string, error) {
	p := cmd.Pricing
	params, query := map[string]string{}, ""
	method := http.MethodPut
	var body any
	var h http.HandlerFunc
	switch cmd.Action {
	case "member":
		params["member"], h = p.Members[0].String(), s.putMemberPricing
		body = map[string]any{"changes": p.Changes}
	case "bulk":
		h, body = s.putPricingBulk, map[string]any{"members": p.Members, "changes": p.Changes}
	case "split", "split_remove":
		params["campaign"], params["member"], h = p.Campaign.String(), p.Members[0].String(), s.putCommissionSplit
		if cmd.Action == "split_remove" {
			method, query = http.MethodDelete, "level="+url.QueryEscape(p.Level)
		} else {
			body = struct {
				splitRate
				Level string `json:"level"`
			}{*p.Rate, p.Level}
		}
	case "split_bulk":
		rate := splitRate{}
		if p.Rate != nil {
			rate = *p.Rate
		}
		h = s.putCommissionSplitBulk
		body = struct {
			splitRate
			Campaign uuid.UUID   `json:"campaign"`
			Level    string      `json:"level"`
			Members  []uuid.UUID `json:"members"`
			Remove   bool        `json:"remove"`
		}{rate, p.Campaign, p.Level, p.Members, p.Remove}
	default:
		return http.StatusBadRequest, "thao tác lạ", nil
	}
	var raw []byte
	if body != nil {
		raw, _ = json.Marshal(body)
	}
	code, resp := serveAs(r, method, params, query, raw, h)
	done := make(chan struct{})
	go func() { pricingRecompute.Wait(); close(done) }()
	waited := ""
	select {
	case <-done:
	case <-time.After(pricingRecomputeWait):
		waited = "HUB còn đang tính lại hoa hồng"
	}
	if code >= 300 {
		msg := errorMessageOf(resp, code)
		// Chia hàng loạt saves the members it can and names the rest (422): applied, with what was not saved.
		if cmd.Action == "split_bulk" && code == http.StatusUnprocessableEntity {
			return http.StatusOK, joinNotes(msg, waited), nil
		}
		return code, msg, nil
	}
	// Khoán names the changes it refused (giá không hợp lệ, chưa có quản lý…) in a 200: they become the note.
	var out struct {
		Data struct {
			Problems []string `json:"problems"`
		} `json:"data"`
	}
	_ = json.Unmarshal(resp, &out)
	note := ""
	if len(out.Data.Problems) > 0 {
		note = "Chưa lưu được: " + strings.Join(out.Data.Problems, "; ")
	}
	return code, joinNotes(note, waited), nil
}

func joinNotes(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "; " + b
}

// pricingActorCheck: the right the HUB route asks for — Khoán: commission.pricing over the whole unit; Chia:
// commission.split, and the actor is the direct manager of every member (HUB's handler splits as "me").
func (s *Server) pricingActorCheck(r *http.Request, tenant, membership uuid.UUID, op peopleOp) error {
	var cmd adminCommand
	if err := json.Unmarshal(op.After, &cmd); err != nil || cmd.Pricing == nil {
		return refusePeopleChange("dữ liệu thay đổi không hợp lệ")
	}
	grants, _, err := s.authz(r)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(cmd.Action, "split") {
		if !grants["commission.pricing"].Allowed || !s.dataScope(r).All {
			return refusePeopleChange("cần quyền khoán hoa hồng toàn đơn vị trên HUB")
		}
		return nil
	}
	if !grants["commission.split"].Allowed {
		return refusePeopleChange("cần quyền chia hoa hồng trên HUB")
	}
	managers, err := s.lite.Managers(r.Context(), tenant)
	if err != nil {
		return err
	}
	for _, m := range cmd.Pricing.Members {
		if managers[m] != membership {
			return refusePeopleChange("chỉ chia cho thành viên trực tiếp dưới mình trên HUB")
		}
	}
	return nil
}

func errorMessageOf(resp []byte, code int) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(resp, &e)
	if e.Error.Message == "" {
		return http.StatusText(code)
	}
	return e.Error.Message
}
