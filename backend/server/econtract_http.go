package server

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// The contract site (owner, 2026-10-11: "khi ký sẽ chuyển qua web econtract.3rdvn.io.vn giống như ekyc"). Signing
// happens there, not in the app, and the site cannot be used on its own: the app makes a one-time link (only while
// the member is asked to sign), opening it trades it for a session held by that tab (30 minutes, header
// X-Contract-Token), and the link is dead from then on. The session reaches this member's current contract only.

const econtractSetting = "econtract_url"

// econtractBase: the saved address of the contract site, else the app's own /econtract page.
func (s *Server) econtractBase(r *http.Request) string {
	if v, err := s.lite.TenantSetting(r.Context(), uuid.Nil, econtractSetting); err == nil && v != "" {
		return strings.TrimRight(v, "/")
	}
	return s.appBase(r)
}

func (s *Server) econtractLink(r *http.Request, token string) string {
	return s.econtractBase(r) + "/econtract?token=" + token
}

// POST /econtract/open {token}
func (s *Server) econtractOpen(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !signupLimiter.allow("econtract-open:"+platformhttp.ClientIP(r), 30, 10*time.Minute) {
		tooMany(w, r)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.Token == "" || s.lite.ensureContracts(ctx) != nil {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "contract_link", "Mở trang ký từ tài khoản 3RDHub của bạn")
		return
	}
	tx, err := s.lite.db.BeginTx(ctx, nil)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback()
	var tenant, pub, user string
	if err := tx.QueryRowContext(ctx, `SELECT tenant_id, publisher_id, user_id FROM contract_handoff WHERE token_hash = ? AND expires_at > ?`, tokenHex(body.Token), time.Now().Unix()).Scan(&tenant, &pub, &user); err != nil {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "contract_link_used", "Link ký đã dùng hoặc đã hết hạn")
		return
	}
	session, err := newToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	_, _ = tx.ExecContext(ctx, `DELETE FROM contract_handoff WHERE token_hash = ?`, tokenHex(body.Token))
	_, _ = tx.ExecContext(ctx, `DELETE FROM contract_session WHERE expires_at < ? OR (tenant_id = ? AND publisher_id = ?)`, time.Now().Unix(), tenant, pub)
	if _, err := tx.ExecContext(ctx, `INSERT INTO contract_session (token_hash, tenant_id, publisher_id, user_id, expires_at) VALUES (?,?,?,?,?)`,
		tokenHex(session), tenant, pub, user, time.Now().Add(handoffTTL).Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(); err != nil {
		writeInternal(w, r, err)
		return
	}
	if tid, err := uuid.Parse(tenant); err == nil { // identity_log.go
		uid, _ := uuid.Parse(user)
		pid, _ := uuid.Parse(pub)
		s.idLog(ctx, tid, uid, "contract.link_opened", pid, map[string]any{"device": deviceOf(r.UserAgent())})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"session": session})
}

type econtractWho struct {
	tenant, pub, user uuid.UUID
	email             string
}

// econtractSession: the member holding this tab's contract session.
func (s *Server) econtractSession(w http.ResponseWriter, r *http.Request) (econtractWho, bool) {
	var who econtractWho
	token := strings.TrimSpace(r.Header.Get("X-Contract-Token"))
	if token == "" || s.lite.ensureContracts(r.Context()) != nil {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "contract_link", "Mở trang ký từ tài khoản 3RDHub của bạn")
		return who, false
	}
	var tenant, pub, user string
	if err := s.lite.db.QueryRowContext(r.Context(), `SELECT tenant_id, publisher_id, user_id FROM contract_session WHERE token_hash = ? AND expires_at > ?`, tokenHex(token), time.Now().Unix()).Scan(&tenant, &pub, &user); err != nil {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "contract_link", "Phiên ký đã hết, mở lại từ tài khoản 3RDHub")
		return who, false
	}
	who.tenant, _ = uuid.Parse(tenant)
	who.pub, _ = uuid.Parse(pub)
	who.user, _ = uuid.Parse(user)
	u, err := s.q.GetUserByID(r.Context(), who.user)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "contract_link", "Mở trang ký từ tài khoản 3RDHub của bạn")
		return who, false
	}
	who.email = u.Email
	return who, true
}

