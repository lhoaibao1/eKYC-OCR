package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Quản trị eKYC và hợp đồng từ Admin (owner, 2026-12-10): HUB runs Admin's contract / eKYC commands through its own
// handlers, compare-and-set, once each.

func aaCommandsOn(t *testing.T) {
	t.Helper()
	featureCache.Lock()
	featureCache.on, featureCache.at = []string{adminCommandFeature}, time.Now().Add(time.Hour)
	featureCache.Unlock()
	t.Cleanup(func() {
		featureCache.Lock()
		featureCache.at = time.Time{}
		featureCache.Unlock()
	})
}

func aaCommand(t *testing.T, s *Server, tenant uuid.UUID, op string, key uuid.UUID, before any, cmd adminCommand) peopleOp {
	t.Helper()
	if before == nil {
		raw, err := s.commandState(context.Background(), tenant, op, cmd, key)
		if err != nil {
			t.Fatal(err)
		}
		before = raw
	}
	return aaOp(tenant, op, key, before, cmd)
}

func aaContract(t *testing.T, s *Server, tenant, pub uuid.UUID) contractDocState {
	t.Helper()
	raw, err := s.commandState(context.Background(), tenant, "contract", adminCommand{Action: "request"}, pub)
	if err != nil {
		t.Fatal(err)
	}
	var st contractDocState
	_ = json.Unmarshal(raw, &st)
	return st
}

