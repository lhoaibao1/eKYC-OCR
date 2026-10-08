package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/3rdvn/affiliate-saas/backend/internal/click"
	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	"github.com/3rdvn/affiliate-saas/backend/internal/conversion"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	"github.com/3rdvn/affiliate-saas/backend/internal/ledger"
	"github.com/3rdvn/affiliate-saas/backend/internal/licensing"
	"github.com/3rdvn/affiliate-saas/backend/internal/payment"
	"github.com/3rdvn/affiliate-saas/backend/internal/usage"
	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

func (s *Server) trackClick(w http.ResponseWriter, r *http.Request) {
	link, err := s.lite.trackingLinkByCode(r.Context(), chi.URLParam(r, "code"))
	if err != nil || link.Status != "active" {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "tracking link not found")
		return
	}
	ok, err := s.moduleOn(r.Context(), link.TenantID, "tracking")
	if err != nil || !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "tracking is not licensed")
		return
	}
	camp, err := s.q.GetCampaign(r.Context(), dbgen.GetCampaignParams{ID: link.CampaignID, TenantID: link.TenantID})
	if err != nil || camp.Status != "active" {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign is not active")
		return
	}
	publicID, err := click.NewPublicID()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	sub := func(q, fallback string) string {
		if v := strings.TrimSpace(r.URL.Query().Get(q)); v != "" {
			return v
		}
		return fallback
	}
	// {member_code} = the member's RD code, {agent_code} = 3RDVN + RD code (FE Credit's link takes it in the path:
	// …/feol/dang-ky/FEOL/{agent_code}), so the partner's lead comes back carrying who brought it.
	memberCode := s.memberCodeOf(r.Context(), link.TenantID, link.PublisherID)
	values := map[string]string{
		"click_id": publicID, "publisher_id": link.PublisherID.String(), "campaign_id": link.CampaignID.String(),
		"member_code": memberCode, "agent_code": agentMark + memberCode,
		"sub1": sub("sub1", link.Sub1), "sub2": sub("sub2", link.Sub2), "sub3": sub("sub3", link.Sub3),
		"sub4": sub("sub4", link.Sub4), "sub5": sub("sub5", link.Sub5),
		"utm_source": link.UtmSource, "utm_medium": link.UtmMedium, "utm_campaign": link.UtmCampaign,
		"utm_content": link.UtmContent, "utm_term": link.UtmTerm,
	}
	// The campaign's current partner link, so editing the campaign updates every Publisher link already handed out.
	dest := expandURL(camp.DestinationUrl, values)
	row, err := s.q.InsertClick(r.Context(), dbgen.InsertClickParams{
		PublicID: publicID, TenantID: link.TenantID, TrackingLinkID: link.ID, PublisherID: link.PublisherID,
		CampaignID: link.CampaignID, ProjectID: link.ProjectID, Ip: platformhttp.ClientIP(r),
		UserAgent: trim(r.UserAgent(), 300), Referer: trim(r.Referer(), 500), Destination: dest,
		Sub1: values["sub1"], Sub2: values["sub2"], Sub3: values["sub3"], Sub4: values["sub4"], Sub5: values["sub5"],
		UtmSource: link.UtmSource, UtmMedium: link.UtmMedium, UtmCampaign: link.UtmCampaign, UtmContent: link.UtmContent, UtmTerm: link.UtmTerm,
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	_, _ = s.q.AddUsage(r.Context(), dbgen.AddUsageParams{TenantID: link.TenantID, Metric: "clicks", WindowStart: pgTime(usage.Day(time.Now())), Amount: 1})
	w.Header().Set("X-Click-Id", row.PublicID)
	http.Redirect(w, r, dest, http.StatusFound)
}

func (s *Server) receivePostback(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	sum := sha256.Sum256([]byte(token))
	camp, err := s.q.GetCampaignByTokenHash(r.Context(), sum[:])
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "invalid postback token")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	ok, err := s.moduleOn(r.Context(), camp.TenantID, "postback")
	if err != nil || !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "postback is not licensed")
		return
	}
	payload, raw, err := readPayload(r)
	if err != nil {
		badRequest(w, r, "invalid payload")
		return
	}
	// Lead & Deeplink partners (FE Credit): read the payload as a lead (deeplink_leads.go).
	deeplink := s.deeplinkProjects(r.Context(), camp.TenantID)[camp.ProjectID]
	if deeplink {
		deeplinkPayload(payload)
	}
	out, err := s.ingestPostback(r.Context(), camp, payload, raw)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if out.invalid {
		if out.msg != "" {
			badRequest(w, r, out.msg)
			return
		}
		badRequest(w, r, "invalid postback payload")
		return
	}
	if out.aerr != nil {
		platformhttp.WriteError(w, r, out.status, out.code, out.msg)
		return
	}
	// Zalo messages about the order are sent by RunOrderNotifyLoop (order_notify.go), for every way orders arrive.
	// A pushed lead without its detail fields: read that one lead once (owner, 2026-10-02).
	if id, ok := out.result["id"].(uuid.UUID); ok && deeplink && !deeplinkHasDetail(payload) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if src, err := s.deeplinkSourceFor(ctx, camp.TenantID, camp.ProjectID); err == nil {
				_ = s.readLeadDetail(ctx, src, id, payload["id"])
			}
		}()
	}
	platformhttp.WriteData(w, http.StatusOK, out.result)
}

type ingestOutcome struct {
	result    map[string]any
	aerr      error // the order was refused; status / code / msg say how
	invalid   bool  // no order id or no known status: recorded as a rejected event
	status    int
	code, msg string
}

