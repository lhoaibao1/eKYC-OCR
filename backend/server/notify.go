package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Zalo notifications the owner configures (2026-09-30): each event can be switched on/off, its message edited
// (with {{variables}}), and — for events meant for managers — the roles that receive it chosen. Messages go only
// to people who linked their Zalo (Tài khoản → Thông báo Zalo). Config lives in SQLite (tenant setting).

type notifyVar struct{ Key, Label string }

type notifyEvent struct {
	Key      string
	Group    string // "member" = sent to the person it concerns; "manager" = sent to chosen roles
	Label    string
	When     string
	Template string
	Roles    []string // default roles for manager events
	Vars     []notifyVar
}

var (
	varCampaign = notifyVar{"chien_dich", "Tên chiến dịch"}
	varOrder    = notifyVar{"ma_don", "Mã đơn"}
	varMoney    = notifyVar{"hoa_hong", "Hoa hồng"}
	varName     = notifyVar{"ten", "Tên thành viên"}
	varBrand    = notifyVar{"thuong_hieu", "Tên hệ thống"}
	varLink     = notifyVar{"link", "Đường dẫn"}
)

var notifyEvents = []notifyEvent{
	{Key: "order_new", Group: "member", Label: "Có đơn hàng mới", When: "Đối tác báo về một đơn mới (chờ duyệt) của thành viên",
		Template: "🛒 **Đơn mới** – {{chien_dich}}\nMã đơn: {{ma_don}}\nHoa hồng dự kiến: **{{hoa_hong}}**", Vars: []notifyVar{varCampaign, varOrder, varMoney, varName, varBrand, varLink}},
	{Key: "order_approved", Group: "member", Label: "Đơn được duyệt", When: "Đơn của thành viên được duyệt, hoa hồng được ghi nhận",
		Template: "✅ **Đơn đã duyệt** – {{chien_dich}}\nMã đơn: {{ma_don}}", Vars: []notifyVar{varCampaign, varOrder, varMoney, varName, varBrand, varLink}},
	// Every status change of an order the member has, in the unit's own words (owner, 2026-10-26: "thông báo update
	// đơn hàng liên tục … đơn đó chuyển trạng thái sẽ là gì").
	{Key: "order_status", Group: "member", Label: "Đơn đổi trạng thái", When: "Đơn của thành viên chuyển sang trạng thái khác (mọi bước, theo trạng thái của đơn vị)",
		Template: "🔄 **Đơn {{ma_don}}** – {{chien_dich}}\n{{trang_thai_cu}} → **{{trang_thai_moi}}**", Vars: []notifyVar{varCampaign, varOrder, {"trang_thai_cu", "Trạng thái trước"}, {"trang_thai_moi", "Trạng thái mới"}, varMoney, varName, varBrand, varLink}},
	{Key: "order_cancelled", Group: "member", Label: "Đơn bị hủy / từ chối", When: "Đơn của thành viên bị hủy hoặc từ chối",
		Template: "❌ **Đơn bị hủy** – {{chien_dich}}\nMã đơn: {{ma_don}}", Vars: []notifyVar{varCampaign, varOrder, varMoney, varName, varBrand, varLink}},
	{Key: "payout_created", Group: "member", Label: "Chi trả hoa hồng", When: "Tạo lệnh thanh toán hoa hồng cho thành viên",
		Template: "💸 **Thanh toán hoa hồng**\nSố tiền: **{{so_tien}}**\nTrạng thái: đang xử lý", Vars: []notifyVar{{"so_tien", "Số tiền"}, varName, varBrand, varLink}},
	{Key: "wallet_credited", Group: "member", Label: "Hoa hồng vào số dư", When: "Admin nạp hoa hồng (file hoặc trên web) vào số dư của thành viên, và khi hoa hồng tạm tính tới ngày cho rút",
		Template: "💰 **Hoa hồng kỳ {{ky}}**\nSố tiền: **{{so_tien}}** {{trang_thai}}.", Vars: []notifyVar{{"ky", "Kỳ"}, {"so_tien", "Số tiền"}, {"trang_thai", "Rút được ngay / được rút từ ngày …"}, varName, varBrand, varLink}},
	{Key: "withdraw_paid", Group: "member", Label: "Đã chuyển tiền rút", When: "Admin xác nhận đã chuyển khoản yêu cầu rút tiền",
		Template: "✅ **Đã chuyển tiền**\nSố tiền: **{{so_tien}}**\nVề tài khoản: {{ngan_hang}}", Vars: []notifyVar{{"so_tien", "Số tiền"}, {"ngan_hang", "Tài khoản nhận"}, varName, varBrand, varLink}},
	{Key: "withdraw_rejected", Group: "member", Label: "Yêu cầu rút tiền bị từ chối", When: "Admin từ chối yêu cầu rút tiền (tiền trả lại số dư)",
		Template: "⚠️ **Yêu cầu rút {{so_tien}} chưa được duyệt**\nLý do: {{ly_do}}\nSố tiền đã trả lại số dư khả dụng.", Vars: []notifyVar{{"so_tien", "Số tiền"}, {"ly_do", "Lý do"}, varName, varBrand, varLink}},
	{Key: "kyc_approved", Group: "member", Label: "Định danh được duyệt", When: "Admin / Sale Admin phê duyệt định danh",
		Template: "🎉 **Phê duyệt tài khoản thành công**\nChào {{ten}}, định danh của bạn đã được duyệt.", Vars: []notifyVar{varName, varBrand, varLink}},
	{Key: "kyc_rejected", Group: "member", Label: "Định danh bị trả lại", When: "Admin / Sale Admin trả lại hồ sơ định danh",
		Template: "⚠️ **Định danh cần làm lại**\nLý do: {{ly_do}}\nVui lòng vào hệ thống để định danh lại.", Vars: []notifyVar{{"ly_do", "Lý do"}, varName, varBrand, varLink}},
	{Key: "kyc_requested", Group: "member", Label: "Yêu cầu định danh lại", When: "Admin / Sale Admin yêu cầu thành viên định danh lại",
		Template: "🪪 **Yêu cầu định danh lại**\n{{ly_do}}\nLần tới vào hệ thống, bạn cần làm lại eKYC.", Vars: []notifyVar{{"ly_do", "Nội dung yêu cầu"}, varName, varBrand, varLink}},
	{Key: "contract_request", Group: "member", Label: "Yêu cầu ký hợp đồng", When: "Admin yêu cầu thành viên ký (hoặc ký lại) hợp đồng dịch vụ",
		Template: "✍️ **Yêu cầu ký hợp đồng dịch vụ**\nHợp đồng số {{so_hop_dong}}.\nVào {{thuong_hieu}} → Hợp đồng để xem và ký.", Vars: []notifyVar{{"so_hop_dong", "Số hợp đồng"}, varName, varBrand, varLink}},
	{Key: "contract_approved", Group: "member", Label: "Hợp đồng được duyệt", When: "Công ty ký số và duyệt hợp đồng thành viên đã ký",
		Template: "✅ **Hợp đồng đã được duyệt**\nHợp đồng {{so_hop_dong}} đã có chữ ký số của công ty.", Vars: []notifyVar{{"so_hop_dong", "Số hợp đồng"}, varName, varBrand, varLink}},
	{Key: "join_approved", Group: "member", Label: "Được duyệt tham gia chiến dịch", When: "Thành viên được duyệt vào một chiến dịch",
		Template: "📣 Bạn đã được duyệt tham gia **{{chien_dich}}**. Tạo link và bắt đầu ngay!", Vars: []notifyVar{varCampaign, varName, varBrand, varLink}},
	{Key: "join_rejected", Group: "member", Label: "Bị từ chối tham gia chiến dịch", When: "Đăng ký tham gia chiến dịch bị từ chối",
		Template: "Đăng ký tham gia **{{chien_dich}}** chưa được duyệt. Liên hệ quản lý để biết thêm.", Vars: []notifyVar{varCampaign, varName, varBrand, varLink}},
	{Key: "comment_reply", Group: "member", Label: "Có người trả lời bình luận", When: "Ai đó trả lời bình luận của thành viên trên một chiến dịch",
		Template: "💬 **{{nguoi_tra_loi}}** trả lời bạn ở **{{chien_dich}}**:\n{{noi_dung}}", Vars: []notifyVar{{"nguoi_tra_loi", "Người trả lời"}, {"noi_dung", "Nội dung"}, varCampaign, varBrand, varLink}},
	{Key: "mgr_kyc_submitted", Group: "manager", Label: "Hồ sơ định danh chờ duyệt", When: "Một thành viên gửi hồ sơ định danh",
		Template: "🪪 **{{ten}}** vừa gửi hồ sơ định danh, đang chờ duyệt.", Roles: []string{"admin", "sale_admin"}, Vars: []notifyVar{varName, {"email", "Email"}, varBrand, varLink}},
	{Key: "mgr_join_pending", Group: "manager", Label: "Đăng ký chiến dịch chờ duyệt", When: "Thành viên đăng ký một chiến dịch cần duyệt",
		Template: "📝 **{{ten}}** đăng ký tham gia **{{chien_dich}}**, đang chờ duyệt.", Roles: []string{"admin", "sale_admin"}, Vars: []notifyVar{varName, varCampaign, varBrand, varLink}},
	{Key: "mgr_member_signup", Group: "manager", Label: "Thành viên mới đăng ký", When: "Có người tự đăng ký tài khoản (email hoặc Google/Microsoft)",
		Template: "👋 Thành viên mới: **{{ten}}** ({{email}})", Roles: []string{"admin", "sale_admin"}, Vars: []notifyVar{varName, {"email", "Email"}, varBrand, varLink}},
	{Key: "mgr_member_created", Group: "manager", Label: "Tài khoản mới được tạo", When: "Admin / Sale Admin tạo tài khoản thành viên (cả người chuyển từ hệ thống cũ)",
		Template: "🆕 Tài khoản mới: **{{ten}}** ({{ma_nv}})\nEmail: {{email}}\nVai trò: {{vai_tro}}", Roles: []string{"admin", "sale_admin"}, Vars: []notifyVar{varName, {"ma_nv", "Mã NV"}, {"email", "Email"}, {"vai_tro", "Vai trò"}, varBrand, varLink}},
	{Key: "mgr_contract_signed", Group: "manager", Label: "Thành viên đã ký hợp đồng", When: "Thành viên ký xong hợp đồng, chờ công ty ký số duyệt",
		Template: "✍️ **{{ten}}** đã ký hợp đồng {{so_hop_dong}}\nChờ công ty ký số và duyệt.", Roles: []string{"admin"}, Vars: []notifyVar{varName, {"so_hop_dong", "Số hợp đồng"}, varBrand, varLink}},
	{Key: "mgr_withdraw_request", Group: "manager", Label: "Yêu cầu rút tiền mới", When: "Thành viên bấm rút tiền",
		Template: "🏧 **{{ten}}** yêu cầu rút **{{so_tien}}**\nVề: {{ngan_hang}}", Roles: []string{"admin"}, Vars: []notifyVar{varName, {"so_tien", "Số tiền"}, {"ngan_hang", "Tài khoản nhận"}, varBrand, varLink}},
	{Key: "mgr_withdraw_cancelled", Group: "manager", Label: "Thành viên hủy yêu cầu rút tiền", When: "Thành viên tự hủy yêu cầu rút tiền đang chờ (kèm lý do)",
		Template: "↩️ **{{ten}}** hủy yêu cầu rút **{{so_tien}}**\nLý do: {{ly_do}}", Roles: []string{"admin"}, Vars: []notifyVar{varName, {"so_tien", "Số tiền"}, {"ly_do", "Lý do"}, varBrand, varLink}},
	{Key: "mgr_lost_order", Group: "manager", Label: "Báo mất đơn mới", When: "Có phiếu báo mất đơn mới",
		Template: "📦 **Báo mất đơn** {{ma_phieu}}\nMã đơn: {{ma_don}}\nChiến dịch: {{chien_dich}}", Roles: []string{"admin", "sale_admin"}, Vars: []notifyVar{{"ma_phieu", "Mã phiếu"}, varOrder, varCampaign, varBrand, varLink}},
	{Key: "mgr_order_new", Group: "manager", Label: "Đơn mới (cho quản lý)", When: "Có đơn mới của bất kỳ thành viên nào",
		Template: "🛒 Đơn mới của **{{ten}}** – {{chien_dich}}\nMã đơn: {{ma_don}} · {{hoa_hong}}", Roles: []string{}, Vars: []notifyVar{varName, varCampaign, varOrder, varMoney, varBrand, varLink}},
	// Storage (owner, 2026-10-22: "thông báo khi upload RustFS hoặc backup lỗi, tránh chỉ ghi log"): storage_alert.go.
	{Key: "mgr_storage_alert", Group: "manager", Label: "Lỗi lưu trữ / sao lưu", When: "Sao lưu hằng đêm lỗi, file không lên được RustFS, hoặc ổ đĩa sắp đầy",
		Template: "⚠️ **Lưu trữ HUB: {{loai}}**\n{{noi_dung}}", Roles: []string{"admin"}, Vars: []notifyVar{{"loai", "Loại sự cố"}, {"noi_dung", "Chi tiết"}, varBrand, varLink}},
}