func TestAdminApplyContractCommands(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	m, _ := aaMember(t, s, tenant, slug, "Signer", "publisher")
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	aaCommandsOn(t)
	if err := s.lite.ensureContracts(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.lite.db.Exec(`DELETE FROM contract_doc WHERE tenant_id = ?`, tenant.String()) })
	apply := func(actor personIDs, ops ...peopleOp) ([]string, error) {
		t.Helper()
		for i := range ops {
			ops[i].Actor = actor.User.String()
		}
		return s.AdminApply(ctx, aaBundle(t, time.Now(), ops...))
	}
	expect := func(op peopleOp, want, note string) {
		t.Helper()
		got, n := aaResult(t, s, op.ID)
		if got != want || !strings.Contains(n, note) {
			t.Fatalf("%s: %s (%s), want %s (%s)", string(op.After)[:min(80, len(op.After))], got, n, want, note)
		}
	}
	versions := func() int {
		var n int
		_ = s.lite.db.QueryRow(`SELECT count(*) FROM contract_doc WHERE tenant_id = ? AND publisher_id = ?`, tenant.String(), m.Publisher.String()).Scan(&n)
		return n
	}

	// eKYC not done: HUB's handler refuses (4xx) → conflict with its message.
	if _, err := s.pool.Exec(ctx, `UPDATE publishers SET status = 'pending' WHERE id = $1`, m.Publisher); err != nil {
		t.Fatal(err)
	}
	early := aaCommand(t, s, tenant, "contract", m.Publisher, nil, adminCommand{Action: "request"})
	if _, err := apply(admin, early); err != nil {
		t.Fatal(err)
	}
	expect(early, "conflict", "chưa hoàn tất định danh")
	if _, err := s.pool.Exec(ctx, `UPDATE publishers SET status = 'approved' WHERE id = $1`, m.Publisher); err != nil {
		t.Fatal(err)
	}

	// An actor who is not the unit's admin on HUB: refused, nothing asked.
	member := aaCommand(t, s, tenant, "contract", m.Publisher, nil, adminCommand{Action: "request"})
	if _, err := apply(m, member); err != nil {
		t.Fatal(err)
	}
	expect(member, "conflict", "quản trị đơn vị")
	if versions() != 0 {
		t.Fatal("refused actor asked to sign")
	}

	// A 5xx from HUB's handler is not recorded (retried); the same bundle applies once the fault is gone.
	req := aaCommand(t, s, tenant, "contract", m.Publisher, nil, adminCommand{Action: "request"})
	req.Actor = admin.User.String()
	bundle := aaBundle(t, time.Now(), req)
	if _, err := s.lite.db.Exec(`CREATE TRIGGER lab_fail_contract BEFORE INSERT ON contract_doc BEGIN SELECT RAISE(ABORT,'lab'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdminApply(ctx, bundle); err == nil {
		t.Fatal("5xx must fail the run")
	}
	var seen int
	_ = s.lite.db.QueryRow(`SELECT count(*) FROM admin_applied_ops WHERE op_id = ?`, req.ID).Scan(&seen)
	if seen != 0 {
		t.Fatal("5xx recorded")
	}
	if _, err := s.lite.db.Exec(`DROP TRIGGER lab_fail_contract`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AdminApply(ctx, bundle); err != nil {
		t.Fatal(err)
	}
	expect(req, "applied", "")
	first := aaContract(t, s, tenant, m.Publisher)
	if first.Status != "requested" || versions() != 1 {
		t.Fatalf("request on HUB: %+v, %d versions", first, versions())
	}
	// The same bundle again: nothing new. The same click again (older before): HUB already asked.
	lines, err := s.AdminApply(ctx, bundle)
	if err != nil || !strings.Contains(lines[0], "đã có 1") || versions() != 1 {
		t.Fatalf("idempotent re-run: %v %v, %d versions", lines, err, versions())
	}
	twice := aaCommand(t, s, tenant, "contract", m.Publisher, contractDocState{Status: "none"}, adminCommand{Action: "request"})
	if _, err := apply(admin, twice); err != nil {
		t.Fatal(err)
	}
	expect(twice, "applied", "HUB đã yêu cầu ký")
	if versions() != 1 {
		t.Fatal("asked twice")
	}

	// remind: applied on the same request; on another one (HUB changed) conflict.
	remind := aaCommand(t, s, tenant, "contract", m.Publisher, nil, adminCommand{Action: "remind"})
	stale := aaCommand(t, s, tenant, "contract", m.Publisher, contractDocState{ID: uuid.NewString(), Status: "requested"}, adminCommand{Action: "remind"})
	if _, err := apply(admin, remind, stale); err != nil {
		t.Fatal(err)
	}
	expect(remind, "applied", "")
	expect(stale, "conflict", "HUB đã đổi khác")
	// A second reminder within 10 minutes is not sent again.
	remind2 := aaCommand(t, s, tenant, "contract", m.Publisher, nil, adminCommand{Action: "remind"})
	if _, err := apply(admin, remind2); err != nil {
		t.Fatal(err)
	}
	expect(remind2, "applied", "đã nhắc trong 10 phút")

	// cancel: applied, then the same cancel again is a no-op.
	cancel := aaCommand(t, s, tenant, "contract", m.Publisher, nil, adminCommand{Action: "cancel"})
	again := aaOp(tenant, "contract", m.Publisher, first, adminCommand{Action: "cancel"})
	if _, err := apply(admin, cancel, again); err != nil {
		t.Fatal(err)
	}
	expect(cancel, "applied", "")
	expect(again, "applied", "HUB đã hủy yêu cầu")
	if st := aaContract(t, s, tenant, m.Publisher); st.Status != "cancelled" {
		t.Fatalf("cancel on HUB: %+v", st)
	}

	// Ask again, the member signs; reissue voids it and asks for a new version.
	ask := aaCommand(t, s, tenant, "contract", m.Publisher, nil, adminCommand{Action: "request"})
	if _, err := apply(admin, ask); err != nil {
		t.Fatal(err)
	}
	expect(ask, "applied", "")
	second := aaContract(t, s, tenant, m.Publisher)
	if _, err := s.lite.db.Exec(`UPDATE contract_doc SET status = 'signed', signed_at = ? WHERE id = ?`, time.Now().Unix(), second.ID); err != nil {
		t.Fatal(err)
	}
	noReason := aaCommand(t, s, tenant, "contract", m.Publisher, nil, adminCommand{Action: "reissue"})
	reissue := aaCommand(t, s, tenant, "contract", m.Publisher, nil, adminCommand{Action: "reissue", Reason: "Sai số tài khoản"})
	if _, err := apply(admin, noReason, reissue); err != nil {
		t.Fatal(err)
	}
	expect(noReason, "conflict", "không hợp lệ")
	expect(reissue, "applied", "")
	third := aaContract(t, s, tenant, m.Publisher)
	old, err := s.contractByID(ctx, tenant, uuid.MustParse(second.ID))
	if err != nil || old.Status != "void" || old.CloseReason != "Sai số tài khoản" || third.Status != "requested" || third.ID == second.ID {
		t.Fatalf("reissue on HUB: old %s (%v), now %+v", old.Status, err, third)
	}
	redo := aaOp(tenant, "contract", m.Publisher, contractDocState{ID: second.ID, Status: "signed"}, adminCommand{Action: "reissue", Reason: "Sai số tài khoản"})
	if _, err := apply(admin, redo); err != nil {
		t.Fatal(err)
	}
	expect(redo, "applied", "HUB đã tạo lại hợp đồng")

	// approve with the company-signed file: on a version not signed → conflict; signed → approved; again → no-op.
	key := uuid.MustParse(third.ID)
	pdf := []byte("%PDF-1.7\n1 0 obj << /Type /Sig /ByteRange [0 10 20 30] /Name (LAB Company) >> endobj\n%%EOF")
	early2 := aaOp(tenant, "contract", key, contractDocState{ID: third.ID, Status: "signed"}, adminCommand{Action: "approve", FileName: "Hop-dong.pdf", File: pdf})
	if _, err := apply(admin, early2); err != nil {
		t.Fatal(err)
	}
	expect(early2, "conflict", "HUB đã đổi khác")
	if _, err := s.lite.db.Exec(`UPDATE contract_doc SET status = 'signed', signed_at = ? WHERE id = ?`, time.Now().Unix(), third.ID); err != nil {
		t.Fatal(err)
	}
	// Bigger than admin-apply should hold: refused unread.
	huge := aaCommand(t, s, tenant, "contract", key, nil, adminCommand{Action: "approve", FileName: "Hop-dong.pdf", File: make([]byte, 5<<20)})
	if _, err := apply(admin, huge); err != nil {
		t.Fatal(err)
	}
	expect(huge, "conflict", "File quá lớn")
	unsigned := aaCommand(t, s, tenant, "contract", key, nil, adminCommand{Action: "approve", FileName: "Hop-dong.pdf", File: []byte("%PDF-1.7 plain")})
	approve := aaCommand(t, s, tenant, "contract", key, nil, adminCommand{Action: "approve", FileName: "Hop-dong.pdf", File: pdf})
	approve2 := aaCommand(t, s, tenant, "contract", key, nil, adminCommand{Action: "approve", FileName: "Hop-dong.pdf", File: pdf})
	if _, err := apply(admin, unsigned, approve, approve2); err != nil {
		t.Fatal(err)
	}
	expect(unsigned, "conflict", "chưa có chữ ký số")
	expect(approve, "applied", "")
	expect(approve2, "applied", "HUB đã duyệt")
	if c, err := s.contractByID(ctx, tenant, key); err != nil || c.Status != "approved" || c.CompanySigner != "LAB Company" {
		t.Fatalf("approve on HUB: %+v %v", c.Status, err)
	}
	// The audit row names the action, never the file.
	var meta string
	if err := s.pool.QueryRow(ctx, `SELECT metadata::text FROM audit_logs WHERE tenant_id = $1 AND request_id = $2`, tenant, "admin-apply:"+approve.ID).Scan(&meta); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(meta, `"approve"`) || strings.Contains(meta, "PDF") || strings.Contains(meta, "JVBER") {
		t.Fatalf("audit metadata: %s", meta)
	}

	// Bên A: applied, no-op, conflict.
	partyA := &contractPartyA{TaxCode: "0312345678", AccountNumber: "0011002233", Bank: "LAB Bank"}
	setA := aaCommand(t, s, tenant, "contract", tenant, nil, adminCommand{Action: "party_a", PartyA: partyA})
	sameA := aaOp(tenant, "contract", tenant, contractPartyA{}, adminCommand{Action: "party_a", PartyA: partyA})
	otherA := aaOp(tenant, "contract", tenant, contractPartyA{TaxCode: "999"}, adminCommand{Action: "party_a", PartyA: &contractPartyA{TaxCode: "111"}})
	wrongKey := aaOp(tenant, "contract", m.Publisher, contractPartyA{}, adminCommand{Action: "party_a", PartyA: partyA})
	if _, err := apply(admin, setA, sameA, otherA, wrongKey); err != nil {
		t.Fatal(err)
	}
	expect(setA, "applied", "")
	expect(sameA, "applied", "HUB đã giống")
	expect(otherA, "conflict", "HUB đã đổi khác")
	expect(wrongKey, "conflict", "key hỏng")
	if a := s.contractPartyA(ctx, tenant); a != *partyA {
		t.Fatalf("Bên A on HUB: %+v", a)
	}
}

func TestAdminApplyContractRequestAll(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	m, _ := aaMember(t, s, tenant, slug, "Everyone", "publisher")
	m2, _ := aaMember(t, s, tenant, slug, "Everyone2", "publisher")
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	was := requestAllPerRun
	requestAllPerRun = 1 // two to ask: one per run
	t.Cleanup(func() { requestAllPerRun = was })
	if err := s.lite.ensureContracts(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.lite.db.Exec(`DELETE FROM contract_doc WHERE tenant_id = ?`, tenant.String()) })
	if _, err := s.pool.Exec(ctx, `UPDATE publishers SET status = CASE WHEN id IN ($2, $3) THEN 'approved' ELSE 'pending' END WHERE tenant_id = $1`, tenant, m.Publisher, m2.Publisher); err != nil {
		t.Fatal(err)
	}
	all := aaCommand(t, s, tenant, "contract", tenant, nil, adminCommand{Action: "request_all"})
	all.Actor = admin.User.String()
	// Release item off: HUB refuses (conflict), nothing asked.
	featureCache.Lock()
	featureCache.on, featureCache.at = []string{}, time.Now().Add(time.Hour)
	featureCache.Unlock()
	off := all
	off.ID = uuid.NewString()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), off)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, off.ID); got != "conflict" || !strings.Contains(note, "chưa bật") {
		t.Fatalf("release item off: %s %s", got, note)
	}
	aaCommandsOn(t)
	// First run: one asked, the rest left for the next bundle (transient, not recorded).
	bundle := aaBundle(t, time.Now(), all)
	if _, err := s.AdminApply(ctx, bundle); err == nil || !strings.Contains(err.Error(), "còn 1") {
		t.Fatalf("request_all first run: %v", err)
	}
	var seen int
	_ = s.lite.db.QueryRow(`SELECT count(*) FROM admin_applied_ops WHERE op_id = ?`, all.ID).Scan(&seen)
	if seen != 0 {
		t.Fatal("partial request_all recorded")
	}
	if _, err := s.AdminApply(ctx, bundle); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, all.ID); got != "applied" || !strings.Contains(note, "1 thành viên") {
		t.Fatalf("request_all: %s %s", got, note)
	}
	for _, p := range []personIDs{m, m2} {
		if st := aaContract(t, s, tenant, p.Publisher); st.Status != "requested" {
			t.Fatalf("request_all on HUB: %+v", st)
		}
	}
}

func TestAdminApplyEKYCSettings(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	m, _ := aaMember(t, s, tenant, slug, "Member", "publisher")
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	aaCommandsOn(t)
	t.Cleanup(func() { _ = s.lite.SaveTenantSetting(ctx, uuid.Nil, ekycSetting, "") })
	want := &ekycSettingsState{URL: "https://ekyc.lab.example", Enabled: false}
	set := aaCommand(t, s, tenant, "ekyc_settings", tenant, nil, adminCommand{Action: "ekyc_settings", EKYC: want})
	if !sameState(set.Before, json.RawMessage(`{"url":"","enabled":true}`)) {
		t.Fatalf("before: %s", set.Before)
	}
	byMember := aaCommand(t, s, tenant, "ekyc_settings", tenant, nil, adminCommand{Action: "ekyc_settings", EKYC: want})
	byMember.Actor = m.User.String()
	set.Actor = admin.User.String()
	same := aaOp(tenant, "ekyc_settings", tenant, ekycSettingsState{Enabled: true}, adminCommand{Action: "ekyc_settings", EKYC: want})
	same.Actor = admin.User.String()
	other := aaOp(tenant, "ekyc_settings", tenant, ekycSettingsState{URL: "https://old.example", Enabled: true}, adminCommand{Action: "ekyc_settings", EKYC: &ekycSettingsState{Enabled: true}})
	other.Actor = admin.User.String()
	bundle := aaBundle(t, time.Now(), byMember, set, same, other)
	if _, err := s.AdminApply(ctx, bundle); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		op         peopleOp
		want, note string
	}{{byMember, "conflict", "quản lý cài đặt"}, {set, "applied", ""}, {same, "applied", "HUB đã giống"}, {other, "conflict", "HUB đã đổi khác"}} {
		if got, note := aaResult(t, s, c.op.ID); got != c.want || !strings.Contains(note, c.note) {
			t.Fatalf("%s: %s (%s), want %s", c.op.ID, got, note, c.want)
		}
	}
	if url, _ := s.lite.TenantSetting(ctx, uuid.Nil, ekycSetting); url != want.URL || s.ekycEnabled(ctx, tenant) {
		t.Fatalf("eKYC on HUB: %q enabled=%v", url, s.ekycEnabled(ctx, tenant))
	}
	lines, err := s.AdminApply(ctx, bundle)
	if err != nil || !strings.Contains(lines[0], "đã có 4") {
		t.Fatalf("idempotent re-run: %v %v", lines, err)
	}
}

// Mẫu email from Admin (owner, 2026-12-10: "eKYC và Hợp đồng là cài đặt và config luôn á m ơi"): HUB saves the texts
// through its own handler, compare-and-set on the whole stored value, behind its own release item; the contract
// mails changing leaves a line in the identity log.
func TestAdminApplyMailTemplates(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	m, _ := aaMember(t, s, tenant, slug, "Member", "publisher")
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	t.Cleanup(func() { _ = s.lite.SaveTenantSetting(ctx, uuid.Nil, mailTemplatesKey, "") })
	want := &mailTemplatesState{Templates: map[string]mailTemplate{"contract_request": mergeTemplate(defaultMailTemplates()["contract_request"], mailTemplate{Subject: "LAB ký hợp đồng"})}}
	cmd := adminCommand{Action: "mail_templates", Mail: want}

	// The release item off: refused.
	off := aaCommand(t, s, tenant, "mail_templates", tenant, nil, cmd)
	off.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), off)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, off.ID); got != "conflict" || !strings.Contains(note, "mẫu email") {
		t.Fatalf("item off: %s %s", got, note)
	}
	featureCache.Lock()
	featureCache.on, featureCache.at = []string{adminCommandFeature, mailCommandFeature}, time.Now().Add(time.Hour)
	featureCache.Unlock()
	t.Cleanup(func() {
		featureCache.Lock()
		featureCache.at = time.Time{}
		featureCache.Unlock()
	})
	set := aaCommand(t, s, tenant, "mail_templates", tenant, nil, cmd)
	if !sameState(set.Before, json.RawMessage(`{"templates":{}}`)) {
		t.Fatalf("before: %s", set.Before)
	}
	set.Actor = admin.User.String()
	byMember := aaCommand(t, s, tenant, "mail_templates", tenant, nil, cmd)
	byMember.Actor = m.User.String()
	same := aaOp(tenant, "mail_templates", tenant, mailTemplatesState{Templates: map[string]mailTemplate{}}, cmd)
	same.Actor = admin.User.String()
	other := aaOp(tenant, "mail_templates", tenant, mailTemplatesState{Templates: map[string]mailTemplate{"verify": {Subject: "x"}}}, adminCommand{Action: "mail_templates", Mail: &mailTemplatesState{}})
	other.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), byMember, set, same, other)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		op         peopleOp
		want, note string
	}{{byMember, "conflict", "quản lý cài đặt"}, {set, "applied", ""}, {same, "applied", "HUB đã giống"}, {other, "conflict", "HUB đã đổi khác"}} {
		if got, note := aaResult(t, s, c.op.ID); got != c.want || !strings.Contains(note, c.note) {
			t.Fatalf("%s: %s (%s), want %s", c.op.ID, got, note, c.want)
		}
	}
	if got := s.mailTemplates(ctx)["contract_request"].Subject; got != "LAB ký hợp đồng" {
		t.Fatalf("subject on HUB: %q", got)
	}
	var logged, synced int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE action = 'contract.template_changed' AND actor_user_id = $2),
		count(*) FILTER (WHERE action = 'admin_sync.mail_templates') FROM audit_logs WHERE tenant_id = $1`, tenant, admin.User).Scan(&logged, &synced)
	if logged != 1 || synced != 2 {
		t.Fatalf("audit: template_changed %d, admin_sync %d", logged, synced)
	}
}

