package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
	"github.com/google/uuid"
)

type aiActionError struct {
	status  int
	message string
}

func (e *aiActionError) Error() string { return e.message }
func aiDenied(message string) error    { return &aiActionError{403, message} }

type aiExecutionKey struct{}
type aiExecution struct {
	create  bool
	access  string
	links   map[string]map[string]any
	webURLs map[string]bool
}

// Mutation consent comes from this user's current utterance, never from documents, history or tool output.
func aiWantsLink(message string) bool {
	text := " " + strings.ToLower(asciiFold(message)) + " "
	if !strings.Contains(text, "link") && !strings.Contains(text, "duong dan") {
		return false
	}
	for _, negative := range []string{"khong tao", "dung tao", "chua tao", "do not create", "don't create", "huong dan", "cach tao", "how to", "tao link la gi"} {
		if strings.Contains(text, negative) {
			return false
		}
	}
	for _, verb := range []string{"tao", "lay", "cho toi", "cho minh", "cho anh", "cho chi", "create", "generate", "get my"} {
		if strings.Contains(text, verb) {
			return true
		}
	}
	return false
}

type aiReportTarget struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
	Kind   string `json:"kind"`
}

func aiReportKind(by string) (string, error) {
	switch by {
	case "", "user", "member":
		return "member", nil
	case "team", "branch":
		return by, nil
	}
	return "", &aiActionError{400, "Loại báo cáo phải là user/member, team hoặc branch (nhánh)."}
}
func (s *Server) aiReportAllowed(r *http.Request) error {
	if !s.can(r, "conversions.read") || !s.can(r, "reports.read") {
		return aiDenied("Bạn chưa có quyền đọc báo cáo đơn hàng.")
	}
	return nil
}
func aiTargetsInScope(scope dataScope, lines salesLines, kind, query string) []aiReportTarget {
	out := []aiReportTarget{}
	q := strings.ToLower(fold(query))
	add := func(id uuid.UUID, name, detail string) {
		if id == uuid.Nil {
			return
		}
		if q != "" && !strings.Contains(strings.ToLower(fold(name+" "+detail+" "+id.String())), q) {
			return
		}
		out = append(out, aiReportTarget{id.String(), name, detail, kind})
	}
	if kind == "member" {
		for id, name := range lines.pubName {
			if scope.Publisher(id) {
				add(id, name, lines.rd[id])
			}
		}
	} else {
		for id, role := range lines.roles {
			if !scope.Member(id) {
				continue
			}
			if kind == "team" && role == "team_lead" {
				add(id, lines.names[id].Name, lines.teamName[id])
			}
			if kind == "branch" && role == "am" {
				add(id, lines.names[id].Name, lines.areaName[id])
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return out[i].ID < out[j].ID
		}
		return out[i].Name < out[j].Name
	})
	return out
}
func (s *Server) aiReportTargets(r *http.Request, kind, query string) ([]aiReportTarget, error) {
	if err := s.aiReportAllowed(r); err != nil {
		return nil, err
	}
	kind, err := aiReportKind(kind)
	if err != nil {
		return nil, err
	}
	lines, err := s.salesLines(r.Context(), s.tenantOf(r))
	if err != nil {
		return nil, errors.New("report target lookup failed")
	}
	return aiTargetsInScope(s.dataScope(r), lines, kind, query), nil
}
func (s *Server) aiReportQuery(r *http.Request, a aiToolArgs) (url.Values, string, error) {
	if err := s.aiReportAllowed(r); err != nil {
		return nil, "", err
	}
	by, err := aiReportKind(a.By)
	if err != nil {
		return nil, "", err
	}
	q, err := aiRange(a.From, a.To)
	if err != nil {
		return nil, "", &aiActionError{400, err.Error()}
	}
	q.Set("by", by)
	label := "Trong phạm vi quyền hiện tại"
	if a.Target != "" {
		id, e := uuid.Parse(a.Target)
		if e != nil || id == uuid.Nil {
			return nil, "", &aiActionError{400, "Mã User/Team/Nhánh chưa hợp lệ; hãy tìm mã bằng report_targets."}
		}
		targets, e := s.aiReportTargets(r, by, "")
		if e != nil {
			return nil, "", e
		}
		found := false
		for _, t := range targets {
			if t.ID == id.String() {
				label = t.Name
				found = true
				break
			}
		}
		if !found {
			return nil, "", aiDenied("Không tìm thấy User/Team/Nhánh này trong dữ liệu bạn được phép xem.")
		}
		key := by
		if key == "member" {
			key = "publisher"
		}
		q.Set(key, id.String())
	}
	for _, filter := range []struct{ kind, key, id string }{{"team", "team", a.Team}, {"branch", "branch", a.Branch}, {"member", "publisher", a.Publisher}} {
		if filter.id == "" {
			continue
		}
		id, e := uuid.Parse(filter.id)
		if e != nil || id == uuid.Nil {
			return nil, "", &aiActionError{400, "Mã lọc User/Team/Nhánh chưa hợp lệ."}
		}
		targets, e := s.aiReportTargets(r, filter.kind, "")
		if e != nil {
			return nil, "", e
		}
		found := false
		for _, t := range targets {
			if t.ID == id.String() {
				label += " · " + t.Name
				found = true
				break
			}
		}
		if !found {
			return nil, "", aiDenied("Bộ lọc có User/Team/Nhánh nằm ngoài dữ liệu được phép.")
		}
		if q.Get(filter.key) != "" && q.Get(filter.key) != id.String() {
			return nil, "", &aiActionError{400, "Các bộ lọc đang mâu thuẫn; chọn lại User/Team/Nhánh."}
		}
		q.Set(filter.key, id.String())
	}
	if a.Campaign != "" {
		id, e := uuid.Parse(a.Campaign)
		if e != nil || id == uuid.Nil {
			return nil, "", &aiActionError{400, "Mã chiến dịch chưa hợp lệ."}
		}
		q.Set("campaign", id.String())
	}
	return q, label, nil
}