// ingestPostback records one partner payload: the order (applyOrder) and the postback event. A pushed postback and
// what the app reads itself from a deeplink partner (deeplink_leads.go) go through the same steps.
func (s *Server) ingestPostback(ctx context.Context, camp dbgen.GetCampaignByTokenHashRow, payload map[string]string, raw string) (ingestOutcome, error) {
	var out ingestOutcome
	mapping := integration.DefaultMapping()
	if profile, err := s.q.GetIntegration(ctx, dbgen.GetIntegrationParams{ProjectID: camp.ProjectID, TenantID: camp.TenantID}); err == nil {
		fields := profile.FieldMap
		if strings.TrimSpace(fields) == "" {
			fields = "{}"
		}
		statusMap := profile.StatusMap
		if strings.TrimSpace(statusMap) == "" {
			statusMap = "{}"
		}
		if parsed, err := integration.ParseMapping(`{"fields":` + fields + `,"status":` + statusMap + `}`); err == nil {
			mapping = parsed
		}
	}
	// The project's config file names the postback fields (order id, status, amounts, click id …).
	if f := s.projectConfigOK(ctx, camp.TenantID, camp.ProjectID); f != nil {
		mapping.Fields = integration.DefaultMapping().Fields
		if f.Postback != nil {
			for k, v := range f.Postback.Fields {
				mapping.Fields[k] = v
			}
		}
	}
	// The partner's own status words are understood out of the box; the project's map still wins.
	// Statuses come from the project's status map (tab Trạng thái), on top of the partner's known words.
	psm := s.projectStatuses(ctx, camp.TenantID, camp.ProjectID)
	mapping.Status = withPartnerStatuses(integration.DefaultMapping().Status, s.projectPartner(ctx, camp.TenantID, camp.ProjectID), psm.Map)
	s.resolvePostbackStatus(ctx, camp.TenantID, camp.ProjectID, payload, &mapping, psm)
	// Partner values may point at the unit's own order statuses (Cài đặt → Trạng thái đơn): Normalize gets the
	// money state, the order keeps the business step.
	money, bizMap := splitStatusMap(mapping.Status, s.statusBases(ctx, camp.TenantID))
	mapping.Status = money
	norm, nerr := integration.Normalize(payload, mapping)
	// No click id: the member is found by the code in the project's member field (config file sync.member_sub,
	// e.g. FE Credit agent_code "3RDVNRD260147"), the same way the API sync assigns orders.
	if nerr == nil && norm.ClickID == "" && norm.PublisherID == "" {
		if sync := s.partnerSync(ctx, camp.TenantID, camp.ProjectID); sync.MemberSub != "" && payload[sync.MemberSub] != "" {
			if codes, err := s.memberCodePublishers(ctx, camp.TenantID); err == nil {
				if pub, ok := sync.memberFor(payload[sync.MemberSub], codes); ok {
					norm.PublisherID = pub.String()
				}
			}
		}
	}
	if nerr == nil {
		statusField := mapping.Fields["status"]
		if statusField == "" || payload[statusField] == "" {
			statusField = "status"
		}
		if biz := bizMap[strings.ToLower(strings.TrimSpace(payload[statusField]))]; biz != "" {
			if norm.Params == nil {
				norm.Params = map[string]string{}
			}
			norm.Params["_biz_status"] = biz
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	// The postback link opened as it is (a browser, a "test" button): the partner's macros are still there.
	if macro := unfilledMacro(payload, mapping); macro != "" {
		out.invalid, out.msg = true, "Đây là link postback mẫu: "+macro+" chưa được đối tác điền giá trị. Postback thật từ đối tác sẽ có giá trị và được ghi nhận."
		_, _ = q.InsertPostbackEvent(ctx, dbgen.InsertPostbackEventParams{
			TenantID: camp.TenantID, CampaignID: camp.ID, RawBody: trim(raw, 8000), Result: "test", Error: out.msg,
		})
		return out, tx.Commit(ctx)
	}
	if nerr != nil {
		_, _ = q.InsertPostbackEvent(ctx, dbgen.InsertPostbackEventParams{
			TenantID: camp.TenantID, CampaignID: camp.ID, RawBody: trim(raw, 8000), Result: "rejected", Error: nerr.Error(),
		})
		out.invalid = true
		return out, tx.Commit(ctx)
	}
	if _, err := tx.Exec(ctx, "SAVEPOINT apply"); err != nil {
		return out, err
	}
	result, aerr := s.applyOrder(ctx, q, camp, norm)
	out.result, out.aerr = result, aerr
	if aerr != nil {
		if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT apply"); err != nil {
			return out, err
		}
	}
	eventResult := "accepted"
	eventErr := ""
	if aerr != nil {
		eventErr = aerr.Error()
		switch {
		case errors.Is(aerr, errOrderConflict):
			eventResult, out.status, out.code, out.msg = "conflict", http.StatusConflict, "conflict", "approved financials cannot change"
		case errors.Is(aerr, errCap):
			eventResult, out.status, out.code, out.msg = "rejected", http.StatusConflict, "cap_reached", "campaign conversion cap reached"
		default:
			eventResult, out.status, out.code, out.msg = "rejected", http.StatusUnprocessableEntity, "invalid_transition", aerr.Error()
		}
	}
	normJSON, _ := json.Marshal(norm)
	if _, err := q.InsertPostbackEvent(ctx, dbgen.InsertPostbackEventParams{
		TenantID: camp.TenantID, CampaignID: camp.ID, RawBody: trim(raw, 8000), Normalized: string(normJSON), Result: eventResult, Error: eventErr,
	}); err != nil {
		return out, err
	}
	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

var macroValue = regexp.MustCompile(`^\{[A-Za-z0-9_]+\}$`)

// unfilledMacro: the order id or status still reads like a partner macro ("{transaction_id}"); "" when filled.
func unfilledMacro(payload map[string]string, mapping integration.Mapping) string {
	for _, key := range []string{"external_order_id", "status"} {
		for _, field := range []string{key, mapping.Fields[key]} {
			if v := strings.TrimSpace(payload[field]); field != "" && macroValue.MatchString(v) {
				return v
			}
		}
	}
	return ""
}

type orderView struct {
	ID, TenantID, ProjectID         uuid.UUID
	Status, Commission, Eligibility string
	ConversionCap                   int64
	StartsAt, EndsAt                pgtype.Timestamptz
}

func (s *Server) applyOrder(ctx context.Context, q *dbgen.Queries, camp dbgen.GetCampaignByTokenHashRow, in integration.Normalized) (map[string]any, error) {
	view := orderView{ID: camp.ID, TenantID: camp.TenantID, ProjectID: camp.ProjectID, Status: camp.Status, Commission: camp.Commission, Eligibility: camp.Eligibility, ConversionCap: camp.ConversionCap, StartsAt: camp.StartsAt, EndsAt: camp.EndsAt}
	now := time.Now()
	// A campaign that is paused, not started or ended takes no new orders; orders it already has still get their
	// partner's status (owner, 2026-10-03: SFinance paused and its members' orders stopped updating).
	running := view.Status == "active" && !(view.StartsAt.Valid && now.Before(view.StartsAt.Time)) && !(view.EndsAt.Valid && !now.Before(view.EndsAt.Time))
	var publisherID uuid.UUID
	var clickID uuid.UUID
	if in.ClickID != "" {
		cl, err := q.GetClickByPublicID(ctx, in.ClickID)
		if err != nil || cl.TenantID != view.TenantID || cl.CampaignID != view.ID {
			return nil, errors.New("click does not belong to this campaign")
		}
		publisherID = cl.PublisherID
		clickID = cl.ID
	} else if in.PublisherID != "" {
		id, err := uuid.Parse(in.PublisherID)
		if err != nil {
			return nil, errors.New("invalid publisher")
		}
		publisherID = id
	}
	if publisherID != uuid.Nil {
		// A member still waiting for identity (định danh) — e.g. moved from the old system with their RD code —
		// keeps the orders partners report for them (owner, 2026-10-03); only a locked member gets none.
		pub, err := q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: publisherID, TenantID: view.TenantID})
		if err != nil || pub.Status == "disabled" {
			return nil, errors.New("publisher is not approved")
		}
		// Joining approval gates links and clicks. An order the partner reports by member code is a real order of
		// that member and is kept even if they never joined in the HUB (owner, 2026-10-08: SFinance orders stopped
		// coming in and updating — 115 refused every sync).
		if view.Eligibility == "approval" && in.ClickID != "" {
			mem, err := q.GetMembershipPair(ctx, dbgen.GetMembershipPairParams{TenantID: view.TenantID, CampaignID: view.ID, PublisherID: publisherID})
			if err != nil || mem.Status != "approved" {
				return nil, errors.New("publisher is not approved for this campaign")
			}
		}
	}
	spec, err := commission.Parse(view.Commission)
	if err != nil {
		return nil, err
	}
	group := ""
	if publisherID != uuid.Nil {
		pub, _ := q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: publisherID, TenantID: view.TenantID})
		group = pub.GroupCode
	}
	calc, err := commission.Calculate(spec, in.SaleAmount, group, in.CustomerGroup)
	if err != nil {
		return nil, err
	}
	if in.AdvertiserPayout != nil {
		calc.AdvertiserPayout = *in.AdvertiserPayout
		calc.NetworkRevenue = calc.AdvertiserPayout - calc.PublisherCommission
	}
	// Under a manager line with prices the member earns the rate set for them and the managers the differences
	// (commission_split.go); the network keeps what is left after all of them.
	// The order's level (TinVay High / Medium / Low) from what the partner sent now, else what the order already has.
	levelParams := map[string]string{}
	var prevMeta string
	if s.pool.QueryRow(ctx, `SELECT metadata FROM conversions WHERE tenant_id = $1 AND campaign_id = $2 AND external_order_id = $3`, view.TenantID, view.ID, in.ExternalOrderID).Scan(&prevMeta) == nil {
		levelParams = metadataParams(prevMeta)
	}
	for k, v := range in.Params {
		levelParams[k] = v
	}
	if own, shares := s.orderSplit(ctx, view.TenantID, view.ID, publisherID, in.SaleAmount, s.orderLevel(ctx, view.TenantID, view.ProjectID, view.ID, levelParams)); own != nil {
		calc.PublisherCommission = *own
		calc.NetworkRevenue = calc.AdvertiserPayout - calc.PublisherCommission
		for _, sh := range shares {
			calc.NetworkRevenue -= sh.Amount
		}
	}
	// A rejected or cancelled order keeps its order value but earns nobody anything (owner, 2026-10-08: "từ chối
	// thì không có hoa hồng").
	if in.Status == conversion.Rejected || in.Status == conversion.Cancelled {
		calc.AdvertiserPayout, calc.PublisherCommission, calc.NetworkRevenue = 0, 0, 0
	}
	existing, err := q.GetConversionByOrder(ctx, dbgen.GetConversionByOrderParams{TenantID: view.TenantID, CampaignID: view.ID, ExternalOrderID: in.ExternalOrderID})
	if err != nil && !isNotFound(err) {
		return nil, err
	}
	if isNotFound(err) && !running {
		return nil, errors.New("campaign is not accepting conversions")
	}
	if isNotFound(err) {
		// An approved order with no member yet (a partner that reports without our click id, e.g. FE Credit) is
		// recorded with its amounts but earns nobody anything until it is assigned.
		if in.Status == conversion.Approved {
			if err := q.LockCampaign(ctx, dbgen.LockCampaignParams{ID: view.ID, TenantID: view.TenantID}); err != nil {
				return nil, err
			}
			if err := s.underCap(ctx, q, view); err != nil {
				return nil, err
			}
		}
		row, err := q.InsertConversion(ctx, dbgen.InsertConversionParams{
			TenantID: view.TenantID, CampaignID: view.ID, ProjectID: view.ProjectID,
			PublisherID: pgUUID(publisherID), ClickID: pgUUID(clickID), ExternalOrderID: in.ExternalOrderID,
			Status: in.Status, SaleAmount: in.SaleAmount, AdvertiserPayout: calc.AdvertiserPayout,
			PublisherCommission: calc.PublisherCommission, NetworkRevenue: calc.NetworkRevenue,
			CommissionSnapshot: snapshot(spec, calc, in.Status), CustomerGroup: in.CustomerGroup, Metadata: mergeLeadParams("{}", in.Params),
			ApprovedAt: s.orderApprovedAt(ctx, view, in.Status, levelParams),
		})
		if err != nil {
			return nil, err
		}
		if in.Status == conversion.Approved && publisherID != uuid.Nil {
			if err := s.postEarning(ctx, q, row, group); err != nil {
				return nil, err
			}
		}
		return map[string]any{"id": row.ID, "status": row.Status, "idempotent": false, "publisher_commission": row.PublisherCommission}, nil
	}
	// Still unassigned and nothing earned or paid: the partner's status simply replaces ours, whatever it was.
	if !existing.PublisherID.Valid && publisherID == uuid.Nil && existing.Status != conversion.Paid {
		if _, err := q.GetEarningByConversion(ctx, dbgen.GetEarningByConversionParams{TenantID: view.TenantID, ConversionID: existing.ID}); isNotFound(err) {
			if _, err := q.UpdateUnassignedConversion(ctx, dbgen.UpdateUnassignedConversionParams{
				ID: existing.ID, TenantID: view.TenantID, Status: in.Status, SaleAmount: in.SaleAmount, AdvertiserPayout: calc.AdvertiserPayout,
				PublisherCommission: calc.PublisherCommission, NetworkRevenue: calc.NetworkRevenue, Metadata: mergeLeadParams(existing.Metadata, in.Params),
			}); err != nil {
				return nil, err
			}
			return map[string]any{"id": existing.ID, "status": in.Status, "idempotent": existing.Status == in.Status, "publisher_commission": calc.PublisherCommission}, nil
		}
	}
	if !conversion.CanTransition(existing.Status, in.Status) {
		return nil, errors.New("illegal status transition")
	}
	if existing.Status == conversion.Approved || existing.Status == conversion.Paid {
		if in.Status == existing.Status && existing.SaleAmount == in.SaleAmount {
			return map[string]any{"id": existing.ID, "status": existing.Status, "idempotent": true, "publisher_commission": existing.PublisherCommission}, nil
		}
		if in.Status == conversion.Cancelled && existing.Status == conversion.Approved {
			return s.reverseApproved(ctx, q, existing)
		}
		return nil, errOrderConflict
	}
	if in.Status == conversion.Approved {
		if publisherID == uuid.Nil && existing.PublisherID.Valid {
			publisherID = uuid.UUID(existing.PublisherID.Bytes)
		}
		if err := q.LockCampaign(ctx, dbgen.LockCampaignParams{ID: view.ID, TenantID: view.TenantID}); err != nil {
			return nil, err
		}
		if err := s.underCap(ctx, q, view); err != nil {
			return nil, err
		}
		frozen, err := q.FreezeConversion(ctx, dbgen.FreezeConversionParams{
			ID: existing.ID, TenantID: view.TenantID, SaleAmount: in.SaleAmount, AdvertiserPayout: calc.AdvertiserPayout,
			PublisherCommission: calc.PublisherCommission, NetworkRevenue: calc.NetworkRevenue, CommissionSnapshot: snapshot(spec, calc, conversion.Approved),
			PublisherID: pgUUID(publisherID), ClickID: pgUUID(clickID), CustomerGroup: in.CustomerGroup, Metadata: mergeLeadParams(existing.Metadata, in.Params),
		})
		if err != nil {
			return nil, err
		}
		// "Duyệt lúc" is when the partner approved, when its data says so (config approved_time).
		if at := s.orderApprovedAt(ctx, view, conversion.Approved, levelParams); at.Valid {
			if err := q.SetConversionApprovedAt(ctx, existing.ID, at.Time); err != nil {
				return nil, err
			}
		}
		row := existing
		row.Status = frozen.Status
		row.PublisherCommission = frozen.PublisherCommission
		row.PublisherID = pgUUID(publisherID)
		row.AdvertiserPayout = calc.AdvertiserPayout
		row.NetworkRevenue = calc.NetworkRevenue
		row.SaleAmount = in.SaleAmount
		if publisherID != uuid.Nil {
			if err := s.postEarning(ctx, q, row, group); err != nil {
				return nil, err
			}
		}
		return map[string]any{"id": existing.ID, "status": frozen.Status, "idempotent": false, "publisher_commission": frozen.PublisherCommission}, nil
	}
	if _, err := q.UpdateOpenConversion(ctx, dbgen.UpdateOpenConversionParams{
		ID: existing.ID, TenantID: view.TenantID, Status: in.Status, SaleAmount: in.SaleAmount,
		AdvertiserPayout: calc.AdvertiserPayout, PublisherCommission: calc.PublisherCommission, NetworkRevenue: calc.NetworkRevenue,
		PublisherID: pgUUID(publisherID), ClickID: pgUUID(clickID), CustomerGroup: in.CustomerGroup, Metadata: mergeLeadParams(existing.Metadata, in.Params),
	}); err != nil {
		return nil, err
	}
	return map[string]any{"id": existing.ID, "status": in.Status, "idempotent": false, "publisher_commission": calc.PublisherCommission}, nil
}