// Ảnh đại diện đổi trên Admin (owner, 2026-12-12: "đổi avta mà k đồng bộ?"): HUB stores the photo of the person who
// changed it, never someone else's, behind its own release item; empty = back to the mascot.
func TestAdminApplyAvatar(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	m, _ := aaMember(t, s, tenant, slug, "Member", "publisher")
	other, _ := aaMember(t, s, tenant, slug, "Other", "publisher")
	featureCache.Lock()
	featureCache.on, featureCache.at = []string{avatarCommandFeature}, time.Now().Add(time.Hour)
	featureCache.Unlock()
	t.Cleanup(func() {
		featureCache.Lock()
		featureCache.at = time.Time{}
		featureCache.Unlock()
		s.deleteFile(ctx, areaAvatars, m.User.String()+".jpg")
	})
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	set := aaCommand(t, s, tenant, "avatar", m.User, nil, adminCommand{Action: "avatar", Avatar: buf.Bytes()})
	set.Actor = m.User.String()
	forOther := aaCommand(t, s, tenant, "avatar", other.User, nil, adminCommand{Action: "avatar", Avatar: buf.Bytes()})
	forOther.Actor = m.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), set, forOther)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, set.ID); got != "applied" {
		t.Fatalf("own photo: %s (%s)", got, note)
	}
	if got, note := aaResult(t, s, forOther.ID); got != "conflict" || !strings.Contains(note, "ảnh của mình") {
		t.Fatalf("someone else's photo: %s (%s)", got, note)
	}
	if s.avatarURL(m.User) == "" || s.avatarURL(other.User) != "" {
		t.Fatalf("photos on HUB: %q %q", s.avatarURL(m.User), s.avatarURL(other.User))
	}
	clear := aaCommand(t, s, tenant, "avatar", m.User, nil, adminCommand{Action: "avatar"})
	clear.Actor = m.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), clear)); err != nil {
		t.Fatal(err)
	}
	if got, _ := aaResult(t, s, clear.ID); got != "applied" || s.avatarURL(m.User) != "" {
		t.Fatalf("back to the mascot: %s %q", got, s.avatarURL(m.User))
	}
}

