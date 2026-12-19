package server

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Quản trị eKYC và hợp đồng từ Admin (owner, 2026-12-10: "quản trị eKYC và eContract trong Admin làm cảnh"): on
// Admin (the shadow stack B, SHADOW_PEOPLE_PUSH=on) the contract buttons (ask to sign, ask everyone, remind, cancel,
// make again, approve with the company-signed file, Bên A) and the eKYC settings no longer refuse. Admin runs none of
// them itself (no mail, no signing, and its data is HUB's copy): it checks the request as HUB's handler would, then
// queues a command in shadow_people_ops — op "contract" (after.action = request | request_all | remind | cancel |
// reissue | approve | party_a) or "ekyc_settings" — with `before` = what Admin saw (the member's current contract,
// the contract version, Bên A or the eKYC settings) and answers 202. It travels in the same bundle as the people ops.
//
// HUB (bin/api admin-apply, admin_apply.go) applies each once, compare-and-set where it means something:
//
//   - HUB still equals `before` → HUB's own handler for the route runs on the actor's behalf (an in-process request
//     carrying the actor, so HUB's rights, checks, mail / Zalo / push, signing and history happen as on HUB);
//     2xx applied, 4xx conflict with the handler's message, 5xx retried next bundle;
//   - HUB already shows the result (asked, cancelled, voided and asked again, approved, the same settings) → applied,
//     nothing run;
//   - otherwise conflict "HUB đã đổi khác": HUB wins, its data flows back to Admin in the snapshot.
//
// request_all is not compare-and-set: it runs once (op id), synchronously, and asks only who still has no contract.
// Behind the release item hop_dong_ekyc_admin on HUB. The command never carries secrets: the eKYC settings are an
// on/off switch and an address; Bên A is the company's tax code, account and bank. The company-signed file of an
// approval is carried in the bundle (base64) and never logged, audited or written to admin_applied_ops.

var adminCommandKinds = []string{"contract", "ekyc_settings", "mail_templates", "pricing", "avatar", "membership", "payout", "withdrawal"} // pricing: admin_apply_pricing.go

// Ảnh đại diện đổi trên Admin (owner, 2026-12-12: "đổi avta mà k đồng bộ?"): op "avatar", key = the person (only their
// own photo), after = {action "avatar", avatar: the square JPEG Admin stored; empty = back to the mascot}. Not
// compare-and-set (a person's own photo, last change wins); HUB cuts it again (squareAvatar) and stores it as its own
// upload would. HUB's photos go to Admin with the files push (scripts/shadow-files-push). Behind its own release item.
const avatarCommandFeature = "anh_dai_dien_admin"

var contractCommandActions = []string{"request", "request_all", "remind", "cancel", "reissue", "approve", "party_a"}

const adminCommandFeature = "hop_dong_ekyc_admin"

// The email texts (Mẫu email: the contract request and OTP mails among them) from Admin (owner, 2026-12-10: "eKYC và
// Hợp đồng là cài đặt và config luôn á m ơi"): op "mail_templates", key = the tenant, compare-and-set on the whole
// stored value (the changes from the default). Behind its own release item on HUB.
const mailCommandFeature = "cai_dat_dinh_danh_admin"

// mailTemplatesState: the stored mail texts (only what differs from the default; empty = all defaults).
type mailTemplatesState struct {
	Templates map[string]mailTemplate `json:"templates"`
}

// adminCommandMaxBytes: a bigger command (an approval's file; Admin caps it at 4 MB, base64 adds a third) is refused
// unread — admin-apply runs in 128 MB (QA, 2026-12-10).
const adminCommandMaxBytes = 6 << 20

// requestAllPerRun: request_all asks at most this many per admin-apply run (1.5 s apart, inside the pull unit's
// 120 s), then fails transiently so the next bundle asks the rest (contractsToAsk skips who was asked).
var requestAllPerRun = 40

// contractDocState: one contract version (the member's current one, or the one approved); Status "none" without one.
type contractDocState struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type ekycSettingsState struct {
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}