func (s *Server) underCap(ctx context.Context, q *dbgen.Queries, camp orderView) error {
	if camp.ConversionCap == 0 {
		return nil
	}
	n, err := q.CountApprovedConversions(ctx, dbgen.CountApprovedConversionsParams{TenantID: camp.TenantID, CampaignID: camp.ID})
	if err != nil {
		return err
	}
	if n >= camp.ConversionCap {
		return errCap
	}
	return nil
}

func (s *Server) postEarning(ctx context.Context, q *dbgen.Queries, row dbgen.Conversion, _ string) error {
	if !row.PublisherID.Valid {
		return errors.New("missing publisher")
	}
	pub := uuid.UUID(row.PublisherID.Bytes)
	if _, err := q.InsertLedger(ctx, dbgen.InsertLedgerParams{
		TenantID: row.TenantID, PublisherID: row.PublisherID, ConversionID: pgUUID(row.ID), Kind: ledger.Earning,
		AdvertiserAmount: row.AdvertiserPayout, PublisherAmount: row.PublisherCommission, NetworkAmount: row.NetworkRevenue,
		IdempotencyKey: "earning:" + row.ID.String(),
	}); err != nil {
		if conflict(err) {
			return nil
		}
		return err
	}
	// The member's and the managers' earnings, by part and due date (earning_plan.go).
	approved := time.Now()
	var at *time.Time
	if q.Conn().QueryRow(ctx, `SELECT approved_at FROM conversions WHERE id = $1`, row.ID).Scan(&at) == nil && at != nil {
		approved = *at
	}
	want := s.orderEarnings(ctx, row.TenantID, row.CampaignID, row.ProjectID, pub, row.SaleAmount, row.PublisherCommission, metadataParams(row.Metadata), approved)
	if _, err := syncEarnings(ctx, q.Conn(), row.TenantID, row.ID, pub, row.AdvertiserPayout, want, true); err != nil {
		return err
	}
	pubRow, err := q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: pub, TenantID: row.TenantID})
	if err == nil && pubRow.PostbackUrl != "" {
		payload, _ := json.Marshal(map[string]any{
			"url": pubRow.PostbackUrl, "conversion_id": row.ID, "external_order_id": row.ExternalOrderID,
			"status": row.Status, "publisher_commission": row.PublisherCommission,
		})
		_ = q.InsertOutbox(ctx, dbgen.InsertOutboxParams{TenantID: row.TenantID, Kind: "publisher_postback", Payload: string(payload), IdempotencyKey: "publisher-postback:" + row.ID.String()})
	}
	_, _ = q.AddUsage(ctx, dbgen.AddUsageParams{TenantID: row.TenantID, Metric: "conversions", WindowStart: pgTime(usage.Day(time.Now())), Amount: 1})
	return nil
}

