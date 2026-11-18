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
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/3rdvn/affiliate-saas/backend/internal/click"
	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	"github.com/3rdvn/affiliate-saas/backend/internal/conversion"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	"github.com/3rdvn/affiliate-saas/backend/internal/ledger"
	"github.com/3rdvn/affiliate-saas/backend/internal/licensing"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/3rdvn/affiliate-saas/backend/internal/usage"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// deadLink answers a short link that is switched off or whose campaign is paused. A customer opening it in a browser
// gets a small page in Vietnamese, not the API's JSON (Prod review, 2026-11-12: 92 such visits in 3 days); API
// callers still get the JSON error. Status stays 404.
func deadLink(w http.ResponseWriter, r *http.Request, reason string) {
	if !strings.Contains(r.Header.Get("Accept"), "text/html") {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", reason)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNotFound)
	_, _ = io.WriteString(w, deadLinkPage)
}

const deadLinkPage = `<!doctype html><html lang="vi"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>Link không còn hoạt động</title><style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f6f4fb;color:#1c1630;font:16px/1.5 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif}main{max-width:420px;margin:24px;padding:32px 28px;background:#fff;border:1px solid #e4dff0;border-radius:18px;text-align:center}h1{margin:0 0 8px;font-size:20px}p{margin:0;color:#655d78}@media(prefers-color-scheme:dark){body{background:#0b0914;color:#f4f2fb}main{background:#120b22;border-color:#281c40}p{color:#9b96b0}}</style></head><body><main><h1>Link không còn hoạt động</h1><p>Chương trình này đã tạm dừng hoặc link đã được tắt. Bạn vui lòng liên hệ người đã gửi link để nhận link mới.</p></main></body></html>`

// subAliases: other names partners give sub1…sub5 on the link they send traffic to (owner, 2026-11-18: Dinos sends
// ?s1=<their click id>&s2=<affiliate id>; HUB read only sub1, kept the link's own "click_id" text, and their
// postback came back without a click id). sub1 wins when both are there.
var subAliases = map[string][]string{"sub1": {"s1"}, "sub2": {"s2"}, "sub3": {"s3"}, "sub4": {"s4"}, "sub5": {"s5"}}

func (s *Server) trackClick(w http.ResponseWriter, r *http.Request) {
	link, err := s.lite.trackingLinkByCode(r.Context(), chi.URLParam(r, "code"))
	if err != nil || link.Status != "active" {
		deadLink(w, r, "tracking link not found")
		return
	}
	ok, err := s.moduleOn(r.Context(), link.TenantID, "tracking")
	if err != nil || !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "tracking is not licensed")
		return
	}
	camp, err := s.q.GetCampaign(r.Context(), dbgen.GetCampaignParams{ID: link.CampaignID, TenantID: link.TenantID})
	if err != nil || camp.Status != "active" {
		deadLink(w, r, "campaign is not active")
		return
	}
	publicID, err := click.NewPublicID()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	sub := func(q, fallback string) string {
		names := []string{q}
		if alias, ok := subAliases[q]; ok {
			names = append(names, alias...)
		}
		for _, name := range names {
			if v := strings.TrimSpace(r.URL.Query().Get(name)); v != "" {
				return trim(v, 255) // Review 2026-11-02: anyone can call this open link; keep a click row small
			}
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
		// A partner that pulled the link appends its own tracking (Tài liệu API → Gắn tracking): sub1…sub5 and
		// utm_* on the link override what the link was created with, are kept on the click and come back in the
		// Partner API and postbacks.
		"utm_source": sub("utm_source", link.UtmSource), "utm_medium": sub("utm_medium", link.UtmMedium),
		"utm_campaign": sub("utm_campaign", link.UtmCampaign), "utm_content": sub("utm_content", link.UtmContent),
		"utm_term": sub("utm_term", link.UtmTerm),
	}
	// The campaign's current partner link, so editing the campaign updates every Publisher link already handed out.
	dest := expandURL(camp.DestinationUrl, values)
	// Internal projects (Lotte DS, SFinance TSA): the link opens our own landing form instead of the partner's site,
	// and the customer's form comes back as a lead of this click — this link, this member (intake_leads.go).
	if s.intakeProjects(r.Context(), link.TenantID)[link.ProjectID] != "" {
		dest = strings.TrimRight(s.appBase(r), "/") + "/dk/" + publicID
	}
	row, err := s.q.InsertClick(r.Context(), dbgen.InsertClickParams{
		PublicID: publicID, TenantID: link.TenantID, TrackingLinkID: link.ID, PublisherID: link.PublisherID,
		CampaignID: link.CampaignID, ProjectID: link.ProjectID, Ip: platformhttp.ClientIP(r),
		UserAgent: trim(r.UserAgent(), 300), Referer: trim(r.Referer(), 500), Destination: dest,
		Sub1: values["sub1"], Sub2: values["sub2"], Sub3: values["sub3"], Sub4: values["sub4"], Sub5: values["sub5"],
		UtmSource: trim(values["utm_source"], 255), UtmMedium: trim(values["utm_medium"], 255), UtmCampaign: trim(values["utm_campaign"], 255),
		UtmContent: trim(values["utm_content"], 255), UtmTerm: trim(values["utm_term"], 255),
		RawQuery: trim(r.URL.RawQuery, 2000), // what the click arrived with (Đối soát → Nhật ký, owner 2026-11-18)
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
	// A partner's "test postback" button sends its macros unfilled: answer 200 so the partner marks the link as
	// working; nothing is recorded as an order (event "test").
	if out.test {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"test": true, "recorded": false, "message": out.msg})
		return
	}
	if out.sync {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"accepted": true, "sync": true})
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
		goSafe("money_http:158", func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if src, err := s.deeplinkSourceFor(ctx, camp.TenantID, camp.ProjectID); err == nil {
				_ = s.readLeadDetail(ctx, src, id, payload["id"])
			}
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out.result)
}