// adminCommand: `after` of a command op.
type adminCommand struct {
	Action     string              `json:"action"`
	Reason     string              `json:"reason,omitempty"`
	FileName   string              `json:"file_name,omitempty"`
	File       []byte              `json:"file,omitempty"`
	PartyA     *contractPartyA     `json:"party_a,omitempty"`
	EKYC       *ekycSettingsState  `json:"ekyc,omitempty"`
	Mail       *mailTemplatesState `json:"mail,omitempty"`
	Pricing    *pricingCommand     `json:"pricing,omitempty"`    // op "pricing" (admin_apply_pricing.go)
	Avatar     []byte              `json:"avatar,omitempty"`     // op "avatar": the photo (JPEG), empty = mascot
	Member     *membershipCommand  `json:"member,omitempty"`     // op "membership" (admin_apply_membership.go)
	Payout     *payoutCommand      `json:"payout,omitempty"`     // op "payout" (admin_apply_payout.go)
	Withdrawal *withdrawalCommand  `json:"withdrawal,omitempty"` // op "withdrawal" (admin_apply_withdrawal.go)
}

func isAdminCommand(op string) bool { return slices.Contains(adminCommandKinds, op) }

// tenantKeyed: the command is about the unit, its key is the tenant id.
func tenantKeyed(op, action string) bool {
	return op == "ekyc_settings" || op == "mail_templates" || action == "request_all" || action == "party_a"
}

// commandState reads what a command is compared on, here (Admin's `before`; HUB's current state).
func (s *Server) commandState(ctx context.Context, tenant uuid.UUID, op string, cmd adminCommand, key uuid.UUID) (json.RawMessage, error) {
	if op == "pricing" {
		return s.pricingState(ctx, tenant, cmd)
	}
	if op == "avatar" || op == "payout" || op == "withdrawal" {
		return json.RawMessage(`{}`), nil
	}
	if op == "membership" {
		if cmd.Member == nil {
			return nil, errors.New("thiếu dữ liệu tham gia")
		}
		return s.membershipStateOf(ctx, tenant, cmd.Member)
	}
	action := cmd.Action
	var v any
	switch {
	case op == "ekyc_settings":
		url, err := s.lite.TenantSetting(ctx, uuid.Nil, ekycSetting)
		if err != nil {
			return nil, err
		}
		v = ekycSettingsState{URL: url, Enabled: s.ekycEnabled(ctx, tenant)}
	case op == "mail_templates":
		saved, err := s.savedMailTemplates(ctx)
		if err != nil {
			return nil, err
		}
		v = mailTemplatesState{Templates: saved}
	case action == "party_a":
		v = s.contractPartyA(ctx, tenant)
	case action == "request_all":
		v = struct{}{}
	case action == "approve":
		st := contractDocState{Status: "none"}
		c, err := s.contractByID(ctx, tenant, key)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if err == nil {
			st = contractDocState{ID: c.ID.String(), Status: c.Status}
		}
		v = st
	default:
		if err := s.lite.ensureContracts(ctx); err != nil {
			return nil, err
		}
		st := contractDocState{Status: "none"}
		c, found, err := s.currentContract(ctx, tenant, key)
		if err != nil {
			return nil, err
		}
		if found {
			st = contractDocState{ID: c.ID.String(), Status: c.Status}
		}
		v = st
	}
	return json.Marshal(v)
}

// validAdminCommand: the command is complete for its kind.
func validAdminCommand(op string, cmd adminCommand) bool {
	if op == "pricing" {
		return validPricingCommand(cmd)
	}
	if op == "avatar" {
		return cmd.Action == "avatar" && len(cmd.Avatar) <= avatarMaxBytes
	}
	if op == "membership" {
		return validMembershipCommand(cmd)
	}
	if op == "payout" {
		return validPayoutCommand(cmd)
	}
	if op == "withdrawal" {
		return validWithdrawalCommand(cmd)
	}
	if op == "ekyc_settings" {
		return cmd.Action == "ekyc_settings" && cmd.EKYC != nil
	}
	if op == "mail_templates" {
		return cmd.Action == "mail_templates" && cmd.Mail != nil
	}
	switch cmd.Action {
	case "reissue":
		return cmd.Reason != ""
	case "approve":
		return len(cmd.File) > 0 && cmd.FileName != ""
	case "party_a":
		return cmd.PartyA != nil
	}
	return slices.Contains(contractCommandActions, cmd.Action)
}

