package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/3rdvn/affiliate-saas/backend/internal/conversion"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Internal projects (owner, 2026-10-09): Lotte Finance DS and SFinance Luồng TSA have no partner link. A member who
// joined the campaign meets the customer and types them in; each customer is a lead (an order of the project,
// pending, valued at the loan amount), processed on the Lead page and listed in the orders report like any order.
// The project's config file marks it ("intake": {"prefix": "LF"}); lead codes run LF-000001, LF-000002… per project.
// The Lead page serves only these projects. A customer's phone and ID number are shown in full only to the admin and
// to the person the admin assigned the lead to; everyone else sees them masked. One ID number, one lead per project.

type intakeConfig struct {
	Prefix string `json:"prefix"`
	Color  string `json:"color,omitempty"` // the landing's accent (#rrggbb), the partner's colour
	Form   string `json:"form,omitempty"`  // which fields the landing asks: "" (Lotte / SFinance) | "mafc"
}

// MAFC ID Card (owner, 2026-10-11): name, birth date (22 full years old, to the day), ID number, phone, issue date
// and place, loan amount; and three things the customer confirms: they agreed to share their personal data on
// MAFC's site, they installed My Finance, signed up and passed the NFC check, and they accept a consulting call.
const (
	intakeFormMAFC = "mafc"
	mafcMinAge     = 22
	mafcDataURL    = "https://dulieucanhan.mafc.vn/"
)

var mafcIssuePlaces = map[string]string{
	"CCS":            "Cục Cảnh sát (CCS)",
	"CTCCSQLHCVTTXH": "Cục trưởng Cục Cảnh sát QLHC về TTXH",
}

var intakeColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

var intakeCustomerTypes = map[string]string{
	"salary":    "Khách hàng có thu nhập từ lương",
	"freelance": "Khách hàng làm tự do",
	"insurance": "Khách hàng thuộc diện BHNT",
}

var (
	intakeIDRe     = regexp.MustCompile(`^\d{12}$`)
	intakePhoneRe  = regexp.MustCompile(`^0\d{9}$`)
	intakePrefixRe = regexp.MustCompile(`^[A-Z]{2,4}$`)
)