// Publisher tham gia chiến dịch từ Admin (owner, 2026-12-13): HUB runs its own upsertMembership for the actor when the
// status is still what Admin saw; already there → applied; HUB changed meanwhile → conflict; a member without the
// campaigns right is refused; behind its own release item.
func TestAdminApplyMembership(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	m, _ := aaMember(t, s, tenant, slug, "Joiner", "publisher")
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	adv, project, camp := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO advertisers(id,tenant_id,name,status,integration_status) VALUES($1,$2,'Member adv','active','unconfigured')`, []any{adv, tenant}},
		{`INSERT INTO projects(id,tenant_id,advertiser_id,name,status) VALUES($1,$2,$3,'Member proj','active')`, []any{project, tenant, adv}},
		{`INSERT INTO campaigns(id,tenant_id,project_id,name,slug,status,destination_url,postback_token_hash,eligibility,commission) VALUES($1,$2,$3,'Member camp',$4,'active','https://example.test',$5,'open','{}')`, []any{camp, tenant, project, "MEM" + camp.String()[:8], hashToken(camp.String())}},
		{`INSERT INTO campaign_memberships(tenant_id,campaign_id,publisher_id,status) VALUES($1,$2,$3,'pending')`, []any{tenant, camp, m.Publisher}},
	} {
		if _, err := s.pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM campaign_memberships WHERE campaign_id = $1`, camp)
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM campaigns WHERE id = $1`, camp)
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM projects WHERE id = $1`, project)
		_, _ = s.pool.Exec(context.Background(), `DELETE FROM advertisers WHERE id = $1`, adv)
	})
	cmd := func(status string) adminCommand {
		return adminCommand{Action: "membership", Member: &membershipCommand{Campaign: camp, Publisher: m.Publisher, Status: status}}
	}
	key := membershipKey(*cmd("approved").Member)
	status := func() string {
		var st string
		_ = s.pool.QueryRow(ctx, `SELECT status FROM campaign_memberships WHERE campaign_id=$1 AND publisher_id=$2`, camp, m.Publisher).Scan(&st)
		return st
	}

	// Switch off: refused, nothing written.
	off := aaCommand(t, s, tenant, "membership", key, nil, cmd("approved"))
	off.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), off)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, off.ID); got != "conflict" || !strings.Contains(note, "chưa bật") || status() != "pending" {
		t.Fatalf("switch off: %s (%s) status %s", got, note, status())
	}

	featureCache.Lock()
	featureCache.on, featureCache.at = []string{membershipCommandFeature}, time.Now().Add(time.Hour)
	featureCache.Unlock()
	t.Cleanup(func() {
		featureCache.Lock()
		featureCache.at = time.Time{}
		featureCache.Unlock()
	})
	approve := aaCommand(t, s, tenant, "membership", key, nil, cmd("approved"))
	approve.Actor = admin.User.String()
	byMember := aaCommand(t, s, tenant, "membership", key, nil, cmd("approved"))
	byMember.Actor = m.User.String()
	stale := aaOp(tenant, "membership", key, membershipState{Status: "rejected"}, cmd("disabled"))
	stale.Actor = admin.User.String()
	// A member without campaigns.manage first (status must stay pending), then the admin.
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), byMember, stale)); err != nil {
		t.Fatal(err)
	}
	if got, _ := aaResult(t, s, byMember.ID); got != "conflict" || status() != "pending" {
		t.Fatalf("member without the right: %s, status %s", got, status())
	}
	if got, note := aaResult(t, s, stale.ID); got != "conflict" {
		t.Fatalf("HUB differs from before: %s (%s)", got, note)
	}
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), approve)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, approve.ID); got != "applied" || status() != "approved" {
		t.Fatalf("approve: %s (%s) status %s", got, note, status())
	}
	// Already approved on HUB: the same wish is applied without a second run.
	again := aaOp(tenant, "membership", key, membershipState{Status: "pending"}, cmd("approved"))
	again.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), again)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, again.ID); got != "applied" || !strings.Contains(note, "HUB đã giống") {
		t.Fatalf("already there: %s (%s)", got, note)
	}
}