const notifyKey = "zalo_notify"

// legacyTemplates: earlier default texts; a saved rule still holding one gets the current default (2026-10-23: the
// commission notice no longer says "rút được" for a credit held until its release date).
var legacyTemplates = map[string]string{
	"wallet_credited": "💰 **Hoa hồng kỳ {{ky}}**\nSố tiền: **{{so_tien}}** đã vào số dư khả dụng.\nVào HUB để rút tiền về tài khoản.",
}

type notifyRule struct {
	Enabled  bool     `json:"enabled"`
	Title    string   `json:"title,omitempty"` // heading in the app / phone notification; empty = the event's label
	Template string   `json:"template"`
	Roles    []string `json:"roles"`
}

func notifyEventByKey(k string) (notifyEvent, bool) {
	for _, e := range notifyEvents {
		if e.Key == k {
			return e, true
		}
	}
	return notifyEvent{}, false
}

// notifyRules: saved rules over the defaults (every event on, default text, default roles).
func (s *Server) notifyRules(ctx context.Context, tenant uuid.UUID) map[string]notifyRule {
	saved := map[string]notifyRule{}
	if raw, _ := s.lite.TenantSetting(ctx, tenant, notifyKey); raw != "" {
		_ = json.Unmarshal([]byte(raw), &saved)
	}
	out := map[string]notifyRule{}
	for _, e := range notifyEvents {
		r, ok := saved[e.Key]
		if !ok {
			r = notifyRule{Enabled: e.Key != "mgr_order_new", Template: e.Template, Roles: e.Roles}
		}
		if strings.TrimSpace(r.Template) == "" || legacyTemplates[e.Key] == r.Template {
			r.Template = e.Template
		}
		if r.Roles == nil {
			r.Roles = []string{}
		}
		out[e.Key] = r
	}
	return out
}