// intakeProjects: project id → lead code prefix, for the unit's internal projects.
func (s *Server) intakeProjects(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT project_id FROM campaigns WHERE tenant_id = $1`, tenant)
	if err != nil {
		return out
	}
	var projects []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			projects = append(projects, id)
		}
	}
	rows.Close()
	for _, id := range projects {
		if f := s.projectConfigOK(ctx, tenant, id); f != nil && f.Intake != nil && intakePrefixRe.MatchString(f.Intake.Prefix) {
			out[id] = f.Intake.Prefix
		}
	}
	return out
}

func (s *Server) isUnitAdmin(r *http.Request) bool {
	if platformhttp.PlatformRole(r.Context()) != "" {
		return true
	}
	member, ok := platformhttp.TenantUserID(r.Context())
	return ok && s.lite.memberRoleCode(r.Context(), member) == "admin"
}

type intakeInput struct {
	Name         string `json:"full_name"`
	DOB          string `json:"dob"`
	IDNumber     string `json:"id_number"`
	Phone        string `json:"phone"`
	CustomerType string `json:"customer_type"`
	Province     string `json:"province"`
	LoanAmount   int64  `json:"loan_amount"`
	LoanTerm     int    `json:"loan_term"`
	IssueDate    string `json:"id_issue_date"`
	IssuePlace   string `json:"id_issue_place"`
}

func parseIntakeDate(v string) (time.Time, error) {
	v = strings.TrimSpace(v)
	if strings.Contains(v, "/") {
		return time.Parse("2/1/2006", v)
	}
	return time.Parse("2006-01-02", v)
}

// cleanIntakeMAFC checks the MAFC form; dates come back as yyyy-mm-dd.
func cleanIntakeMAFC(in intakeInput, now time.Time) (intakeInput, string) {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		return in, "Nhập họ và tên (tối đa 100 ký tự)"
	}
	today := time.Date(now.In(vnZone).Year(), now.In(vnZone).Month(), now.In(vnZone).Day(), 0, 0, 0, 0, time.UTC)
	born, err := parseIntakeDate(in.DOB)
	if err != nil || !born.Before(today) || born.Year() < 1900 {
		return in, "Ngày sinh không hợp lệ (dd/mm/yyyy)"
	}
	if born.AddDate(mafcMinAge, 0, 0).After(today) {
		return in, fmt.Sprintf("Khách hàng phải đủ %d tuổi (tính đủ ngày, tháng, năm sinh)", mafcMinAge)
	}
	in.DOB = born.Format("2006-01-02")
	in.IDNumber = strings.ReplaceAll(strings.TrimSpace(in.IDNumber), " ", "")
	if !intakeIDRe.MatchString(in.IDNumber) {
		return in, "Số CCCD gồm đúng 12 chữ số"
	}
	phone, ok := normalizePhone(in.Phone)
	in.Phone = phone
	if !ok || !intakePhoneRe.MatchString(in.Phone) {
		return in, "Số điện thoại gồm 10 chữ số, bắt đầu bằng 0"
	}
	issued, err := parseIntakeDate(in.IssueDate)
	if err != nil || issued.After(today) || !issued.After(born) {
		return in, "Ngày cấp CCCD không hợp lệ (dd/mm/yyyy)"
	}
	in.IssueDate = issued.Format("2006-01-02")
	if _, ok := mafcIssuePlaces[in.IssuePlace]; !ok {
		return in, "Chọn nơi cấp CCCD"
	}
	if in.LoanAmount <= 0 || in.LoanAmount > 100_000_000_000 {
		return in, "Nhập số tiền vay"
	}
	in.CustomerType, in.Province, in.LoanTerm = "", "", 0
	return in, ""
}

// intakeForm: which form a project's landing uses.
func (s *Server) intakeForm(ctx context.Context, tenant, project uuid.UUID) string {
	if f := s.projectConfigOK(ctx, tenant, project); f != nil && f.Intake != nil && f.Intake.Form == intakeFormMAFC {
		return intakeFormMAFC
	}
	return ""
}

// cleanIntake checks the form; the date comes back as yyyy-mm-dd.
func cleanIntake(in intakeInput, now time.Time) (intakeInput, string) {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 {
		return in, "Nhập họ và tên khách (tối đa 100 ký tự)"
	}
	dob := strings.TrimSpace(in.DOB)
	var born time.Time
	var err error
	if strings.Contains(dob, "/") {
		born, err = time.Parse("2/1/2006", dob)
	} else {
		born, err = time.Parse("2006-01-02", dob)
	}
	if err != nil || !born.Before(now) || born.Year() < 1900 {
		return in, "Ngày sinh không hợp lệ (dd/mm/yyyy)"
	}
	in.DOB = born.Format("2006-01-02")
	in.IDNumber = strings.ReplaceAll(strings.TrimSpace(in.IDNumber), " ", "")
	if !intakeIDRe.MatchString(in.IDNumber) {
		return in, "Số CCCD gồm đúng 12 chữ số"
	}
	phone, ok := normalizePhone(in.Phone)
	in.Phone = phone
	if !ok || !intakePhoneRe.MatchString(in.Phone) {
		return in, "Số điện thoại gồm 10 chữ số, bắt đầu bằng 0"
	}
	if _, ok := intakeCustomerTypes[in.CustomerType]; !ok {
		return in, "Chọn loại khách hàng"
	}
	loadRefData()
	in.Province = strings.TrimSpace(in.Province)
	known := false
	for _, p := range refProvinces {
		if p.Name == in.Province {
			known = true
			break
		}
	}
	if !known {
		return in, "Chọn tỉnh / thành phố trong danh sách"
	}
	if in.LoanAmount <= 0 || in.LoanAmount > 100_000_000_000 {
		return in, "Nhập số tiền vay"
	}
	if in.LoanTerm <= 0 || in.LoanTerm > 600 {
		return in, "Nhập thời hạn vay (số tháng)"
	}
	return in, ""
}

var intakeLimiter = &windowLimiter{hits: map[string][]time.Time{}}

// intakeClick: the click behind a landing address, when it belongs to an internal project.
func (s *Server) intakeClick(ctx context.Context, public string) (dbgen.GetClickByPublicIDRow, string, bool) {
	cl, err := s.q.GetClickByPublicID(ctx, public)
	if err != nil {
		return cl, "", false
	}
	prefix := s.intakeProjects(ctx, cl.TenantID)[cl.ProjectID]
	return cl, prefix, prefix != ""
}

// GET /intake/{click} — public: what the landing shows (campaign name and banner), and whether this visit already sent.
func (s *Server) getIntakeForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cl, _, ok := s.intakeClick(ctx, chi.URLParam(r, "click"))
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Link không còn hiệu lực")
		return
	}
	camp, err := s.campaignRow(ctx, cl.TenantID, cl.CampaignID)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Link không còn hiệu lực")
		return
	}
	offer, _ := s.lite.Offer(ctx, cl.CampaignID)
	color := ""
	if f := s.projectConfigOK(ctx, cl.TenantID, cl.ProjectID); f != nil && f.Intake != nil && intakeColorRe.MatchString(f.Intake.Color) {
		color = f.Intake.Color
	}
	var used bool
	_ = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conversions WHERE click_id = $1)`, cl.ID).Scan(&used)
	view := map[string]any{"campaign_name": camp.Name, "banner_url": offer.BannerURL, "color": color, "sent": used}
	if form := s.intakeForm(ctx, cl.TenantID, cl.ProjectID); form == intakeFormMAFC {
		places := make([]map[string]string, 0, len(mafcIssuePlaces))
		for _, k := range []string{"CCS", "CTCCSQLHCVTTXH"} {
			places = append(places, map[string]string{"value": k, "label": mafcIssuePlaces[k]})
		}
		view["form"], view["min_age"], view["data_url"], view["issue_places"] = form, mafcMinAge, mafcDataURL, places
	}
	platformhttp.WriteData(w, http.StatusOK, view)
}