type ingestOutcome struct {
	result    map[string]any
	aerr      error // the order was refused; status / code / msg say how
	invalid   bool  // no order id or no known status: recorded as a rejected event
	test      bool  // the partner's macros are unfilled (a "test" button): answered 200, recorded as a test event
	norm      integration.Normalized
	sync      bool // answered by running the project's ACCESSTRADE sync (postbackRingsSync)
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
	// owner, 2026-11-04: Permate (pmrevo) may send the click / member macro unfilled ("{click_sub}", "{aff_sub}").
	// Before, the whole order was refused ("click does not belong to this campaign" / invalid publisher); now such a
	// value counts as empty, the member is looked up by sync.member_sub below, and the order is still recorded (with
	// no member / click when none is found).
	if nerr == nil {
		norm.ClickID = clearUnfilledMacro(norm.ClickID)
		norm.PublisherID = clearUnfilledMacro(norm.PublisherID)
	}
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
	out.norm = norm
	// A project that takes its orders from the ACCESSTRADE API (owner, 2026-10-19: AT pushed postbacks with
	// click_id=aff_sub and its conversion id, which the order rows keep as "at:<id>"): the postback only rings the
	// bell — the API sync runs now and brings the order in the one way it always does (no second copy).
	if unfilledMacro(payload, mapping) == "" && s.postbackRingsSync(ctx, camp) {
		out.sync = true
		out.msg = "Dự án lấy đơn qua API ACCESSTRADE: đã nhận postback và chạy đồng bộ API ngay; đơn cập nhật theo dữ liệu API."
		if dry, _ := ctx.Value(dryRunKey{}).(bool); dry {
			return out, nil
		}
		_, _ = s.q.InsertPostbackEvent(ctx, dbgen.InsertPostbackEventParams{
			TenantID: camp.TenantID, CampaignID: camp.ID, RawBody: trim(raw, 8000), Normalized: `{"sync":"accesstrade"}`, Result: "accepted",
		})
		s.ringSync(camp.TenantID, camp.ProjectID)
		return out, nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	q := s.q.WithTx(tx)
	// The postback link opened as it is (a browser, a "test" button): the partner's macros are still there.
	if macro := unfilledMacro(payload, mapping); macro != "" {
		out.test, out.invalid, out.msg = true, true, "Đã nhận postback thử: "+macro+" chưa được đối tác điền giá trị nên không ghi thành đơn. Postback thật từ đối tác sẽ có giá trị và được ghi nhận."
		_, _ = q.InsertPostbackEvent(ctx, dbgen.InsertPostbackEventParams{
			TenantID: camp.TenantID, CampaignID: camp.ID, RawBody: trim(raw, 8000), Result: "test", Error: out.msg,
		})
		return out, endPostbackTx(ctx, tx)
	}
	if nerr != nil {
		_, _ = q.InsertPostbackEvent(ctx, dbgen.InsertPostbackEventParams{
			TenantID: camp.TenantID, CampaignID: camp.ID, RawBody: trim(raw, 8000), Result: "rejected", Error: nerr.Error(),
		})
		out.invalid, out.msg = true, nerr.Error()
		return out, endPostbackTx(ctx, tx)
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
	if err := endPostbackTx(ctx, tx); err != nil {
		return out, err
	}
	return out, nil
}

// postbackRingsSync: the project reads its orders from the ACCESSTRADE API and that sync is on.
func (s *Server) postbackRingsSync(ctx context.Context, camp dbgen.GetCampaignByTokenHashRow) bool {
	cfg, _ := s.partnerSyncView(ctx, camp.TenantID, camp.ProjectID)
	return cfg.Enabled && (cfg.Source == "accesstrade" || (cfg.Source == "" && cfg.Merchant != ""))
}

var (
	ringMu   sync.Mutex
	ringLast = map[uuid.UUID]time.Time{}
)

// ringSync runs one project's API sync now, at most once every 45 s (a batch of postbacks rings once; ACCESSTRADE
// rate-limits its API). A sync already running (the scheduled round) is left alone.
func (s *Server) ringSync(tenant, project uuid.UUID) {
	ringMu.Lock()
	if time.Since(ringLast[project]) < 45*time.Second {
		ringMu.Unlock()
		return
	}
	ringLast[project] = time.Now()
	ringMu.Unlock()
	goSafe("money_http:333", func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		if _, err := s.syncProject(ctx, tenant, project); err != nil {
			s.log.Info("postback sync", "project", project, "err", err)
		}
	})
}

// A dry run (Tích hợp → Thử postback) goes through every step of a real postback in its one transaction and rolls
// it back at the end: nothing is recorded, not even the postback event.
type dryRunKey struct{}

func withDryRun(ctx context.Context) context.Context {
	return context.WithValue(ctx, dryRunKey{}, true)
}

func endPostbackTx(ctx context.Context, tx pgx.Tx) error {
	if dry, _ := ctx.Value(dryRunKey{}).(bool); dry {
		return tx.Rollback(ctx)
	}
	return tx.Commit(ctx)
}

var macroValue = regexp.MustCompile(`^\{[A-Za-z0-9_]+\}$`)

// macroInside: a partner macro anywhere in the value ("{click_uuid}_{event_id}").
var macroInside = regexp.MustCompile(`\{[A-Za-z0-9_]+\}`)

// clearUnfilledMacro: "" when the whole value is still a partner macro ("{click_sub}"), else the value unchanged.
func clearUnfilledMacro(v string) string {
	if macroValue.MatchString(strings.TrimSpace(v)) {
		return ""
	}
	return v
}

// unfilledMacro: the order id or status still reads like a partner macro ("{transaction_id}"); "" when filled.
func unfilledMacro(payload map[string]string, mapping integration.Mapping) string {
	for _, key := range []string{"external_order_id", "status"} {
		for _, field := range []string{key, mapping.Fields[key]} {
			v := strings.TrimSpace(payload[field])
			if field == "" || v == "" {
				continue
			}
			// owner, 2026-11-04: Permate's test postback sends external_order_id "{click_uuid}_{event_id}" (two macros
			// joined), which the whole-value check let through; with unfilled click / member macros now cleared it would
			// be recorded as a junk pending order. The order id counts as unfilled when it holds any macro at all.
			if macroValue.MatchString(v) || (key == "external_order_id" && macroInside.MatchString(v)) {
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
	// An update that names no member or click (a lead processed by hand, a partner status without our click id)
	// keeps the ones the order already has — they were written over with nothing (owner, 2026-10-10: a rejected
	// lead lost its member).
	if publisherID == uuid.Nil && clickID == uuid.Nil {
		if prev, err := q.GetConversionByOrder(ctx, dbgen.GetConversionByOrderParams{TenantID: view.TenantID, CampaignID: view.ID, ExternalOrderID: in.ExternalOrderID}); err == nil {
			if prev.PublisherID.Valid {
				publisherID = uuid.UUID(prev.PublisherID.Bytes)
			}
			if prev.ClickID.Valid {
				clickID = uuid.UUID(prev.ClickID.Bytes)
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
	// A refused / cancelled order the partner moves on again (owner, 2026-10-24: an FE lead mapped to Từ chối at "App
	// download" went on to PL Disbursed but stayed refused) opens again — as long as it never earned anything.
	if (existing.Status == conversion.Rejected || existing.Status == conversion.Cancelled) &&
		(in.Status == conversion.Pending || in.Status == conversion.Hold || in.Status == conversion.Approved) {
		if _, err := q.GetEarningByConversion(ctx, dbgen.GetEarningByConversionParams{TenantID: view.TenantID, ConversionID: existing.ID}); isNotFound(err) {
			if n, err := q.SetConversionStatus(ctx, dbgen.SetConversionStatusParams{ID: existing.ID, TenantID: view.TenantID, Status: conversion.Pending, Status_2: existing.Status}); err != nil {
				return nil, err
			} else if n == 1 {
				existing.Status = conversion.Pending
			}
		}
	}
	// The partner moves an approved order back (to pending, hold or rejected): follow it while nothing was booked.
	if existing.Status == conversion.Approved && (in.Status == conversion.Pending || in.Status == conversion.Hold || in.Status == conversion.Rejected) {
		return s.unapproveUnbooked(ctx, q, existing, in.Status, mergeLeadParams(existing.Metadata, in.Params))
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
	// No commission is booked when an order is approved (owner, 2026-10-11: "t chưa cộng hoa hồng mà nó chỉ cần duyệt
	// là tự có hoa hồng dô ví"): members are paid what the owner uploads per period (payout_import.go).
	if s.autoEarnings(ctx, row.TenantID) {
		if err := s.bookEarning(ctx, q, row, pub); err != nil {
			return err
		}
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

// autoEarnings: book a commission (ledger + earnings, "Có thể chi") for every approved order. Off unless the unit
// switches it on (setting auto_earnings = "on").
func (s *Server) autoEarnings(ctx context.Context, tenant uuid.UUID) bool {
	v, _ := s.lite.TenantSetting(ctx, tenant, "auto_earnings")
	return v == "on"
}

// bookEarning: the ledger entry and the member's and managers' earnings of one approved order (earning_plan.go).
func (s *Server) bookEarning(ctx context.Context, q *dbgen.Queries, row dbgen.Conversion, pub uuid.UUID) error {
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
	want := s.orderEarnings(ctx, row.TenantID, row.ID, row.CampaignID, row.ProjectID, pub, row.SaleAmount, row.PublisherCommission, metadataParams(row.Metadata), approved)
	_, err := syncEarnings(ctx, q.Conn(), row.TenantID, row.ID, pub, row.AdvertiserPayout, want, true)
	return err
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
		// A commission booked in the ledger (auto_earnings on) but no earning rows: as before, refused — cancelling here
		// would leave the ledger entry with no clawback (QA 2026-11-07).
		var booked bool
		if err := q.Conn().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ledger_entries WHERE tenant_id = $1 AND conversion_id = $2 AND kind = 'earning')`, row.TenantID, row.ID).Scan(&booked); err != nil {
			return nil, err
		}
		if booked {
			return nil, errors.New("approved order has no earning")
		}
		// No commission booked (auto_earnings off — members are paid through Đối soát nhân sự): cancel the order and
		// clear its numbers, unless a member statement holding it is locked or paid (owner, 2026-11-07, Mời CTV: an
		// approved order could not be cancelled at all, "approved order has no earning").
		return s.cancelUnbooked(ctx, q, row)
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

// cancelUnbooked: an approved order with no earnings becomes cancelled with nothing owed — refused (errOrderConflict)
// while a member statement holding it is locked, paid or on a payment order.
func (s *Server) cancelUnbooked(ctx context.Context, q *dbgen.Queries, row dbgen.Conversion) (map[string]any, error) {
	if held, err := onHeldStatement(ctx, q, row.ID); err != nil {
		return nil, err
	} else if held {
		return nil, errOrderConflict
	}
	tag, err := q.Conn().Exec(ctx, `UPDATE conversions SET status = 'cancelled', publisher_commission = 0, network_revenue = 0, advertiser_payout = 0, updated_at = now()
WHERE id = $1 AND tenant_id = $2 AND status = 'approved'`, row.ID, row.TenantID)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, errors.New("could not cancel conversion")
	}
	return map[string]any{"id": row.ID, "status": conversion.Cancelled, "idempotent": false}, nil
}

// unapproveUnbooked: an approved order goes back to pending / hold / rejected / cancelled when the partner (or a
// changed status map) says so — only while nothing was booked on it: no earning rows, no commission in the ledger,
// not on a locked / paid member statement (owner, 2026-11-13: VPBank UPL orders stayed "Đã duyệt" after the map
// was set right to 0 Chờ duyệt — "đổi xong đéo ăn"). Otherwise errOrderConflict, and the order stays as it is.
// metadata: the order's new metadata ("" keeps it).
func (s *Server) unapproveUnbooked(ctx context.Context, q *dbgen.Queries, row dbgen.Conversion, to, metadata string) (map[string]any, error) {
	if row.Status != conversion.Approved {
		return nil, errOrderConflict
	}
	var booked bool
	if err := q.Conn().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM earnings WHERE tenant_id = $1 AND conversion_id = $2)
OR EXISTS (SELECT 1 FROM ledger_entries WHERE tenant_id = $1 AND conversion_id = $2)`, row.TenantID, row.ID).Scan(&booked); err != nil {
		return nil, err
	}
	if booked {
		return nil, errOrderConflict
	}
	if to == conversion.Cancelled {
		return s.cancelUnbooked(ctx, q, row)
	}
	if held, err := onHeldStatement(ctx, q, row.ID); err != nil {
		return nil, err
	} else if held {
		return nil, errOrderConflict
	}
	money := ""
	if to == conversion.Rejected {
		money = ", publisher_commission = 0, network_revenue = 0, advertiser_payout = 0"
	}
	if metadata == "" {
		metadata = row.Metadata
	}
	tag, err := q.Conn().Exec(ctx, `UPDATE conversions SET status = $3, metadata = $4, approved_at = NULL, updated_at = now()`+money+`
WHERE id = $1 AND tenant_id = $2 AND status = 'approved'`, row.ID, row.TenantID, to, metadata)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() != 1 {
		return nil, errOrderConflict
	}
	return map[string]any{"id": row.ID, "status": to, "idempotent": false}, nil
}

// onHeldStatement: the order sits on a member statement that is locked, paid or on a payment order.
func onHeldStatement(ctx context.Context, q *dbgen.Queries, id uuid.UUID) (bool, error) {
	db := q.Conn()
	var hasItems, hasLines bool
	if err := db.QueryRow(ctx, `SELECT to_regclass('member_statement_items') IS NOT NULL, to_regclass('payment_order_statement_lines') IS NOT NULL`).Scan(&hasItems, &hasLines); err != nil {
		return false, err
	}
	if hasItems {
		onOrder := "false"
		if hasLines {
			onOrder = "EXISTS (SELECT 1 FROM payment_order_statement_lines l WHERE l.statement_id = ms.id)"
		}
		var held bool
		if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM member_statement_items i JOIN member_statements ms ON ms.id = i.statement_id
WHERE i.conversion_id = $1 AND (ms.status = 'locked' OR ms.paid_at IS NOT NULL OR ms.paid_order IS NOT NULL OR `+onOrder+`))`, id).Scan(&held); err != nil {
			return false, err
		}
		return held, nil
	}
	return false, nil
}

func (s *Server) listConversions(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "conversions", "conversions.read") {
		return
	}
	s.writeConversionList(w, r, false)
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
	// Lead & Deeplink projects (FE Credit) keep their own report and stay out of the Lead report; since 2026-10-23
	// they are in Đơn hàng too (owner: "t mún nhập cái FE dô Đơn hàng").
	deeplink := map[uuid.UUID]bool{}
	if approvedOnly {
		deeplink = s.deeplinkProjects(r.Context(), tenantID)
	}
	// ?limit=N: only the newest N (the phone home's "Đơn gần đây"), with the campaign name.
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit < 0 || limit > 50 {
		limit = 0
	}
	// Ngày cập nhật (owner, 2026-10-23): when the order last changed (status, amount, member).
	// Ngày duyệt / giải ngân (2026-10-23): when the order became approved — the partner's approval time, else
	// approvalMomentSQL (never HUB's updated_at: 2026-10-24, TinVay's whole approved list sat on 23/10).
	updated, approvedOn := map[uuid.UUID]time.Time{}, map[uuid.UUID]time.Time{}
	real := s.realApprovalProjects(r.Context(), tenantID)
	if real == nil {
		real = []uuid.UUID{}
	}
	if res, err := s.pool.Query(r.Context(), `SELECT c.id, c.updated_at, CASE WHEN c.status IN ('approved', 'paid') OR (c.metadata ~ '^\s*\{' AND c.metadata::jsonb #>> '{params,_biz_status}' IN ('da_duyet', 'da_giai_ngan'))
  THEN CASE WHEN c.project_id = ANY($3) THEN c.created_at WHEN c.project_id = ANY($2) THEN coalesce(c.approved_at, `+approvalMomentSQL+`) ELSE `+approvalMomentSQL+` END END
FROM conversions c WHERE c.tenant_id = $1`, tenantID, real, s.orderDateProjects(r.Context(), tenantID)); err == nil {
		for res.Next() {
			var id uuid.UUID
			var at time.Time
			var ok *time.Time
			if res.Scan(&id, &at, &ok) == nil {
				updated[id] = at.UTC()
				if ok != nil {
					approvedOn[id] = ok.UTC()
				}
			}
		}
		res.Close()
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if limit > 0 && len(out) >= limit {
			break
		}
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
			"created_at": row.CreatedAt.Time.UTC(), "updated_at": updated[row.ID],
		})
		if at, ok := approvedOn[row.ID]; ok {
			out[len(out)-1]["approved_on"] = at
		}
	}
	if limit > 0 {
		names := map[uuid.UUID]string{}
		if res, err := s.pool.Query(r.Context(), `SELECT id, name FROM campaigns WHERE tenant_id = $1`, tenantID); err == nil {
			for res.Next() {
				var id uuid.UUID
				var name string
				if res.Scan(&id, &name) == nil {
					names[id] = name
				}
			}
			res.Close()
		}
		for _, item := range out {
			if id, ok := item["campaign_id"].(uuid.UUID); ok {
				item["campaign_name"] = names[id]
			}
		}
	}
	// An Advertiser's own customers are shown in full to someone the admin let process leads.
	s.attachLeadFields(r.Context(), tenantID, out, !scope.All && !(scope.Advertiser && s.can(r, "leads.manage")))
	// Internal leads: phone and ID number in full only for the admin and the assignee (intake_leads.go).
	s.maskIntakeRows(r, tenantID, out)
	s.attachLineCuts(r, tenantID, out)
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
	// Booked commission is off (postEarning): what was booked before stays for the admin to look at, members no longer
	// see it — their commission is what the owner uploads per period.
	if !s.autoEarnings(r.Context(), tenantID) && !s.isUnitAdmin(r) {
		platformhttp.WriteData(w, http.StatusOK, []map[string]any{})
		return
	}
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
	ctx := r.Context()
	tenantID, _ := platformhttp.TenantID(ctx)
	// Báo cáo Click (owner, 2026-10-11): time, click code, campaign, device, IP and how it came — Trực tiếp when the
	// link was opened straight (no page sent the visitor: typed, pasted, Zalo/Messenger chat), Gián tiếp when another
	// page (Facebook, Google…) led to it. Links carry no names (owner: "Link làm gì có tên").
	// ?publisher=<id>: one member's clicks (their Hiệu suất tab), so the newest-20000 cap covers only theirs.
	var only *uuid.UUID
	if v := r.URL.Query().Get("publisher"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			badRequest(w, r, "invalid publisher")
			return
		}
		only = &id
	}
	// Owner, 2026-11-18: also the link, the page that sent the click, sub1–sub5, utm_* and the order it led to.
	clicks, err := s.readClicks(ctx, tenantID, s.dataScope(r), only, nil, nil, nil, 20000)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	links := s.linkNames(ctx, tenantID)
	out := make([]map[string]any, 0, len(clicks))
	for _, c := range clicks {
		via := "Trực tiếp"
		if strings.TrimSpace(c.Referer) != "" {
			via = "Gián tiếp"
		}
		out = append(out, map[string]any{
			"id": c.ID, "click_id": c.Public, "campaign_id": c.Campaign, "link_id": c.Link, "link": links[c.Link],
			"publisher_id": c.Publisher, "publisher_name": c.PublisherName, "occurred_at": c.At, "ip": c.IP, "device": deviceOf(c.UA), "via": via,
			"source": refererSource(c.Referer), "referer": c.Referer,
			"sub1": c.Sub1, "sub2": c.Sub2, "sub3": c.Sub3, "sub4": c.Sub4, "sub5": c.Sub5,
			"utm_source": c.UtmSource, "utm_medium": c.UtmMedium, "utm_campaign": c.UtmCampaign, "utm_content": c.UtmContent, "utm_term": c.UtmTerm,
			"order": c.Order, "order_status": orderStatusVN[c.OrderStatus],
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

// deviceOf: the kind of device and its system, from the browser's user agent ("Điện thoại · Android").
func deviceOf(ua string) string {
	u := strings.ToLower(ua)
	if u == "" {
		return ""
	}
	osName := ""
	switch {
	case strings.Contains(u, "android"):
		osName = "Android"
	case strings.Contains(u, "iphone") || strings.Contains(u, "ipad") || strings.Contains(u, "ipod"):
		osName = "iOS"
	case strings.Contains(u, "windows"):
		osName = "Windows"
	case strings.Contains(u, "mac os x") || strings.Contains(u, "macintosh"):
		osName = "macOS"
	case strings.Contains(u, "linux"):
		osName = "Linux"
	}
	kind := "Máy tính"
	switch {
	case strings.Contains(u, "bot") || strings.Contains(u, "crawl") || strings.Contains(u, "spider") || strings.Contains(u, "facebookexternalhit"):
		kind = "Bot"
	case strings.Contains(u, "ipad") || strings.Contains(u, "tablet") || (strings.Contains(u, "android") && !strings.Contains(u, "mobile")):
		kind = "Máy tính bảng"
	case strings.Contains(u, "mobi") || strings.Contains(u, "iphone") || strings.Contains(u, "ipod"):
		kind = "Điện thoại"
	}
	if osName == "" {
		return kind
	}
	return kind + " · " + osName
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