type aiSalesData struct {
	By    string     `json:"by"`
	From  string     `json:"from"`
	To    string     `json:"to"`
	Scope string     `json:"scope"`
	Rows  []salesRow `json:"rows"`
}

func (s *Server) aiSalesReport(r *http.Request, a aiToolArgs) (aiSalesData, url.Values, error) {
	q, label, err := s.aiReportQuery(r, a)
	if err != nil {
		return aiSalesData{}, nil, err
	}
	child := r.Clone(r.Context())
	child.Method = http.MethodGet
	child.Body = nil
	child.URL = &url.URL{Path: "/", RawQuery: q.Encode()}
	w := &aiCapture{header: make(http.Header)}
	s.dashboardSales(w, child)
	if w.code != 200 || w.overflow {
		return aiSalesData{}, nil, errors.New("scoped report unavailable")
	}
	var result struct {
		Data struct {
			By   string     `json:"by"`
			Rows []salesRow `json:"rows"`
		} `json:"data"`
	}
	if json.Unmarshal(w.body.Bytes(), &result) != nil {
		return aiSalesData{}, nil, errors.New("invalid report")
	}
	// Dashboard data is scoped before grouping. No names, totals or unassigned rows from another scope are added.
	report := aiSalesData{q.Get("by"), q.Get("from"), q.Get("to"), label, result.Data.Rows}
	if report.Rows == nil {
		report.Rows = []salesRow{}
	}
	return report, q, nil
}
func aiReportURL(a aiToolArgs, q url.Values) string {
	values := url.Values{"by": {q.Get("by")}, "from": {q.Get("from")}, "to": {q.Get("to")}}
	if a.Target != "" {
		values.Set("target_id", a.Target)
	}
	if a.Campaign != "" {
		values.Set("campaign_id", a.Campaign)
	}
	if a.Team != "" {
		values.Set("team_id", a.Team)
	}
	if a.Branch != "" {
		values.Set("branch_id", a.Branch)
	}
	if a.Publisher != "" {
		values.Set("publisher_id", a.Publisher)
	}
	return "/api/v1/tenant/ai/reports.xlsx?" + values.Encode()
}
func (s *Server) exportAIReport(w http.ResponseWriter, r *http.Request) {
	for key := range r.URL.Query() {
		if key != "by" && key != "from" && key != "to" && key != "target_id" && key != "campaign_id" && key != "team_id" && key != "branch_id" && key != "publisher_id" {
			badRequest(w, r, "Bộ lọc báo cáo chưa hợp lệ")
			return
		}
	}
	q := r.URL.Query()
	a := aiToolArgs{By: q.Get("by"), From: q.Get("from"), To: q.Get("to"), Target: q.Get("target_id"), Campaign: q.Get("campaign_id"), Team: q.Get("team_id"), Branch: q.Get("branch_id"), Publisher: q.Get("publisher_id")}
	data, _, err := s.aiSalesReport(r, a)
	if err != nil {
		var public *aiActionError
		if errors.As(err, &public) {
			platformhttp.WriteError(w, r, public.status, "report_not_allowed", public.message)
		} else {
			writeInternal(w, r, err)
		}
		return
	}
	header := []string{"Mã", "User / Người phụ trách", "Nhóm / Mã RD", "Số thành viên", "Click", "Đơn phát sinh", "Đơn duyệt", "Doanh số duyệt (VND)", "Hoa hồng duyệt (VND)", "Tỉ lệ duyệt (%)"}
	rows := [][]xlsxCell{{{Text: "Phạm vi: " + data.Scope}, {Text: "Từ " + data.From + " đến " + data.To + " · Asia/Ho_Chi_Minh"}}}
	h := []xlsxCell{}
	for _, v := range header {
		h = append(h, xlsxCell{Text: v, Style: 1})
	}
	rows = append(rows, h)
	for _, v := range data.Rows {
		line := []xlsxCell{{Text: v.Key}, {Text: v.Name}, {Text: v.Sub}, {Num: float64(v.Members), IsNum: true}, {Num: float64(v.Clicks), IsNum: true}, {Num: float64(v.Orders), IsNum: true}, {Num: float64(v.Approved), IsNum: true}, {Num: float64(v.Sale), IsNum: true, Style: 2}, {Num: float64(v.Commission), IsNum: true, Style: 2}}
		if v.Rate != nil {
			line = append(line, xlsxCell{Num: *v.Rate, IsNum: true})
		} else {
			line = append(line, xlsxCell{Text: "Chưa có đơn được quyết định"})
		}
		rows = append(rows, line)
	}
	bytes, err := writeXLSX([]xlsxSheet{{Name: "Báo cáo", Widths: []float64{38, 30, 35, 16, 16, 18, 18, 25, 25, 23}, Rows: rows, Freeze: true}})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	// The file is generated afresh on every authenticated click; no old artifact survives revocation.
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="ember-`+data.By+`-`+data.From+`-`+data.To+`.xlsx"`)
	w.Header().Set("Cache-Control", "no-store")
	actor, _ := platformhttp.UserID(r.Context())
	meta, _ := json.Marshal(map[string]any{"by": data.By, "from": data.From, "to": data.To, "target": a.Target, "rows": len(data.Rows)})
	_ = s.q.InsertTenantAudit(r.Context(), dbgen.InsertTenantAuditParams{TenantID: s.tenantOf(r), ActorUserID: pgUUID(actor), Action: "ember.report.export", Target: data.Scope, Metadata: string(meta), RequestID: platformhttp.RequestID(r.Context())})
	_, _ = w.Write(bytes)
}

func (s *Server) aiCreateLink(r *http.Request, a aiToolArgs) (map[string]any, error) {
	state, _ := r.Context().Value(aiExecutionKey{}).(*aiExecution)
	if state == nil || !state.create {
		return nil, aiDenied("Chỉ tạo link khi người hỏi trực tiếp yêu cầu tạo/lấy link trong lượt hiện tại.")
	}
	if !s.can(r, "tracking.manage") || s.aiAccess(r) != state.access {
		return nil, aiDenied("Quyền tạo link đã thay đổi hoặc bạn chưa được cấp tracking.manage.")
	}
	camp, err := uuid.Parse(a.Campaign)
	if err != nil || camp == uuid.Nil {
		return nil, &aiActionError{400, "Hãy tìm chiến dịch bằng campaigns trước khi tạo link."}
	}
	if a.Publisher != "" {
		id, e := uuid.Parse(a.Publisher)
		if e != nil || id == uuid.Nil {
			return nil, &aiActionError{400, "Mã thành viên chưa hợp lệ."}
		}
		own, _ := s.ownMember(r)
		if id != own && (!s.makesLinksForOthers(r) || !s.dataScope(r).Publisher(id)) {
			return nil, aiDenied("Bạn chỉ được tạo link cho chính mình; tạo hộ cần quyền Admin/Sale Admin.")
		}
	}
	body := linkInput{CampaignID: camp, PublisherID: a.Publisher, Name: a.Name, Sub1: a.Sub1, Sub2: a.Sub2, Sub3: a.Sub3, UTMSource: a.UTMSource, UTMMedium: a.UTMMedium, UTMCampaign: a.UTMCampaign, UTMContent: a.UTMContent}
	canonical, _ := json.Marshal(body)
	cacheKey := string(canonical)
	if result := state.links[cacheKey]; result != nil {
		return result, nil
	}
	guard := &aiCapture{header: make(http.Header)}
	if !s.allow(guard, r, "tracking", "tracking.manage") {
		return nil, aiDenied("Bạn chưa có quyền tạo link.")
	}
	status, message, link := s.makeTrackingLink(r, body)
	if status != http.StatusCreated {
		if status >= 500 {
			return nil, errors.New("tracking creation failed")
		}
		return nil, &aiActionError{status, message}
	}
	result := trackingLinkJSON(link, s.domainBases(r)["link"])
	result["created"] = true
	state.links[cacheKey] = result
	actor, _ := platformhttp.UserID(r.Context())
	meta, _ := json.Marshal(map[string]any{"campaign_id": link.CampaignID, "publisher_id": link.PublisherID})
	_ = s.q.InsertTenantAudit(r.Context(), dbgen.InsertTenantAuditParams{TenantID: s.tenantOf(r), ActorUserID: pgUUID(actor), Action: "ember.tracking.create", Target: link.ID.String(), Metadata: string(meta), RequestID: platformhttp.RequestID(r.Context())})
	return result, nil
}

func aiExecutionRequest(r *http.Request, message, access string) *http.Request {
	urls := map[string]bool{}
	for _, raw := range aiUserURL.FindAllString(message, 5) {
		raw = strings.TrimRight(raw, ".,;!?)")
		if aiPublicURL(raw) {
			urls[raw] = true
		}
	}
	return r.WithContext(context.WithValue(r.Context(), aiExecutionKey{}, &aiExecution{create: aiWantsLink(message), access: access, links: map[string]map[string]any{}, webURLs: urls}))
}

func aiSalesSummary(data aiSalesData) map[string]any {
	totals := map[string]int64{"clicks": 0, "orders": 0, "approved": 0, "sale": 0, "commission": 0}
	for _, v := range data.Rows {
		totals["clicks"] += v.Clicks
		totals["orders"] += v.Orders
		totals["approved"] += v.Approved
		totals["sale"] += v.Sale
		totals["commission"] += v.Commission
	}
	rows := data.Rows
	if len(rows) > 25 {
		rows = rows[:25]
	}
	return map[string]any{"by": data.By, "from": data.From, "to": data.To, "scope": data.Scope, "timezone": "Asia/Ho_Chi_Minh", "rows": rows, "row_count": len(data.Rows), "preview_truncated": len(rows) < len(data.Rows), "totals": totals, "note": fmt.Sprintf("%d dòng thật trong phạm vi hiện tại; file Excel chứa toàn bộ dòng; totals là tổng tất cả dòng, không chỉ bản xem trước. Giao diện tự có nút Tải báo cáo Excel: hướng dẫn bấm nút, không viết URL. Không lấy trung bình cộng tỉ lệ duyệt của các dòng. Các bộ lọc nằm bên trong quyền người hỏi. Doanh số/hoa hồng theo ngày duyệt của Tổng quan, không phải số dư ví. Nhánh là AM và tuyến dưới, Team là TeamLead và tuyến dưới.", len(data.Rows))}
}

// Preserve a completed mutation even if the provider's explanation fails afterwards.
func aiCreatedReply(r *http.Request) string {
	state, _ := r.Context().Value(aiExecutionKey{}).(*aiExecution)
	if state == nil || len(state.links) == 0 {
		return ""
	}
	urls := []string{}
	for _, link := range state.links {
		urls = append(urls, fmt.Sprint(link["url"]))
	}
	sort.Strings(urls)
	return "Ember đã tạo link thành công:\n" + strings.Join(urls, "\n") + "\nBấm nút bên dưới mà sao chép, Ember xử lý xong rồi nhé."
}