type intakeSubmit struct {
	intakeInput
	Consent bool `json:"consent"`
	// MAFC: the three confirmations.
	DataShared bool `json:"consent_data_share"`
	AppNFC     bool `json:"consent_app_nfc"`
	Call       bool `json:"consent_call"`
}

// POST /intake/{click} — public: the customer's form from the landing a member's link opened. One lead per visit;
// one lead per ID number in a project; it belongs to the link (and its member) the visit came through.
func (s *Server) submitIntakeForm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !intakeLimiter.allow("ip:"+platformhttp.ClientIP(r), 10, time.Hour) {
		tooMany(w, r)
		return
	}
	cl, prefix, ok := s.intakeClick(ctx, chi.URLParam(r, "click"))
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Link không còn hiệu lực")
		return
	}
	var body intakeSubmit
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	form := s.intakeForm(ctx, cl.TenantID, cl.ProjectID)
	var in intakeInput
	var msg string
	if form == intakeFormMAFC {
		switch {
		case !body.DataShared:
			badRequest(w, r, "Vui lòng xác nhận đã đồng ý chia sẻ dữ liệu cá nhân tại "+mafcDataURL)
			return
		case !body.AppNFC:
			badRequest(w, r, "Vui lòng xác nhận đã tải app My Finance, đăng ký và xác thực NFC thành công")
			return
		case !body.Call:
			badRequest(w, r, "Vui lòng đồng ý nhận cuộc gọi tư vấn")
			return
		}
		in, msg = cleanIntakeMAFC(body.intakeInput, time.Now())
	} else {
		if !body.Consent {
			badRequest(w, r, "Vui lòng đồng ý để chúng tôi liên hệ tư vấn")
			return
		}
		in, msg = cleanIntake(body.intakeInput, time.Now())
	}
	if msg != "" {
		badRequest(w, r, msg)
		return
	}
	camp, err := s.campaignRow(ctx, cl.TenantID, cl.CampaignID)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Link không còn hiệu lực")
		return
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	// One at a time per project: the next number and the ID-number check see every lead before this one.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, "intake:"+cl.ProjectID.String()); err != nil {
		writeInternal(w, r, err)
		return
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conversions WHERE click_id = $1)`, cl.ID).Scan(&taken); err != nil {
		writeInternal(w, r, err)
		return
	}
	if taken {
		platformhttp.WriteError(w, r, http.StatusConflict, "sent", "Bạn đã gửi đăng ký rồi")
		return
	}
	var dup bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conversions WHERE tenant_id = $1 AND project_id = $2 AND metadata::jsonb #>> '{params,id_number}' = $3)`, cl.TenantID, cl.ProjectID, in.IDNumber).Scan(&dup); err != nil {
		writeInternal(w, r, err)
		return
	}
	if dup {
		platformhttp.WriteError(w, r, http.StatusConflict, "duplicate", "Thông tin này đã được đăng ký")
		return
	}
	var last int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(substring(external_order_id FROM $3)::bigint), 0) FROM conversions WHERE tenant_id = $1 AND project_id = $2 AND external_order_id ~ $4`,
		cl.TenantID, cl.ProjectID, `^`+prefix+`-(\d+)$`, `^`+prefix+`-\d+$`).Scan(&last); err != nil {
		writeInternal(w, r, err)
		return
	}
	code := fmt.Sprintf("%s-%06d", prefix, last+1)
	params := map[string]string{
		"lead_code": code, "customer_name": in.Name, "dob": in.DOB, "id_number": in.IDNumber, "customer_phone": in.Phone,
		"customer_type": in.CustomerType, "customer_type_label": intakeCustomerTypes[in.CustomerType], "province": in.Province,
		"amount": strconv.FormatInt(in.LoanAmount, 10), "loan_term": strconv.Itoa(in.LoanTerm),
		"lead_time": time.Now().UTC().Format(time.RFC3339), "consent_at": time.Now().UTC().Format(time.RFC3339),
		"_link_id": cl.TrackingLinkID.String(), "sync_source": "landing",
	}
	if form == intakeFormMAFC {
		at := time.Now().UTC().Format(time.RFC3339)
		delete(params, "customer_type")
		delete(params, "customer_type_label")
		delete(params, "province")
		delete(params, "loan_term")
		params["id_issue_date"], params["id_issue_place"], params["id_issue_place_label"] = in.IssueDate, in.IssuePlace, mafcIssuePlaces[in.IssuePlace]
		params["consent_data_share_at"], params["consent_app_nfc_at"], params["consent_call_at"] = at, at, at
	}
	if _, err := s.applyOrder(ctx, s.q.WithTx(tx), camp, integration.Normalized{ExternalOrderID: code, Status: conversion.Pending, SaleAmount: in.LoanAmount, ClickID: cl.PublicID, Params: params}); err != nil {
		switch err.Error() {
		case "campaign is not accepting conversions":
			platformhttp.WriteError(w, r, http.StatusConflict, "closed", "Chương trình đang tạm dừng nhận đăng ký")
		case "publisher is not approved for this campaign", "publisher is not approved":
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Link không còn hiệu lực")
		default:
			writeInternal(w, r, err)
		}
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"sent": true})
}

// intakeView: the extra columns of an internal lead, masked for whoever is not the admin or its assignee.
func (s *Server) intakeView(ctx context.Context, meta string, full bool, names, links map[string]string) map[string]any {
	p := metadataParams(meta)
	phone, id := p["customer_phone"], p["id_number"]
	if !full {
		phone, id = maskValue(phone), maskValue(id)
	}
	term, _ := strconv.Atoi(p["loan_term"])
	amount, _ := strconv.ParseInt(p["amount"], 10, 64)
	return map[string]any{
		"lead_code": p["lead_code"], "customer_name": p["customer_name"], "dob": p["dob"], "id_number": id, "customer_phone": phone,
		"customer_type": p["customer_type"], "customer_type_label": p["customer_type_label"], "province": p["province"],
		"loan_amount": amount, "loan_term": term, "link_id": p["_link_id"], "link_name": links[p["_link_id"]],
		"id_issue_date": p["id_issue_date"], "id_issue_place": p["id_issue_place_label"],
		"assignee": p["_handler"], "assignee_name": names[p["_handler"]], "handled_note": p["_handled_note"], "full": full,
	}
}

// leadPeople: tenant_user id → display name, for the people named on leads.
func (s *Server) leadPeople(ctx context.Context, tenant uuid.UUID) map[string]string {
	out := map[string]string{}
	all, _ := s.memberNames(ctx, tenant)
	for id, n := range all {
		out[id.String()] = n.Name
	}
	return out
}

// GET /leads — the internal projects' leads, every status: every lead for the admin (who assigns them), only the
// leads assigned to them for anyone else who may process leads.
func (s *Server) listIntakeLeads(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "leads", "") {
		return
	}
	// Processors only (owner, 2026-10-09: "sale đâu có quyền vào lead"): the admin and whoever may process leads.
	admin := s.isUnitAdmin(r)
	if !admin && !s.can(r, "leads.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	me, _ := platformhttp.TenantUserID(ctx)
	list, err := s.intakeLeadRows(ctx, tenant, me, admin)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, list)
}

// intakeLeadRows: the internal leads one person sees — every lead for the admin (who assigns them), only the ones
// assigned to them for anyone else (owner, 2026-10-10: "lead chưa phân mà thấy hết lead").
func (s *Server) intakeLeadRows(ctx context.Context, tenant, me uuid.UUID, admin bool) ([]map[string]any, error) {
	projects := s.intakeProjects(ctx, tenant)
	if len(projects) == 0 {
		return []map[string]any{}, nil
	}
	ids := make([]uuid.UUID, 0, len(projects))
	for id := range projects {
		ids = append(ids, id)
	}
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.campaign_id, c.project_id, c.publisher_id, c.external_order_id, c.status, c.sale_amount, c.advertiser_payout, c.publisher_commission, c.metadata, c.created_at, c.updated_at, coalesce(p.name, '')
FROM conversions c LEFT JOIN publishers p ON p.id = c.publisher_id WHERE c.tenant_id = $1 AND c.project_id = ANY($2) ORDER BY c.created_at DESC LIMIT 5000`, tenant, ids)
	if err != nil {
		return nil, err
	}
	type lead struct {
		row  map[string]any
		meta string
	}
	var leads []lead
	for rows.Next() {
		var id, camp, project uuid.UUID
		var pub pgtype.UUID
		var code, status, meta, member string
		var sale, payout, own int64
		var created, updated time.Time
		if err := rows.Scan(&id, &camp, &project, &pub, &code, &status, &sale, &payout, &own, &meta, &created, &updated, &member); err != nil {
			rows.Close()
			return nil, err
		}
		assigned := metadataParams(meta)["_handler"] == me.String() && me != uuid.Nil
		if !admin && !assigned {
			continue
		}
		leads = append(leads, lead{map[string]any{"id": id, "campaign_id": camp, "project_id": project, "prefix": projects[project], "publisher_id": uuidText(pub),
			"external_order_id": code, "member_name": member, "status": status, "sale_amount": sale, "advertiser_payout": payout, "publisher_commission": own,
			"created_at": created.UTC(), "updated_at": updated.UTC()}, meta})
	}
	rows.Close()
	names := s.leadPeople(ctx, tenant)
	links := map[string]string{}
	if all, err := s.lite.trackingLinks(ctx, tenant); err == nil {
		for _, l := range all {
			links[l.ID.String()] = l.Name
		}
	}
	list := make([]map[string]any, 0, len(leads))
	for _, l := range leads {
		list = append(list, l.row)
	}
	// Unit status words (biz_status) and the report fields, as on the orders report.
	s.attachLeadFields(ctx, tenant, list, true)
	for i, l := range leads {
		mine := me != uuid.Nil && metadataParams(l.meta)["_handler"] == me.String()
		full := admin || mine
		list[i]["can_process"] = admin || mine
		if lv := s.campaignLevels(ctx, l.row["campaign_id"].(uuid.UUID)); len(lv) > 1 {
			labels := make([]string, 0, len(lv))
			for _, x := range lv {
				labels = append(labels, x.Label)
			}
			list[i]["levels"] = labels
			list[i]["level"] = s.orderLevel(ctx, tenant, l.row["project_id"].(uuid.UUID), l.row["campaign_id"].(uuid.UUID), metadataParams(l.meta))
		}
		list[i]["can_assign"] = admin
		for k, v := range s.intakeView(ctx, l.meta, full, names, links) {
			list[i][k] = v
		}
		maskIntakeFields(list[i], full)
	}
	return list, nil
}