func (s *Server) reverseApproved(ctx context.Context, q *dbgen.Queries, row dbgen.Conversion) (map[string]any, error) {
	if !row.PublisherID.Valid { // nobody earned it: just cancel
		if n, err := q.SetConversionStatus(ctx, dbgen.SetConversionStatusParams{ID: row.ID, TenantID: row.TenantID, Status: conversion.Cancelled, Status_2: conversion.Approved}); err != nil || n != 1 {
			return nil, errors.New("could not cancel conversion")
		}
		return map[string]any{"id": row.ID, "status": conversion.Cancelled, "idempotent": false}, nil
	}
	// The order's own earning and the managers' shares are all taken back; none may be paid out already.
	earns, err := q.ListConversionEarnings(ctx, row.TenantID, row.ID)
	if err != nil {
		return nil, err
	}
	if len(earns) == 0 {
		return nil, errors.New("approved order has no earning")
	}
	for _, e := range earns {
		if e.Status == "settled" {
			return nil, errOrderConflict
		}
	}
	n, err := q.SetConversionStatus(ctx, dbgen.SetConversionStatusParams{ID: row.ID, TenantID: row.TenantID, Status: conversion.Cancelled, Status_2: conversion.Approved})
	if err != nil || n != 1 {
		return nil, errors.New("could not cancel conversion")
	}
	for _, e := range earns {
		if e.Status != "payable" {
			continue
		}
		if _, err := q.MarkEarning(ctx, dbgen.MarkEarningParams{ID: e.ID, TenantID: row.TenantID, Status: "reversed", Status_2: "payable"}); err != nil {
			return nil, err
		}
		// Off any payment slip not paid yet.
		if _, err := q.Conn().Exec(ctx, `DELETE FROM payout_lines WHERE earning_id = $1`, e.ID); err != nil {
			return nil, err
		}
		if e.Kind != "share" {
			continue
		}
		if _, err := q.InsertLedger(ctx, dbgen.InsertLedgerParams{
			TenantID: row.TenantID, PublisherID: pgUUID(e.PublisherID), ConversionID: pgUUID(row.ID), Kind: ledger.Clawback,
			PublisherAmount: -e.Amount, IdempotencyKey: "share-clawback:" + row.ID.String() + ":" + e.PublisherID.String(),
		}); err != nil && !conflict(err) {
			return nil, err
		}
	}
	if _, err := q.InsertLedger(ctx, dbgen.InsertLedgerParams{
		TenantID: row.TenantID, PublisherID: row.PublisherID, ConversionID: pgUUID(row.ID), Kind: ledger.Clawback,
		AdvertiserAmount: -row.AdvertiserPayout, PublisherAmount: -row.PublisherCommission, NetworkAmount: -row.NetworkRevenue,
		IdempotencyKey: "clawback:" + row.ID.String(),
	}); err != nil && !conflict(err) {
		return nil, err
	}
	if _, err := q.Conn().Exec(ctx, `UPDATE payouts p SET amount = coalesce((SELECT sum(amount) FROM payout_lines WHERE payout_id = p.id), 0) WHERE p.tenant_id = $1 AND p.status = 'draft'`, row.TenantID); err != nil {
		return nil, err
	}
	return map[string]any{"id": row.ID, "status": conversion.Cancelled, "idempotent": false}, nil
}