// GET /econtract/me — the contract this session is for.
func (s *Server) econtractMe(w http.ResponseWriter, r *http.Request) {
	who, ok := s.econtractSession(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	c, found, err := s.currentContract(ctx, who.tenant, who.pub)
	if err != nil || !found {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Không có hợp đồng")
		return
	}
	view, err := s.contractJSON(ctx, who.tenant, c)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	view["email"] = maskEmail(who.email)
	view["app_url"] = s.appBase(r) + "/account/contract"
	view["brand"] = s.loadAppearance(ctx).ProductName
	platformhttp.WriteData(w, http.StatusOK, view)
}

// GET /econtract/file — the contract (?view=1 marks where to sign).
func (s *Server) econtractFile(w http.ResponseWriter, r *http.Request) {
	who, ok := s.econtractSession(w, r)
	if !ok {
		return
	}
	c, found, err := s.currentContract(r.Context(), who.tenant, who.pub)
	if err != nil || !found {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "Không có hợp đồng")
		return
	}
	s.serveContract(w, r, who.tenant, c)
}

func hashOTP(pub uuid.UUID, code string) string {
	sum := sha256.Sum256([]byte(pub.String() + ":" + code))
	return hex.EncodeToString(sum[:])
}

// waitingContract: the member's contract that is asked and not signed, with a complete Party B.
func (s *Server) waitingContract(w http.ResponseWriter, r *http.Request, who econtractWho) (memberContract, contractPartyB, bool) {
	ctx := r.Context()
	c, found, err := s.currentContract(ctx, who.tenant, who.pub)
	if err != nil {
		writeInternal(w, r, err)
		return c, contractPartyB{}, false
	}
	if !found || c.Status != "requested" {
		platformhttp.WriteError(w, r, http.StatusConflict, "not_requested", "Không có hợp đồng nào đang chờ bạn ký")
		return c, contractPartyB{}, false
	}
	b, err := s.partyBOf(ctx, who.tenant, who.pub)
	if err != nil {
		writeInternal(w, r, err)
		return c, b, false
	}
	if miss := b.missing(); len(miss) > 0 {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "incomplete", "Hồ sơ còn thiếu: "+strings.Join(miss, ", "))
		return c, b, false
	}
	return c, b, true
}

// POST /econtract/otp — mails a 6-digit code to the member's sign-in email.
func (s *Server) econtractOTP(w http.ResponseWriter, r *http.Request) {
	who, ok := s.econtractSession(w, r)
	if !ok {
		return
	}
	_, b, ok := s.waitingContract(w, r, who)
	if !ok {
		return
	}
	ctx := r.Context()
	var sent int64
	_ = s.lite.db.QueryRowContext(ctx, `SELECT sent_at FROM contract_otp WHERE tenant_id = ? AND publisher_id = ?`, who.tenant.String(), who.pub.String()).Scan(&sent)
	if wait := time.Until(time.Unix(sent, 0).Add(contractOTPGap)); wait > 0 {
		platformhttp.WriteError(w, r, http.StatusTooManyRequests, "wait", fmt.Sprintf("Đợi %d giây rồi gửi lại mã", int(wait.Seconds())+1))
		return
	}
	_, mailCfg, open := s.resetOpen(ctx)
	if !open {
		platformhttp.WriteError(w, r, http.StatusServiceUnavailable, "mail_disabled", "Hệ thống chưa cài đặt gửi email")
		return
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	code := fmt.Sprintf("%06d", n.Int64())
	now := time.Now()
	if _, err := s.lite.db.ExecContext(ctx, `INSERT INTO contract_otp (tenant_id, publisher_id, code_hash, expires_at, sent_at, tries) VALUES (?,?,?,?,?,0)
ON CONFLICT(tenant_id, publisher_id) DO UPDATE SET code_hash = excluded.code_hash, expires_at = excluded.expires_at, sent_at = excluded.sent_at, tries = 0`,
		who.tenant.String(), who.pub.String(), hashOTP(who.pub, code), now.Add(contractOTPTTL).Unix(), now.Unix()); err != nil {
		writeInternal(w, r, err)
		return
	}
	vars := map[string]string{"thuong_hieu": s.loadAppearance(ctx).ProductName, "ten": b.Name, "email": who.email, "ma": code,
		"so_hop_dong": contractNumber(b.IDNumber), "thoi_han": "10 phút"}
	s.sendKind("contract_otp", mailCfg, renderMail(s.mailTemplates(ctx)["contract_otp"], s.mailFrame(ctx), who.email, "", vars))
	s.idLog(ctx, who.tenant, who.user, "contract.otp_sent", who.pub, map[string]any{"email": maskEmail(who.email)}) // never the code
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"sent": true, "email": maskEmail(who.email), "wait": int(contractOTPGap.Seconds())})
}