func renderNotify(tpl string, vars map[string]string) string {
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}

// notifyUsers sends one event to the given people (member events) in the background.
func (s *Server) notifyUsers(tenant uuid.UUID, key string, users []uuid.UUID, vars map[string]string) {
	s.notifyWG.Add(1)
	goSafe("notify:159", func() {
		defer s.notifyWG.Done()
		ctx := context.Background()
		rule, ok := s.notifyRules(ctx, tenant)[key]
		if !ok || !rule.Enabled {
			return
		}
		if vars == nil {
			vars = map[string]string{}
		}
		if vars["thuong_hieu"] == "" {
			vars["thuong_hieu"] = s.loadAppearance(ctx).ProductName
		}
		text := renderNotify(rule.Template, vars)
		ev, _ := notifyEventByKey(key)
		zalo := s.zaloBotConfig(ctx).Token != ""
		sent := map[uuid.UUID]bool{}
		for _, u := range users {
			if u == uuid.Nil || sent[u] {
				continue
			}
			sent[u] = true
			// In the app (inbox + phone notification) for everyone; on Zalo for those who linked it.
			if t := strings.TrimSpace(renderNotify(rule.Title, vars)); t != "" {
				ev.Label = t // the owner's own heading
			}
			s.deliverInbox(ctx, tenant, u, key, ev, text, vars["link"])
			if zalo {
				s.zaloBotNotifyMarkdown(ctx, u, text)
			}
		}
	})
}