// commandWant: the state a settings command leaves.
func commandWant(op string, cmd adminCommand) json.RawMessage {
	var raw []byte
	if op == "membership" {
		raw, _ = json.Marshal(membershipState{Status: cmd.Member.Status})
	} else if op == "ekyc_settings" {
		raw, _ = json.Marshal(cmd.EKYC)
	} else if op == "mail_templates" {
		m := mailTemplatesState{Templates: cmd.Mail.Templates}
		if m.Templates == nil {
			m.Templates = map[string]mailTemplate{}
		}
		raw, _ = json.Marshal(m)
	} else if cmd.Action == "party_a" {
		raw, _ = json.Marshal(cmd.PartyA)
	}
	return raw
}

// commandVerdict: run HUB's handler, or "applied" (HUB already shows the result) / "conflict" with a note.
func (s *Server) commandVerdict(ctx context.Context, tenant, key uuid.UUID, op string, cmd adminCommand, before, cur json.RawMessage) (run bool, result, note string, err error) {
	if cmd.Action == "request_all" || op == "avatar" || op == "payout" || op == "withdrawal" {
		return true, "", "", nil
	}
	if want := commandWant(op, cmd); want != nil {
		switch {
		case sameState(cur, want):
			return false, "applied", "HUB đã giống", nil
		case sameState(cur, before):
			return true, "", "", nil
		}
		return false, "conflict", "HUB đã đổi khác: giữ HUB", nil
	}
	if sameState(cur, before) {
		return true, "", "", nil
	}
	var was, now contractDocState
	_ = json.Unmarshal(before, &was)
	_ = json.Unmarshal(cur, &now)
	switch cmd.Action {
	case "request":
		if now.Status == "requested" && now.ID != was.ID {
			return false, "applied", "HUB đã yêu cầu ký", nil
		}
	case "approve":
		if now.Status == "approved" && now.ID == was.ID {
			return false, "applied", "HUB đã duyệt", nil
		}
	case "cancel", "reissue":
		id, perr := uuid.Parse(was.ID)
		if perr != nil {
			break
		}
		old, err := s.contractByID(ctx, tenant, id)
		if errors.Is(err, sql.ErrNoRows) {
			break
		}
		if err != nil {
			return false, "", "", err
		}
		if cmd.Action == "cancel" && old.Status == "cancelled" {
			return false, "applied", "HUB đã hủy yêu cầu", nil
		}
		if cmd.Action == "reissue" && old.Status == "void" && now.Status == "requested" {
			return false, "applied", "HUB đã tạo lại hợp đồng", nil
		}
	}
	return false, "conflict", "HUB đã đổi khác: giữ HUB", nil
}