func (s *Server) listConversions(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "conversions", "conversions.read") {
		return
	}
	s.writeConversionList(w, r, false)
}

func (s *Server) listLeads(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "leads", "leads.read") {
		return
	}
	s.writeConversionList(w, r, true)
}

// writeConversionList: the orders report, or (approvedOnly) the Lead report — only the cases that were approved
// (owner, 2026-10-03: "Lead là những case đã duyệt rồi qua đó đi cho giảm bớt rối").
func (s *Server) writeConversionList(w http.ResponseWriter, r *http.Request, approvedOnly bool) {
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListConversions(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	scope := s.dataScope(r)
	// Lead & Deeplink projects (FE Credit) have their own report and stay out of orders / leads.
	deeplink := s.deeplinkProjects(r.Context(), tenantID)
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if !scope.Order(row.PublisherID, row.ProjectID) || deeplink[row.ProjectID] {
			continue
		}
		if approvedOnly && row.Status != "approved" && row.Status != "paid" {
			continue
		}
		out = append(out, map[string]any{
			"id": row.ID, "campaign_id": row.CampaignID, "project_id": row.ProjectID,
			"publisher_id": uuidText(row.PublisherID), "external_order_id": row.ExternalOrderID, "status": row.Status,
			"sale_amount": row.SaleAmount, "advertiser_payout": row.AdvertiserPayout,
			"publisher_commission": row.PublisherCommission, "network_revenue": row.NetworkRevenue,
			"created_at": row.CreatedAt.Time.UTC(),
		})
	}
	// An Advertiser's own customers are shown in full to someone the admin let process leads.
	s.attachLeadFields(r.Context(), tenantID, out, !scope.All && !(scope.Advertiser && s.can(r, "leads.manage")))
	platformhttp.WriteData(w, http.StatusOK, out)
}