// notifyManagers sends one event to everyone holding one of the event's chosen roles in this unit.
func (s *Server) notifyManagers(tenant uuid.UUID, key string, vars map[string]string) {
	s.notifyWG.Add(1)
	goSafe("notify:196", func() {
		defer s.notifyWG.Done()
		ctx := context.Background()
		rule, ok := s.notifyRules(ctx, tenant)[key]
		if !ok || !rule.Enabled || len(rule.Roles) == 0 {
			return
		}
		s.notifyUsers(tenant, key, s.usersWithRoles(ctx, tenant, rule.Roles), vars)
	})
}

// usersWithRoles: login user ids of the members holding any of these fixed roles.
func (s *Server) usersWithRoles(ctx context.Context, tenant uuid.UUID, codes []string) []uuid.UUID {
	if len(codes) == 0 {
		return nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(codes)), ",")
	args := []any{tenant.String()}
	for _, c := range codes {
		args = append(args, c)
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT ur.tenant_user_id FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE r.tenant_id = ? AND r.code IN (`+marks+`)`, args...)
	if err != nil {
		return nil
	}
	var members []uuid.UUID
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if m, err := uuid.Parse(id); err == nil {
				members = append(members, m)
			}
		}
	}
	rows.Close()
	var out []uuid.UUID
	for _, m := range members {
		var u uuid.UUID
		if s.pool.QueryRow(ctx, `SELECT user_id FROM tenant_users WHERE id = $1 AND tenant_id = $2`, m, tenant).Scan(&u) == nil {
			out = append(out, u)
		}
	}
	return out
}

// userOfPublisher: the login behind a member record (same email), if any.
func (s *Server) userOfPublisher(ctx context.Context, tenant, publisher uuid.UUID) (uuid.UUID, string) {
	var u uuid.UUID
	var name string
	_ = s.pool.QueryRow(ctx, `SELECT u.id, COALESCE(NULLIF(u.display_name,''), p.name) FROM publishers p JOIN users u ON lower(u.email) = lower(p.email) WHERE p.id = $1 AND p.tenant_id = $2`, publisher, tenant).Scan(&u, &name)
	return u, name
}

func (s *Server) campaignLabel(ctx context.Context, tenant, campaign uuid.UUID) string {
	if c, err := s.lite.Content(ctx, campaign); err == nil && c.Name != "" {
		return c.Name
	}
	if row, err := s.q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: campaign, TenantID: tenant}); err == nil {
		return row.Name
	}
	return "chiến dịch"
}

func vnd(minor int64) string {
	neg := minor < 0
	if neg {
		minor = -minor
	}
	s := fmt.Sprintf("%d", minor)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String() + " đ"
	}
	return b.String() + " đ"
}

// ---- settings API ----

func (s *Server) getNotifySettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	rules := s.notifyRules(r.Context(), s.tenantOf(r))
	type varView struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	}
	type eventView struct {
		Key      string    `json:"key"`
		Group    string    `json:"group"`
		Label    string    `json:"label"`
		When     string    `json:"when"`
		Default  string    `json:"default_template"`
		Vars     []varView `json:"vars"`
		Enabled  bool      `json:"enabled"`
		Title    string    `json:"title"`
		Template string    `json:"template"`
		Roles    []string  `json:"roles"`
	}
	out := []eventView{}
	for _, e := range notifyEvents {
		v := eventView{Key: e.Key, Group: e.Group, Label: e.Label, When: e.When, Default: e.Template, Vars: []varView{}}
		for _, x := range e.Vars {
			v.Vars = append(v.Vars, varView{x.Key, x.Label})
		}
		rule := rules[e.Key]
		v.Enabled, v.Title, v.Template, v.Roles = rule.Enabled, rule.Title, rule.Template, rule.Roles
		out = append(out, v)
	}
	roles := []map[string]string{}
	for _, fr := range fixedRoles {
		roles = append(roles, map[string]string{"code": fr.Code, "name": fr.Name})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"events": out, "roles": roles})
}

func (s *Server) putNotifySettings(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body map[string]notifyRule
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	known := map[string]bool{}
	for _, fr := range fixedRoles {
		known[fr.Code] = true
	}
	clean := map[string]notifyRule{}
	for k, rule := range body {
		e, ok := notifyEventByKey(k)
		if !ok {
			badRequest(w, r, "unknown notification")
			return
		}
		rule.Template = strings.TrimSpace(rule.Template)
		rule.Title = strings.TrimSpace(rule.Title)
		if len([]rune(rule.Title)) > 120 {
			badRequest(w, r, "Tiêu đề tối đa 120 ký tự")
			return
		}
		if len([]rune(rule.Template)) > 1500 {
			badRequest(w, r, "nội dung thông báo tối đa 1500 ký tự")
			return
		}
		roles := []string{}
		for _, c := range rule.Roles {
			if known[c] {
				roles = append(roles, c)
			}
		}
		sort.Strings(roles)
		if e.Group == "member" {
			roles = []string{}
		}
		rule.Roles = roles
		clean[k] = rule
	}
	raw, _ := json.Marshal(clean)
	if err := s.lite.SaveTenantSetting(r.Context(), s.tenantOf(r), notifyKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.getNotifySettings(w, r)
}

// testNotify: POST /zalo-notify/test {key} — the event's message with sample values, to the admin's own Zalo.
func (s *Server) testNotify(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	var body struct {
		Key      string `json:"key"`
		Template string `json:"template"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	e, ok := notifyEventByKey(body.Key)
	if !ok {
		badRequest(w, r, "unknown notification")
		return
	}
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	tpl := strings.TrimSpace(body.Template)
	if tpl == "" {
		tpl = e.Template
	}
	sample := map[string]string{"chien_dich": "VIB Max Card", "ma_don": "DH123456", "hoa_hong": "804.000 đ", "so_tien": "2.450.000 đ",
		"ten": "Nguyễn Văn A", "email": "nguyenvana@example.com", "ly_do": "Ảnh mặt trước bị lóa", "thuong_hieu": s.loadAppearance(ctx).ProductName,
		"link": s.appBase(r), "nguoi_tra_loi": "Trần B", "noi_dung": "Chiến dịch này duyệt trong 2 ngày nhé.", "ma_phieu": "LO-0001", "ky": "T10/2026", "ngan_hang": "Vietcombank · 0123456789 · NGUYEN VAN A"}
	if !s.zaloBotNotifyMarkdown(ctx, uid, "[Thử] "+renderNotify(tpl, sample)) {
		platformhttp.WriteError(w, r, http.StatusBadGateway, "zalo_bot", "chưa gửi được — hãy liên kết Zalo của bạn ở Tài khoản → Thông báo Zalo")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]bool{"ok": true})
}