// applyAdminCommand: one command op on HUB (called by applyPeopleOp after the tenant, key and actor are parsed).
func (s *Server) applyAdminCommand(ctx context.Context, tenant, key, actor uuid.UUID, op peopleOp) (string, string, error) {
	if len(op.After) > adminCommandMaxBytes {
		return "conflict", "File quá lớn: duyệt trên HUB", nil
	}
	var cmd adminCommand
	if err := json.Unmarshal(op.After, &cmd); err != nil || !validAdminCommand(op.Op, cmd) {
		return "conflict", "dữ liệu thay đổi không hợp lệ", nil
	}
	if tenantKeyed(op.Op, cmd.Action) && key != tenant {
		return "conflict", "key hỏng", nil
	}
	if op.Op == "pricing" {
		if pricingKey(tenant, cmd) != key {
			return "conflict", "key hỏng", nil
		}
		if !s.featureOn(ctx, pricingCommandFeature) {
			return "conflict", "HUB chưa bật nhận khoán hoa hồng từ Admin", nil
		}
	} else if op.Op == "membership" {
		if membershipKey(*cmd.Member) != key {
			return "conflict", "key hỏng", nil
		}
		if !s.featureOn(ctx, membershipCommandFeature) {
			return "conflict", "HUB chưa bật nhận duyệt Publisher tham gia từ Admin", nil
		}
	} else if op.Op == "withdrawal" {
		if !s.featureOn(ctx, withdrawalCommandFeature) {
			return "conflict", "HUB chưa bật nhận duyệt rút tiền từ Admin", nil
		}
	} else if op.Op == "payout" {
		if payoutKey(tenant, *cmd.Payout) != key {
			return "conflict", "key hỏng", nil
		}
		if !s.featureOn(ctx, payoutCommandFeature) {
			return "conflict", "HUB chưa bật nhận nạp hoa hồng từ Admin", nil
		}
	} else if op.Op == "avatar" {
		if !s.featureOn(ctx, avatarCommandFeature) {
			return "conflict", "HUB chưa bật nhận ảnh đại diện từ Admin", nil
		}
	} else if op.Op == "mail_templates" {
		if !s.featureOn(ctx, mailCommandFeature) {
			return "conflict", "HUB chưa bật nhận cài đặt mẫu email từ Admin", nil
		}
	} else if !s.featureOn(ctx, adminCommandFeature) {
		return "conflict", "HUB chưa bật nhận thao tác hợp đồng / eKYC từ Admin", nil
	}
	requestID := "admin-apply:" + op.ID
	var audited bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_logs WHERE tenant_id=$1 AND action=$2 AND request_id=$3)`,
		tenant, "admin_sync."+op.Op, requestID).Scan(&audited); err != nil {
		return "", "", err
	}
	if audited {
		return "applied", "HUB đã ghi lịch sử", nil
	}
	r, err := s.peopleRequest(ctx, tenant, actor, key, op)
	if err != nil {
		return peopleApplyFailure(err)
	}
	cur, err := s.commandState(ctx, tenant, op.Op, cmd, key)
	if err != nil {
		return "", "", err
	}
	run, result, note, err := s.commandVerdict(ctx, tenant, key, op.Op, cmd, op.Before, cur)
	if err != nil {
		return "", "", err
	}
	if result == "conflict" {
		return result, note, nil
	}
	if run && cmd.Action == "remind" {
		// One reminder per member every 10 minutes (HUB's route keeps that pace in memory; admin-apply is a new process).
		var recent bool
		if err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM audit_logs WHERE tenant_id=$1 AND action='admin_sync.contract' AND target=$2
			AND metadata LIKE '%"action":"remind"%' AND metadata LIKE '%"note":""%' AND created_at > now() - interval '10 minutes')`, tenant, op.Key).Scan(&recent); err != nil {
			return "", "", err
		}
		if recent {
			run, note = false, "đã nhắc trong 10 phút"
		}
	}
	if run {
		code, msg, err := s.runAdminCommand(r, tenant, key, op.Op, cmd)
		switch {
		case err != nil:
			return "", "", err
		case code >= 500:
			return "", "", fmt.Errorf("HUB trả %d: %s", code, msg)
		case code >= 300:
			return "conflict", msg, nil
		}
		note = msg
		if want := commandWant(op.Op, cmd); want != nil {
			now, err := s.commandState(ctx, tenant, op.Op, cmd, key)
			if err != nil {
				return "", "", err
			}
			if !sameState(now, want) {
				return "conflict", "HUB lưu khác giá trị Admin gửi: giữ HUB", nil
			}
		}
	}
	// What was done, never the body (Bên A, eKYC address) nor the file.
	meta, _ := json.Marshal(map[string]string{"by": "Admin: " + op.ActorName, "admin_user": op.Actor, "op_id": op.ID, "action": cmd.Action, "note": note})
	if err := s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: "admin_sync." + op.Op, Target: op.Key,
		Metadata: string(meta), RequestID: requestID,
	}); err != nil {
		return "", "", err
	}
	return "applied", note, nil
}