// listEarnings: each recorded commission with its order (owner, 2026-10-07: every row read "today" — the date
// shown was when the commission was recorded, e.g. when an old order was matched to a member created today; the
// order's own date and approval date are what matter). Lead & Deeplink orders are included.
func (s *Server) listEarnings(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "finance.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.pool.Query(r.Context(), `SELECT e.id, e.conversion_id, e.publisher_id, e.amount, e.status, e.kind, e.created_at,
  c.campaign_id, ca.name, c.external_order_id, c.created_at, c.approved_at, ca.commission::text, e.part, e.due_on
FROM earnings e JOIN conversions c ON c.id = e.conversion_id JOIN campaigns ca ON ca.id = c.campaign_id
WHERE e.tenant_id = $1 AND e.status <> 'reversed' ORDER BY c.created_at DESC, e.created_at DESC LIMIT 5000`, tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	scope := s.dataScope(r)
	out := make([]map[string]any, 0, 256)
	for rows.Next() {
		var id, conv, pub, camp uuid.UUID
		var amount int64
		var status, kind, campName, order, comm string
		var created, ordered pgtype.Timestamptz
		var approved pgtype.Timestamptz
		var part int16
		var dueOn *time.Time
		if err := rows.Scan(&id, &conv, &pub, &amount, &status, &kind, &created, &camp, &campName, &order, &ordered, &approved, &comm, &part, &dueOn); err != nil {
			writeInternal(w, r, err)
			return
		}
		if !scope.Publisher(pub) {
			continue
		}
		row := map[string]any{"id": id, "conversion_id": conv, "publisher_id": pub, "amount": amount, "status": status, "kind": kind,
			"created_at": created.Time.UTC(), "campaign_id": camp, "campaign_name": campName, "order_id": order,
			"ordered_at": ordered.Time.UTC(), "rule": json.RawMessage(comm), "part": part}
		if dueOn != nil {
			row["due_on"] = dueOn.Format("2006-01-02")
		}
		if approved.Valid {
			row["approved_at"] = approved.Time.UTC()
		}
		out = append(out, row)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) listLedgerHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "finance.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListLedger(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	scope := s.dataScope(r)
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if !scope.PublisherPG(row.PublisherID) {
			continue // network-only entries (no publisher) are unit-wide
		}
		out = append(out, map[string]any{"id": row.ID, "kind": row.Kind, "publisher_amount": row.PublisherAmount, "advertiser_amount": row.AdvertiserAmount, "network_amount": row.NetworkAmount, "idempotency_key": row.IdempotencyKey})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) createPayout(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	var body struct {
		PublisherID uuid.UUID `json:"publisher_id"`
		Amount      *int64    `json:"amount"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.PublisherID == uuid.Nil {
		badRequest(w, r, "publisher_id is required")
		return
	}
	if !s.dataScope(r).Publisher(body.PublisherID) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "outside your data scope")
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 8 || len(key) > 80 {
		badRequest(w, r, "Idempotency-Key is required")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: body.PublisherID, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtext($1))`, tenantID.String()+":"+key); err != nil {
		writeInternal(w, r, err)
		return
	}
	q := s.q.WithTx(tx)
	if existing, err := q.GetPayoutByKey(r.Context(), dbgen.GetPayoutByKeyParams{TenantID: tenantID, IdempotencyKey: key}); err == nil {
		if body.Amount != nil && *body.Amount != existing.Amount {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "idempotency key was used with a different total")
			_ = tx.Commit(r.Context())
			return
		}
		_ = tx.Commit(r.Context())
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": existing.ID, "amount": existing.Amount, "status": existing.Status, "idempotent": true})
		return
	}
	rows, err := q.LockPayableEarnings(r.Context(), dbgen.LockPayableEarningsParams{TenantID: tenantID, PublisherID: body.PublisherID})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var sum int64
	for _, row := range rows {
		sum += row.Amount
	}
	if sum <= 0 || len(rows) == 0 {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "nothing_payable", "no payable earnings")
		return
	}
	if body.Amount != nil && *body.Amount != sum {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "total_mismatch", "server total does not match the requested amount")
		return
	}
	payout, err := q.InsertPayout(r.Context(), dbgen.InsertPayoutParams{
		TenantID: tenantID, PublisherID: body.PublisherID, Status: payment.Processing, Amount: sum, IdempotencyKey: key,
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for _, row := range rows {
		if _, err := q.MarkEarning(r.Context(), dbgen.MarkEarningParams{ID: row.ID, TenantID: tenantID, Status: "settled", Status_2: "payable"}); err != nil {
			writeInternal(w, r, err)
			return
		}
		if err := q.InsertPayoutLine(r.Context(), dbgen.InsertPayoutLineParams{TenantID: tenantID, PayoutID: payout.ID, EarningID: row.ID, Amount: row.Amount}); err != nil {
			writeInternal(w, r, err)
			return
		}
		n, err := q.SetConversionStatus(r.Context(), dbgen.SetConversionStatusParams{ID: row.ConversionID, TenantID: tenantID, Status: conversion.Paid, Status_2: conversion.Approved})
		if err != nil || n != 1 {
			writeInternal(w, r, errors.New("conversion was not approved"))
			return
		}
		if _, err := q.InsertLedger(r.Context(), dbgen.InsertLedgerParams{
			TenantID: tenantID, PublisherID: pgUUID(body.PublisherID), ConversionID: pgUUID(row.ConversionID), PayoutID: pgUUID(payout.ID),
			Kind: ledger.Payout, PublisherAmount: -row.Amount, IdempotencyKey: "payout:" + payout.ID.String() + ":" + row.ID.String(),
		}); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if !payment.CanTransition(payment.Processing, payment.Paid) {
		writeInternal(w, r, errors.New("illegal payout transition"))
		return
	}
	n, err := q.SetPayoutStatus(r.Context(), dbgen.SetPayoutStatusParams{
		ID: payout.ID, TenantID: tenantID, Status: payment.Paid, Status_2: payment.Processing,
	})
	if err != nil || n != 1 {
		writeInternal(w, r, errors.New("could not mark payout paid"))
		return
	}
	payout.Status = payment.Paid
	actor, _ := platformhttp.UserID(r.Context())
	_ = q.InsertTenantAudit(r.Context(), dbgen.InsertTenantAuditParams{
		TenantID: tenantID, ActorUserID: pgUUID(actor), Action: "payout.create", Target: payout.ID.String(), Metadata: "{}", RequestID: platformhttp.RequestID(r.Context()),
	})
	if err := tx.Commit(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	if u, name := s.userOfPublisher(r.Context(), tenantID, body.PublisherID); u != uuid.Nil {
		s.notifyUsers(tenantID, "payout_created", []uuid.UUID{u}, map[string]string{"so_tien": vnd(payout.Amount), "ten": name, "link": s.appBase(r) + "/payment/commission"})
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": payout.ID, "amount": payout.Amount, "status": payout.Status, "idempotent": false})
}

func (s *Server) listPayouts(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListPayouts(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	scope := s.dataScope(r)
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if !scope.Publisher(row.PublisherID) {
			continue
		}
		out = append(out, map[string]any{"id": row.ID, "publisher_id": row.PublisherID, "amount": row.Amount, "status": row.Status})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) createAdjustment(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "finance.manage") {
		return
	}
	var body struct {
		PublisherID uuid.UUID `json:"publisher_id"`
		Amount      int64     `json:"amount"`
		Reason      string    `json:"reason"`
		Key         string    `json:"idempotency_key"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.PublisherID == uuid.Nil || strings.TrimSpace(body.Reason) == "" || len(body.Key) < 8 {
		badRequest(w, r, "publisher_id, amount, reason, and idempotency_key are required")
		return
	}
	if !s.dataScope(r).Publisher(body.PublisherID) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "outside your data scope")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: body.PublisherID, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	row, err := s.q.InsertLedger(r.Context(), dbgen.InsertLedgerParams{
		TenantID: tenantID, PublisherID: pgUUID(body.PublisherID), Kind: ledger.Adjustment,
		PublisherAmount: body.Amount, IdempotencyKey: "adjustment:" + body.Key,
	})
	if conflict(err) {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"idempotent": true})
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": row.ID, "publisher_amount": row.PublisherAmount})
}