// Nạp hoa hồng từ Admin (owner, 2026-12-19): HUB runs its own importPayoutRows for the actor — the amounts go to the
// members' balances once (the same batch again credits nothing more), a member without payments.manage is refused,
// a bad row records nothing; behind its own release item.
func TestAdminApplyPayout(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	s.ensureWallet(ctx)
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	plain, _ := aaMember(t, s, tenant, slug, "Plain", "publisher")
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	code := fmt.Sprintf("RD97%06d", n.Int64()+100000)
	email := "payout-" + uuid.NewString()[:8] + "@example.test"
	id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Chi Nạp", Email: email, Phone: "0912345678", Role: "publisher", Code: code})
	if err != nil {
		t.Fatal(err)
	}
	pub := uuid.MustParse(id)
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM wallet_credits WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM member_profiles WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, email)
	})
	credited := func() (cnt int, total int64) {
		_ = s.pool.QueryRow(ctx, `SELECT count(*), COALESCE(sum(amount),0) FROM wallet_credits WHERE publisher_id = $1`, pub).Scan(&cnt, &total)
		return
	}
	mk := func(rows ...payoutRow) adminCommand {
		p := &payoutCommand{Rows: rows}
		return adminCommand{Action: "payout", Payout: p}
	}
	good := mk(payoutRow{Code: code, Period: "PDV Test T11.2026", Gross: "1050000", Tax: "10", Note: "PDV Test"})
	key := payoutKey(tenant, *good.Payout)

	off := aaCommand(t, s, tenant, "payout", key, nil, good)
	off.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), off)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, off.ID); got != "conflict" || !strings.Contains(note, "chưa bật") {
		t.Fatalf("switch off: %s (%s)", got, note)
	}

	featureCache.Lock()
	featureCache.on, featureCache.at = []string{payoutCommandFeature}, time.Now().Add(time.Hour)
	featureCache.Unlock()
	t.Cleanup(func() {
		featureCache.Lock()
		featureCache.at = time.Time{}
		featureCache.Unlock()
	})
	byPlain := aaCommand(t, s, tenant, "payout", key, nil, good)
	byPlain.Actor = plain.User.String()
	bad := mk(payoutRow{Code: "KHONGCO", Period: "PDV Test T11.2026", Gross: "1000", Tax: "0"})
	badOp := aaCommand(t, s, tenant, "payout", payoutKey(tenant, *bad.Payout), nil, bad)
	badOp.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), byPlain, badOp)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, byPlain.ID); got != "conflict" {
		t.Fatalf("member without payments.manage: %s (%s)", got, note)
	}
	if got, note := aaResult(t, s, badOp.ID); got != "conflict" || !strings.Contains(note, "không nạp") {
		t.Fatalf("a bad row: %s (%s)", got, note)
	}
	if cnt, _ := credited(); cnt != 0 {
		t.Fatalf("nothing may be credited yet: %d", cnt)
	}

	run := aaCommand(t, s, tenant, "payout", key, nil, good)
	run.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), run)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, run.ID); got != "applied" {
		t.Fatalf("payout: %s (%s)", got, note)
	}
	if cnt, total := credited(); cnt != 1 || total != 1050000 {
		t.Fatalf("credited %d / %d, want 1 / 1050000 (the whole Hoa hồng; thuế is kept back at withdrawal)", cnt, total)
	}
	// The same batch again (a retry): nothing more.
	again := aaCommand(t, s, tenant, "payout", key, nil, good)
	again.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), again)); err != nil {
		t.Fatal(err)
	}
	if cnt, total := credited(); cnt != 1 || total != 1050000 {
		t.Fatalf("second run credited %d / %d", cnt, total)
	}
}