// runAdminCommand runs HUB's handler for the command's route on r (the actor's request from peopleRequest). The
// answer: its status and, when refused, its message; request_all calls what the route starts in the background,
// synchronously (admin-apply is a short-lived process).
func (s *Server) runAdminCommand(r *http.Request, tenant, key uuid.UUID, op string, cmd adminCommand) (int, string, error) {
	method := http.MethodPost
	params := map[string]string{}
	var body []byte
	var h http.HandlerFunc
	switch {
	case op == "pricing":
		return s.runPricingCommand(r, cmd)
	case op == "membership":
		return s.runMembershipCommand(r, cmd)
	case op == "payout":
		return s.runPayoutCommand(r, cmd)
	case op == "withdrawal":
		return s.runWithdrawalCommand(r, key, cmd)
	case op == "avatar":
		if len(cmd.Avatar) == 0 {
			s.deleteFile(r.Context(), areaAvatars, key.String()+".jpg")
			return http.StatusOK, "về mascot", nil
		}
		jpg, err := squareAvatar(cmd.Avatar)
		if err != nil {
			return http.StatusBadRequest, err.Error(), nil
		}
		if err := s.putFile(r.Context(), areaAvatars, key.String()+".jpg", jpg, 0o600); err != nil {
			return 0, "", err
		}
		return http.StatusOK, "đổi ảnh", nil
	case op == "ekyc_settings":
		method, h = http.MethodPut, s.putEKYCSettings
		body, _ = json.Marshal(map[string]any{"url": cmd.EKYC.URL, "enabled": cmd.EKYC.Enabled})
	case op == "mail_templates":
		method, h = http.MethodPut, s.putMailTemplates
		body, _ = json.Marshal(map[string]any{"templates": cmd.Mail.Templates})
	case cmd.Action == "party_a":
		method, h = http.MethodPut, s.putContractPartyA
		body, _ = json.Marshal(cmd.PartyA)
	case cmd.Action == "request_all":
		pubs, err := s.contractsToAsk(r.Context(), tenant)
		if err != nil {
			return 0, "", err
		}
		rest := 0
		if len(pubs) > requestAllPerRun {
			pubs, rest = pubs[:requestAllPerRun], len(pubs)-requestAllPerRun
		}
		n, err := s.askAll(r.Context(), tenant, pubs, s.adminName(r), s.appBase(r))
		if err != nil {
			return 0, "", err
		}
		if rest > 0 {
			return 0, "", fmt.Errorf("đã gửi %d, còn %d người, tiếp ở gói sau", n, rest)
		}
		return http.StatusOK, fmt.Sprintf("HUB gửi yêu cầu ký cho %d thành viên", n), nil
	case cmd.Action == "approve":
		// approveContract's own checks, then approveWith on the file as it is (no multipart copy: admin-apply runs in
		// 128 MB). The rights were checked by peopleRequest (unit admin).
		c, err := s.contractByID(r.Context(), tenant, key)
		if errors.Is(err, sql.ErrNoRows) {
			return http.StatusNotFound, "không tìm thấy hợp đồng", nil
		}
		if err != nil {
			return 0, "", err
		}
		if c.Status != "signed" {
			return http.StatusConflict, "Chỉ duyệt được hợp đồng thành viên đã ký", nil
		}
		if len(cmd.File) > maxCompanyFile {
			return http.StatusBadRequest, "File tối đa 20 MB", nil
		}
		if _, msg := s.approveWith(r.Context(), tenant, c, cmd.File, filepath.Base(cmd.FileName), s.adminName(r), s.appBase(r)); msg != "" {
			return http.StatusUnprocessableEntity, msg, nil
		}
		return http.StatusOK, "", nil
	default:
		params["publisher"] = key.String()
		switch cmd.Action {
		case "request":
			h = s.requestContract
		case "remind":
			h = s.remindContract
		case "cancel":
			h = s.cancelContract
		case "reissue":
			h = s.reissueContract
			body, _ = json.Marshal(map[string]string{"reason": cmd.Reason})
		default:
			return http.StatusBadRequest, "thao tác lạ", nil
		}
	}
	code, resp := serveAs(r, method, params, "", body, h)
	if code < 300 {
		return code, "", nil
	}
	return code, errorMessageOf(resp, code), nil
}

// serveAs runs handler h on a copy of r (the actor's request) with the route's parameters, query and JSON body; the
// answer's status and body.
func serveAs(r *http.Request, method string, params map[string]string, query string, body []byte, h http.HandlerFunc) (int, []byte) {
	rctx := chi.NewRouteContext()
	for k, v := range params {
		rctx.URLParams.Add(k, v)
	}
	req := r.Clone(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
	req.Method = method
	u := *r.URL
	u.RawQuery = query
	req.URL = &u
	req.Header = http.Header{"Content-Type": {"application/json"}}
	req.Body, req.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec.Code, rec.Body.Bytes()
}