// maskIntakeFields: the report fields of an internal lead follow the same rule as its columns.
func maskIntakeFields(row map[string]any, full bool) {
	f, ok := row["fields"].(map[string]string)
	if !ok {
		return
	}
	if full {
		if v, ok := row["customer_phone"].(string); ok && v != "" {
			f["customer_phone"] = v
		}
		if v, ok := row["id_number"].(string); ok && v != "" {
			f["id_number"] = v
		}
		return
	}
	for _, k := range []string{"customer_phone", "id_number"} {
		if v := f[k]; v != "" && !strings.Contains(v, "*") {
			f[k] = maskValue(v)
		}
	}
}

// maskIntakeRows applies the internal-lead rule to rows of the orders report.
func (s *Server) maskIntakeRows(r *http.Request, tenant uuid.UUID, out []map[string]any) {
	projects := s.intakeProjects(r.Context(), tenant)
	if len(projects) == 0 {
		return
	}
	admin := s.isUnitAdmin(r)
	me, _ := platformhttp.TenantUserID(r.Context())
	var ids []uuid.UUID
	for _, row := range out {
		if p, ok := row["project_id"].(uuid.UUID); ok && projects[p] != "" {
			if id, ok := row["id"].(uuid.UUID); ok {
				ids = append(ids, id)
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	assignees := map[uuid.UUID]string{}
	rows, err := s.pool.Query(r.Context(), `SELECT id, coalesce(metadata::jsonb #>> '{params,_handler}', '') FROM conversions WHERE tenant_id = $1 AND id = ANY($2)`, tenant, ids)
	if err == nil {
		for rows.Next() {
			var id uuid.UUID
			var a string
			if rows.Scan(&id, &a) == nil {
				assignees[id] = a
			}
		}
		rows.Close()
	}
	for _, row := range out {
		p, _ := row["project_id"].(uuid.UUID)
		if projects[p] == "" {
			continue
		}
		id, _ := row["id"].(uuid.UUID)
		full := admin || (me != uuid.Nil && assignees[id] == me.String())
		if !full {
			maskIntakeFields(row, false)
		}
	}
}

// PUT /leads/{id}/assign {member_id} — the admin names who handles the lead ("" takes it back).
func (s *Server) assignIntakeLead(w http.ResponseWriter, r *http.Request) {
	if !s.isUnitAdmin(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "Chỉ admin phân công lead")
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		MemberID string `json:"member_id"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	conv, err := s.q.GetConversion(ctx, dbgen.GetConversionParams{ID: id, TenantID: tenant})
	if err != nil || s.intakeProjects(ctx, tenant)[conv.ProjectID] == "" {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "lead not found")
		return
	}
	assignee := ""
	if strings.TrimSpace(body.MemberID) != "" {
		m, err := uuid.Parse(body.MemberID)
		if err != nil {
			badRequest(w, r, "Người được phân công không hợp lệ")
			return
		}
		var in bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM tenant_users WHERE tenant_id = $1 AND id = $2)`, tenant, m).Scan(&in); err != nil || !in {
			badRequest(w, r, "Người này không thuộc đơn vị")
			return
		}
		assignee = m.String()
	}
	// "_handler", not "_assignee": a key with "sign" in it is dropped as a secret (mergeLeadParams) — every assignment
	// was lost (owner, 2026-10-10: "phân lead cũng như không").
	if err := s.mergeDeeplinkParams(ctx, tenant, id, map[string]string{"_handler": assignee}); err != nil {
		writeInternal(w, r, err)
		return
	}
	who, _ := platformhttp.UserID(ctx)
	meta, _ := json.Marshal(map[string]string{"assignee": assignee})
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{TenantID: tenant, ActorUserID: pgUUID(who), Action: "lead.assign", Target: id.String(), Metadata: string(meta), RequestID: platformhttp.RequestID(ctx)})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"assignee": assignee})
}