// Duyệt rút tiền từ Admin (owner, 2026-12-19): HUB runs its own markWithdrawalPaid / rejectWithdrawal for the actor —
// a refusal needs its reason, a member without payments.manage is refused, a request already settled keeps HUB's
// answer, nothing twice; behind its own release item.
func TestAdminApplyWithdrawal(t *testing.T) {
	s, _, _ := bootSignupServer(t)
	ctx := context.Background()
	tenant, slug := aaTenant(t, s)
	s.ensureWallet(ctx)
	admin, _ := aaMember(t, s, tenant, slug, "Admin", "admin")
	plain, _ := aaMember(t, s, tenant, slug, "Plain", "publisher")
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	email := "wd-" + uuid.NewString()[:8] + "@example.test"
	id, err := s.CreateMember(ctx, MemberInput{Tenant: slug, Name: "Chi Rút", Email: email, Phone: "0912345678", Role: "publisher", Code: fmt.Sprintf("RD96%06d", n.Int64()+100000)})
	if err != nil {
		t.Fatal(err)
	}
	pub := uuid.MustParse(id)
	mk := func() uuid.UUID {
		var wid uuid.UUID
		if err := s.pool.QueryRow(ctx, `INSERT INTO withdrawals (tenant_id, publisher_id, amount, status, bank_name, bank_account_number, bank_account_name) VALUES ($1,$2,100000,'pending','TCB','1900','CHI RUT') RETURNING id`, tenant, pub).Scan(&wid); err != nil {
			t.Fatal(err)
		}
		return wid
	}
	paidID, rejID := mk(), mk()
	t.Cleanup(func() {
		_, _ = s.pool.Exec(ctx, `DELETE FROM withdrawals WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM wallet_credits WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM member_profiles WHERE publisher_id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id = $1`, pub)
		_, _ = s.pool.Exec(ctx, `DELETE FROM audit_logs WHERE actor_user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE user_id IN (SELECT id FROM users WHERE email = $1)`, email)
		_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE email = $1`, email)
	})
	status := func(id uuid.UUID) (st string) {
		_ = s.pool.QueryRow(ctx, `SELECT status FROM withdrawals WHERE id = $1`, id).Scan(&st)
		return
	}
	cmd := func(st, note string) adminCommand {
		return adminCommand{Action: "withdrawal", Withdrawal: &withdrawalCommand{Status: st, Note: note}}
	}

	off := aaCommand(t, s, tenant, "withdrawal", paidID, nil, cmd("paid", ""))
	off.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), off)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, off.ID); got != "conflict" || !strings.Contains(note, "chưa bật") || status(paidID) != "pending" {
		t.Fatalf("switch off: %s (%s) status %s", got, note, status(paidID))
	}

	featureCache.Lock()
	featureCache.on, featureCache.at = []string{withdrawalCommandFeature}, time.Now().Add(time.Hour)
	featureCache.Unlock()
	t.Cleanup(func() {
		featureCache.Lock()
		featureCache.at = time.Time{}
		featureCache.Unlock()
	})
	byPlain := aaCommand(t, s, tenant, "withdrawal", paidID, nil, cmd("paid", ""))
	byPlain.Actor = plain.User.String()
	noReason := aaCommand(t, s, tenant, "withdrawal", rejID, nil, cmd("rejected", ""))
	noReason.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), byPlain, noReason)); err != nil {
		t.Fatal(err)
	}
	if got, _ := aaResult(t, s, byPlain.ID); got != "conflict" || status(paidID) != "pending" {
		t.Fatalf("member without payments.manage: %s, status %s", got, status(paidID))
	}
	if got, _ := aaResult(t, s, noReason.ID); got != "conflict" || status(rejID) != "pending" {
		t.Fatalf("refusal without reason: %s, status %s", got, status(rejID))
	}

	pay := aaCommand(t, s, tenant, "withdrawal", paidID, nil, cmd("paid", ""))
	pay.Actor = admin.User.String()
	rej := aaCommand(t, s, tenant, "withdrawal", rejID, nil, cmd("rejected", "Sai số tài khoản"))
	rej.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), pay, rej)); err != nil {
		t.Fatal(err)
	}
	if got, note := aaResult(t, s, pay.ID); got != "applied" || status(paidID) != "paid" {
		t.Fatalf("paid: %s (%s) status %s", got, note, status(paidID))
	}
	if got, note := aaResult(t, s, rej.ID); got != "applied" || status(rejID) != "rejected" {
		t.Fatalf("rejected: %s (%s) status %s", got, note, status(rejID))
	}
	// HUB already settled it: HUB's answer stays.
	again := aaCommand(t, s, tenant, "withdrawal", paidID, nil, cmd("rejected", "Nhầm"))
	again.Actor = admin.User.String()
	if _, err := s.AdminApply(ctx, aaBundle(t, time.Now(), again)); err != nil {
		t.Fatal(err)
	}
	if got, _ := aaResult(t, s, again.ID); got != "conflict" || status(paidID) != "paid" {
		t.Fatalf("settled already: %s, status %s", got, status(paidID))
	}
}