// POST /econtract/sign {code, agree}
func (s *Server) econtractSign(w http.ResponseWriter, r *http.Request) {
	who, ok := s.econtractSession(w, r)
	if !ok {
		return
	}
	var body struct {
		Code  string `json:"code"`
		Agree bool   `json:"agree"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "dữ liệu không hợp lệ")
		return
	}
	if !body.Agree {
		badRequest(w, r, "Bạn cần đồng ý với nội dung hợp đồng")
		return
	}
	c, b, ok := s.waitingContract(w, r, who)
	if !ok {
		return
	}
	ctx := r.Context()
	tenant, pub := who.tenant.String(), who.pub.String()
	var hash string
	var expires int64
	var tries int
	err := s.lite.db.QueryRowContext(ctx, `SELECT code_hash, expires_at, tries FROM contract_otp WHERE tenant_id = ? AND publisher_id = ?`, tenant, pub).Scan(&hash, &expires, &tries)
	if err == sql.ErrNoRows || (err == nil && (time.Now().Unix() > expires || tries >= contractOTPTries)) {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "otp_expired", "Mã đã hết hạn hoặc nhập sai quá nhiều lần. Bấm gửi lại mã.")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if hashOTP(who.pub, strings.TrimSpace(body.Code)) != hash {
		_, _ = s.lite.db.ExecContext(ctx, `UPDATE contract_otp SET tries = tries + 1 WHERE tenant_id = ? AND publisher_id = ?`, tenant, pub)
		s.idLog(ctx, who.tenant, who.user, "contract.otp_wrong", who.pub, map[string]any{"tries_left": max(contractOTPTries-tries-1, 0)})
		msg := fmt.Sprintf("Mã không đúng, còn %d lần thử", contractOTPTries-tries-1)
		if contractOTPTries-tries-1 <= 0 {
			msg = "Mã không đúng. Bấm gửi lại mã."
		}
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "otp_wrong", msg)
		return
	}
	at := time.Now().UTC().Truncate(time.Second)
	number := contractNumber(b.IDNumber)
	partyB, _ := json.Marshal(b)
	res, err := s.lite.db.ExecContext(ctx, `UPDATE contract_doc SET status = 'signed', number = ?, party_b = ?, signed_name = ?, signed_at = ?, signed_email = ?, ip = ?, device = ?, digest = ?
WHERE id = ? AND tenant_id = ? AND status = 'requested'`,
		number, string(partyB), b.Name, at.Unix(), who.email, platformhttp.ClientIP(r), deviceOf(r.UserAgent()), contractDigest(number, at, b), c.ID.String(), tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		platformhttp.WriteError(w, r, http.StatusConflict, "not_requested", "Hợp đồng này không còn chờ ký")
		return
	}
	_, _ = s.lite.db.ExecContext(ctx, `DELETE FROM contract_otp WHERE tenant_id = ? AND publisher_id = ?`, tenant, pub)
	s.idLog(ctx, who.tenant, who.user, "contract.signed", who.pub, map[string]any{"version": c.Version, "ip": platformhttp.ClientIP(r), "device": deviceOf(r.UserAgent())})
	s.notifyManagers(who.tenant, "mgr_contract_signed", map[string]string{"ten": b.Name, "so_hop_dong": number, "link": s.appBase(r) + "/user_manager/contracts"})
	// Party A signs by itself and approves (contract_auto.go); the minute loop retries if this run fails.
	s.autoApproveSoon()
	signed, err := s.contractByID(ctx, who.tenant, c.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	view, err := s.contractJSON(ctx, who.tenant, signed)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	view["app_url"] = s.appBase(r) + "/account/contract"
	platformhttp.WriteData(w, http.StatusOK, view)
}