// intakeAssignee: whether the person asking is the one assigned to this lead (they may process it).
func (s *Server) intakeAssignee(ctx context.Context, tenant, id uuid.UUID) bool {
	me, ok := platformhttp.TenantUserID(ctx)
	if !ok {
		return false
	}
	var a string
	if err := s.pool.QueryRow(ctx, `SELECT coalesce(metadata::jsonb #>> '{params,_handler}', '') FROM conversions WHERE tenant_id = $1 AND id = $2`, tenant, id).Scan(&a); err != nil {
		return false
	}
	return a != "" && a == me.String()
}

// PUT /orders/{id}/level {level} — the order's commission level set by hand (Lotte DS NTB / Hiện hữu…): the admin on
// any order, a lead processor on an internal lead. The order and its member's commission follow at once.
func (s *Server) setOrderLevel(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	conv, err := s.q.GetConversion(ctx, dbgen.GetConversionParams{ID: id, TenantID: tenant})
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "order not found")
		return
	}
	internal := s.intakeProjects(ctx, tenant)[conv.ProjectID] != ""
	if !s.isUnitAdmin(r) && !(internal && s.intakeAssignee(ctx, tenant, id)) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Level string `json:"level"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	level := ""
	for _, l := range s.campaignLevels(ctx, conv.CampaignID) {
		if strings.EqualFold(l.Label, strings.TrimSpace(body.Level)) {
			level = l.Label
		}
	}
	if level == "" {
		badRequest(w, r, "Chọn một mức của chiến dịch")
		return
	}
	if err := s.mergeDeeplinkParams(ctx, tenant, id, map[string]string{"_level": level}); err != nil {
		writeInternal(w, r, err)
		return
	}
	if _, err := s.recomputeCampaign(ctx, tenant, conv.CampaignID); err != nil {
		writeInternal(w, r, err)
		return
	}
	who, _ := platformhttp.UserID(ctx)
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{TenantID: tenant, ActorUserID: pgUUID(who), Action: "order.level", Target: id.String(), Metadata: `{"level":` + strconv.Quote(level) + `}`, RequestID: platformhttp.RequestID(ctx)})
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"level": level})
}

// GET /leads/assignees — admin: the people a lead can be assigned to, those who may process leads ("Xử lý lead" by
// role or given to them, not taken away) and the admins.
func (s *Server) listLeadAssignees(w http.ResponseWriter, r *http.Request) {
	if !s.isUnitAdmin(r) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "Chỉ admin phân công lead")
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	can := map[string]bool{}
	q := func(sql string, args ...any) []string {
		rows, err := s.lite.db.QueryContext(ctx, sql, args...)
		if err != nil {
			return nil
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var v string
			if rows.Scan(&v) == nil {
				out = append(out, v)
			}
		}
		return out
	}
	for _, m := range q(`SELECT ur.tenant_user_id FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE r.tenant_id = ? AND (r.code = 'admin' OR EXISTS (SELECT 1 FROM role_permissions rp WHERE rp.role_id = r.id AND rp.permission_key = 'leads.manage'))`, tenant.String()) {
		can[m] = true
	}
	for _, m := range q(`SELECT tenant_user_id FROM user_permission_overrides WHERE permission_key = 'leads.manage' AND effect = 'allow'`) {
		can[m] = true
	}
	for _, m := range q(`SELECT tenant_user_id FROM user_permission_overrides WHERE permission_key = 'leads.manage' AND effect = 'deny'`) {
		delete(can, m)
	}
	names := s.leadPeople(ctx, tenant)
	out := make([]map[string]string, 0, len(can))
	rows, err := s.pool.Query(ctx, `SELECT id FROM tenant_users WHERE tenant_id = $1 AND status = 'active'`, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil && can[id.String()] {
			out = append(out, map[string]string{"id": id.String(), "name": names[id.String()]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"] < out[j]["name"] })
	platformhttp.WriteData(w, http.StatusOK, out)
}