func (s *Server) reportSummary(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "reports", "reports.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ConversionSummary(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if scope := s.dataScope(r); !scope.All {
		// Narrower scopes: the same totals, summed over the conversions of the members in reach only.
		all, err := s.q.ListConversions(r.Context(), tenantID)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		by := map[string]*dbgen.ConversionSummaryRow{}
		rows = rows[:0]
		for _, c := range all {
			if !scope.Order(c.PublisherID, c.ProjectID) {
				continue
			}
			sum := by[c.Status]
			if sum == nil {
				sum = &dbgen.ConversionSummaryRow{Status: c.Status}
				by[c.Status] = sum
			}
			sum.Count++
			sum.SaleAmount += c.SaleAmount
			sum.AdvertiserPayout += c.AdvertiserPayout
			sum.PublisherCommission += c.PublisherCommission
			sum.NetworkRevenue += c.NetworkRevenue
		}
		for _, sum := range by {
			rows = append(rows, *sum)
		}
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"status": row.Status, "count": row.Count, "sale_amount": row.SaleAmount, "advertiser_payout": row.AdvertiserPayout, "publisher_commission": row.PublisherCommission, "network_revenue": row.NetworkRevenue})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"conversions": out})
}

func (s *Server) listPostbacks(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "postback", "postback.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListPostbackEvents(r.Context(), dbgen.ListPostbackEventsParams{TenantID: tenantID, CampaignID: id})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "result": row.Result, "error": row.Error, "raw": row.RawBody, "created_at": stamp(row.CreatedAt)})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) putIntegration(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if tenantID, _ := platformhttp.TenantID(r.Context()); s.fileOwned(w, r, tenantID, id, "Cấu hình postback") {
		return
	}
	var body struct {
		Fields     map[string]string    `json:"fields"`
		Status     map[string]string    `json:"status"`
		Parameters *[]postbackParameter `json:"parameters"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.Fields == nil {
		body.Fields = map[string]string{}
	}
	if body.Status == nil {
		body.Status = map[string]string{}
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetProject(r.Context(), dbgen.GetProjectParams{ID: id, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "project not found")
		return
	}
	var parameters []postbackParameter
	if body.Parameters != nil {
		var err error
		parameters, err = cleanPostbackParameters(*body.Parameters)
		if err != nil {
			badRequest(w, r, err.Error())
			return
		}
	}
	fields, _ := json.Marshal(body.Fields)
	status, _ := json.Marshal(body.Status)
	if err := s.q.UpsertIntegration(r.Context(), dbgen.UpsertIntegrationParams{ProjectID: id, TenantID: tenantID, Adapter: "generic", FieldMap: string(fields), StatusMap: string(status)}); err != nil {
		writeInternal(w, r, err)
		return
	}
	if body.Parameters != nil {
		raw, err := json.Marshal(parameters)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		if err := s.lite.SaveTenantSetting(r.Context(), tenantID, postbackParametersKey(id), string(raw)); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"project_id": id})
}

func (s *Server) moduleOn(ctx context.Context, tenantID uuid.UUID, module string) (bool, error) {
	lic, err := s.q.GetCurrentLicense(ctx, tenantID)
	if err != nil {
		return false, err
	}
	mods, err := s.q.ListPlanModules(ctx, lic.PlanID)
	if err != nil {
		return false, err
	}
	overrides, err := s.q.ListLicenseOverrides(ctx, lic.ID)
	if err != nil {
		return false, err
	}
	deps, err := s.q.ListModuleDeps(ctx)
	if err != nil {
		return false, err
	}
	ov := map[string]bool{}
	for _, o := range overrides {
		ov[o.ModuleKey] = o.Enabled
	}
	dep := map[string][]string{}
	for _, d := range deps {
		dep[d.ModuleKey] = append(dep[d.ModuleKey], d.DependsOn)
	}
	var exp *time.Time
	if lic.ExpiresAt.Valid {
		t := lic.ExpiresAt.Time
		exp = &t
	}
	res := licensing.Evaluate(licensing.Input{
		Status: lic.Status, StartsAt: lic.StartsAt.Time, ExpiresAt: exp,
		PlanModules: mods, Overrides: ov, Dependencies: dep,
	}, time.Now())
	return res.Allows(module), nil
}

func (s *Server) listClicks(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "clicks", "clicks.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListClicks(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	scope := s.dataScope(r)
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if !scope.Click(row.PublisherID, row.CampaignID) {
			continue
		}
		out = append(out, map[string]any{
			"id": row.ID, "click_id": row.PublicID, "campaign_id": row.CampaignID, "link_id": row.TrackingLinkID,
			"publisher_id": row.PublisherID, "destination": row.Destination, "occurred_at": row.OccurredAt.Time.UTC(),
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) publisherBalance(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "finance.read") {
		return
	}
	id, err := uuid.Parse(r.URL.Query().Get("publisher_id"))
	if err != nil {
		badRequest(w, r, "publisher_id is required")
		return
	}
	if !s.dataScope(r).Publisher(id) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "outside your data scope")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: id, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	bal, err := s.q.PublisherBalance(r.Context(), dbgen.PublisherBalanceParams{TenantID: tenantID, PublisherID: pgUUID(id)})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"publisher_id": id, "balance": bal})
}

func (s *Server) openConversions(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := s.consumeAPI(w, r, "conversions.read", "conversions")
	if !ok {
		return
	}
	rows, err := s.q.ListConversions(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "status": row.Status, "external_order_id": row.ExternalOrderID, "publisher_commission": row.PublisherCommission})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func snapshot(spec commission.Spec, calc commission.Result, status string) string {
	if status != conversion.Approved {
		return ""
	}
	raw, _ := json.Marshal(map[string]any{"spec": spec, "result": calc})
	return string(raw)
}

// orderApprovedAt: the partner's approval time for an order being approved (config approved_time), else now.
func (s *Server) orderApprovedAt(ctx context.Context, view orderView, status string, params map[string]string) pgtype.Timestamptz {
	if status != conversion.Approved {
		return pgtype.Timestamptz{}
	}
	if f := s.projectConfigOK(ctx, view.TenantID, view.ProjectID); f != nil {
		if at, ok := partnerApprovedAt(f.ApprovedTime, params); ok {
			return pgTime(at)
		}
	}
	return pgTime(time.Now())
}

func approvedAt(status string) pgtype.Timestamptz {
	if status != conversion.Approved {
		return pgtype.Timestamptz{}
	}
	return pgTime(time.Now())
}

func sameMoney(row dbgen.Conversion, in integration.Normalized, calc commission.Result) bool {
	payout := calc.AdvertiserPayout
	if in.AdvertiserPayout != nil {
		payout = *in.AdvertiserPayout
	}
	return row.SaleAmount == in.SaleAmount && row.AdvertiserPayout == payout && row.PublisherCommission == calc.PublisherCommission
}

// expandURL fills {click_id}, {sub1}, {utm_source}… in the partner link. A query parameter whose whole value is a
// placeholder left empty (a link made without UTM, say) is dropped rather than sent as "utm_source=".
// The query is edited as text so the partner's own encoding and parameter order stay untouched.
func expandURL(dest string, values map[string]string) string {
	fill := func(s string) string {
		for k, v := range values {
			s = strings.ReplaceAll(s, "{"+k+"}", url.QueryEscape(v))
		}
		return s
	}
	base, frag, _ := strings.Cut(dest, "#")
	path, query, hasQuery := strings.Cut(base, "?")
	if !hasQuery {
		return fill(dest)
	}
	kept := make([]string, 0, 8)
	for _, part := range strings.Split(query, "&") {
		_, val, _ := strings.Cut(part, "=")
		if strings.HasPrefix(val, "{") && strings.HasSuffix(val, "}") && !strings.Contains(val[1:len(val)-1], "{") {
			if v, known := values[val[1:len(val)-1]]; known && strings.TrimSpace(v) == "" {
				continue
			}
		}
		kept = append(kept, fill(part))
	}
	out := fill(path)
	if len(kept) > 0 {
		out += "?" + strings.Join(kept, "&")
	}
	if frag != "" || strings.Contains(dest, "#") {
		out += "#" + fill(frag)
	}
	return out
}

func newCode() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func readPayload(r *http.Request) (map[string]string, string, error) {
	out := map[string]string{}
	for k, v := range r.URL.Query() {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, "", err
	}
	raw := string(body)
	if len(body) == 0 {
		return out, r.URL.RawQuery, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil, raw, err
	}
	for k, v := range obj {
		switch n := v.(type) {
		case string:
			out[k] = n
		case json.Number:
			out[k] = n.String()
		case bool:
			out[k] = strconv.FormatBool(n)
		default:
			b, _ := json.Marshal(n)
			out[k] = string(b)
		}
	}
	return out, raw, nil
}

var (
	errOrderConflict = errors.New("financial conflict")
	errCap           = errors.New("cap")
)

// resolvePostbackStatus reads the partner's status the way the project's status map (tab Trạng thái) is written,
// so a partner that pushes notifications (FE Credit) needs no extra set-up:
//   - grouped keys first ("<group> · <status>", then "<group>") when the payload carries the group field,
//   - then the status alone, then any grouped key ending in " · <status>",
//   - an empty status is "(trống)"; a value never seen before joins the map as pending for the owner to assign.
//
// The chosen value is put on mapping.Status for this one payload.
func (s *Server) resolvePostbackStatus(ctx context.Context, tenant, project uuid.UUID, payload map[string]string, mapping *integration.Mapping, psm projectStatusMap) {
	field := mapping.Fields["status"]
	if field == "" || payload[field] == "" {
		field = "status"
	}
	raw := strings.TrimSpace(payload[field])
	key := raw
	if key == "" {
		key = "(trống)"
		payload[field] = key
	}
	lower := strings.ToLower(key)
	tries := []string{}
	if psm.GroupField != "" {
		if g := strings.TrimSpace(payload[psm.GroupField]); g != "" {
			tries = append(tries, g+" · "+key, g)
		}
	}
	tries = append(tries, key)
	for _, t := range tries {
		if v := lookupStatus(psm.Map, t); v != "" {
			mapping.Status[lower] = v
			return
		}
	}
	for k, v := range psm.Map {
		if strings.HasSuffix(strings.ToLower(k), " · "+lower) {
			mapping.Status[lower] = v
			return
		}
	}
	if _, known := mapping.Status[lower]; known {
		return // the partner's built-in words or the defaults already know it
	}
	if psm.Map == nil {
		psm.Map = map[string]string{}
	}
	psm.Map[key] = "pending"
	_ = s.saveProjectStatuses(ctx, tenant, project, psm)
	mapping.Status[lower] = "pending"
}