// WaitNotifications lets a command (bin/api member-create) finish its Zalo messages before it exits.
func (s *Server) WaitNotifications(limit time.Duration) {
	done := make(chan struct{})
	goSafe("notify:409", func() {
		s.notifyWG.Wait()
		close(done)
	})
	select {
	case <-done:
	case <-time.After(limit):
	}
}

// notifyMemberCreated tells the managers (Admin / Sale Admin by default) that an account was made for someone
// (owner, 2026-10-07: accounts created by an admin or moved from the old system sent nothing).
func (s *Server) notifyMemberCreated(ctx context.Context, tenant uuid.UUID, email, name string, role uuid.UUID) {
	var member uuid.UUID
	_ = s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND lower(u.email) = lower($2)`, tenant, email).Scan(&member)
	code := ""
	_ = s.lite.db.QueryRowContext(ctx, `SELECT rd FROM member_number WHERE tenant_user_id = ?`, member.String()).Scan(&code)
	roleName := ""
	_ = s.lite.db.QueryRowContext(ctx, `SELECT name FROM roles WHERE id = ?`, role.String()).Scan(&roleName)
	public, _, _ := s.resetOpen(ctx)
	s.notifyManagers(tenant, "mgr_member_created", map[string]string{
		"ten": name, "email": email, "ma_nv": orDash(code), "vai_tro": orDash(roleName), "link": public + "/user_manager/members",
	})
}

func orDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}
