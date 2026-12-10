package server

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// eKYC with the chip ID card (CCCD) and a portrait (owner, 2026-09-29). Right after signing up a person must
// photograph both sides of the card and their face before anything else; the card's QR carries the holder's data:
//
//	<CCCD 12 số>|<CMND cũ>|<Họ tên>|<ngày sinh ddmmyyyy>|<giới tính>|<địa chỉ thường trú>|<ngày cấp ddmmyyyy>
//
// The browser reads that QR; the server parses the QR text itself (typed fields are only a fallback for cards
// without a readable QR). The data goes into the person's profile and member record at once and they can use the
// app, with the status "pending" (Chờ phê duyệt định danh) until an Admin or Sale Admin checks the photos against
// it and approves. Approval would lead to signing the contract; there is no contract step yet, so it goes straight
// to "approved" (Phê duyệt tài khoản thành công) and the member record is approved. A rejection says why and the
// person sends new photos.
//
// The photos are encrypted at rest (AES-256-GCM, key in data/kyc/key, never in the database) and are only
// decrypted for the person and the unit-wide admins. They are never put on the public CDN.

const kycMaxBytes = 6 << 20

var cccdOnly = regexp.MustCompile(`^[0-9]{12}$`)

// The card's two sides and the live portrait facing the camera. The liveness challenge adds one photo per step
// (step_0, step_1, …), taken at the moment the person did what that step asked.
var kycSides = []string{"front", "back", "portrait"}

// livenessStep is one action of the random challenge and the photo taken when it was done.
type livenessStep struct {
	Action string `json:"action"`
	AtMS   int64  `json:"at_ms"` // since the challenge started
	Photo  bool   `json:"photo"` // a photo was kept for this step (turns left / right)
	file   string
}

type kycRecord struct {
	UserID      string         `json:"user_id"`
	Status      string         `json:"status"` // none | requested | pending | approved | rejected
	IDNumber    string         `json:"id_number"`
	OldIDNumber string         `json:"old_id_number"`
	FullName    string         `json:"full_name"`
	DateOfBirth string         `json:"date_of_birth"`
	Gender      string         `json:"gender"`
	Address     string         `json:"address"`
	IssueDate   string         `json:"issue_date"`
	IssuePlace  string         `json:"issue_place"`
	FromQR      bool           `json:"from_qr"`
	Note        string         `json:"note"`
	SubmittedAt int64          `json:"submitted_at"`
	ReviewedAt  int64          `json:"reviewed_at"`
	Liveness    []livenessStep `json:"liveness"`
	Device      string         `json:"device"`
	IP          string         `json:"ip"`
	files       map[string]string
}

func (l *liteDB) ensureKYC(ctx context.Context) error {
	_, err := l.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS kyc_request (
  user_id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  status TEXT NOT NULL,
  id_number TEXT NOT NULL,
  old_id_number TEXT NOT NULL DEFAULT '',
  full_name TEXT NOT NULL,
  date_of_birth TEXT NOT NULL DEFAULT '',
  gender TEXT NOT NULL DEFAULT '',
  address TEXT NOT NULL DEFAULT '',
  issue_date TEXT NOT NULL DEFAULT '',
  from_qr INTEGER NOT NULL DEFAULT 0,
  front_file TEXT NOT NULL,
  back_file TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  submitted_at INTEGER NOT NULL,
  reviewed_by TEXT NOT NULL DEFAULT '',
  reviewed_at INTEGER NOT NULL DEFAULT 0
);`)
	if err != nil {
		return err
	}
	var n int
	for _, col := range []string{"portrait_file", "portrait_left_file", "portrait_right_file", "liveness", "device", "ip", "issue_place"} {
		if err := l.db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('kyc_request') WHERE name = ?`, col).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			def := "''"
			if col == "liveness" {
				def = "'[]'"
			}
			if _, err := l.db.ExecContext(ctx, `ALTER TABLE kyc_request ADD COLUMN `+col+` TEXT NOT NULL DEFAULT `+def); err != nil {
				return err
			}
		}
	}
	return nil
}

const kycColumns = `user_id, status, id_number, old_id_number, full_name, date_of_birth, gender, address, issue_date, from_qr, note, submitted_at, reviewed_at, front_file, back_file, portrait_file, portrait_left_file, portrait_right_file, liveness, device, ip, issue_place`

func scanKYC(row interface{ Scan(...any) error }) (kycRecord, error) {
	var k kycRecord
	var fromQR int
	var front, back, portrait, left, right, live string
	err := row.Scan(&k.UserID, &k.Status, &k.IDNumber, &k.OldIDNumber, &k.FullName, &k.DateOfBirth, &k.Gender, &k.Address, &k.IssueDate, &fromQR, &k.Note, &k.SubmittedAt, &k.ReviewedAt, &front, &back, &portrait, &left, &right, &live, &k.Device, &k.IP, &k.IssuePlace)
	k.FromQR = fromQR == 1
	k.files = map[string]string{"front": front, "back": back, "portrait": portrait, "portrait_left": left, "portrait_right": right}
	var steps []struct {
		Action string `json:"action"`
		AtMS   int64  `json:"at_ms"`
		File   string `json:"file"`
	}
	_ = json.Unmarshal([]byte(live), &steps)
	k.Liveness = []livenessStep{}
	for i, st := range steps {
		k.Liveness = append(k.Liveness, livenessStep{Action: st.Action, AtMS: st.AtMS, Photo: st.File != "", file: st.File})
		if st.File != "" {
			k.files[fmt.Sprintf("step_%d", i)] = st.File
		}
	}
	return k, err
}

func (l *liteDB) KYC(ctx context.Context, user uuid.UUID) (kycRecord, bool, error) {
	if err := l.ensureKYC(ctx); err != nil {
		return kycRecord{}, false, err
	}
	k, err := scanKYC(l.db.QueryRowContext(ctx, `SELECT `+kycColumns+` FROM kyc_request WHERE user_id = ?`, user.String()))
	if errors.Is(err, sql.ErrNoRows) {
		return kycRecord{Status: "none"}, false, nil
	}
	return k, err == nil, err
}

// KYCStatuses maps user → status for a unit.
func (l *liteDB) KYCStatuses(ctx context.Context, tenant uuid.UUID) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	if l.ensureKYC(ctx) != nil {
		return out
	}
	rows, err := l.db.QueryContext(ctx, `SELECT user_id, status FROM kyc_request WHERE tenant_id = ?`, tenant.String())
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, status string
		if rows.Scan(&id, &status) == nil {
			if u, err := uuid.Parse(id); err == nil {
				out[u] = status
			}
		}
	}
	return out
}

// parseCCCDQR reads the text of the QR on a chip ID card.
func parseCCCDQR(raw string) (kycRecord, bool) {
	parts := strings.Split(strings.TrimSpace(raw), "|")
	if len(parts) < 7 || !cccdOnly.MatchString(strings.TrimSpace(parts[0])) {
		return kycRecord{}, false
	}
	date := func(s string) string { // ddmmyyyy → yyyy-mm-dd
		s = strings.TrimSpace(s)
		if len(s) != 8 {
			return ""
		}
		if _, err := time.Parse("02012006", s); err != nil {
			return ""
		}
		return s[4:] + "-" + s[2:4] + "-" + s[:2]
	}
	k := kycRecord{
		IDNumber: strings.TrimSpace(parts[0]), OldIDNumber: strings.TrimSpace(parts[1]), FullName: strings.TrimSpace(parts[2]),
		DateOfBirth: date(parts[3]), Gender: strings.TrimSpace(parts[4]), Address: strings.TrimSpace(parts[5]), IssueDate: date(parts[6]), FromQR: true,
	}
	if k.FullName == "" || k.DateOfBirth == "" {
		return kycRecord{}, false
	}
	return k, true
}

func (s *Server) kycDir() string { return filepath.Join(filepath.Dir(s.brandDir()), "kyc") }

var kycKeys sync.Map // dir → cipher.AEAD

// kycAEAD loads the photo key, creating it the first time.
func (s *Server) kycAEAD() (cipher.AEAD, error) {
	dir := s.kycDir()
	if v, ok := kycKeys.Load(dir); ok {
		return v.(cipher.AEAD), nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "key")
	key, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, err = f.Write(key)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
		}
		if errors.Is(err, os.ErrExist) { // another request wrote it first
			key, err = os.ReadFile(path)
		}
		if err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("kyc key is damaged")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	kycKeys.Store(dir, aead)
	return aead, nil
}

// saveKYCImage checks one photo and stores it encrypted (nonce ‖ ciphertext) under a random name.
func (s *Server) saveKYCImage(r *http.Request, field string) (string, error) {
	file, _, err := r.FormFile(field)
	if err != nil {
		return "", errors.New("both sides of the card, the portrait and every step of the face check are required")
	}
	defer file.Close()
	buf, err := io.ReadAll(io.LimitReader(file, kycMaxBytes+1))
	if err != nil || len(buf) == 0 || len(buf) > kycMaxBytes {
		return "", errors.New("each photo must be 6 MB or smaller")
	}
	ext := sniffImage(buf)
	if ext != "jpg" && ext != "png" {
		return "", errors.New("photos must be jpeg or png")
	}
	aead, err := s.kycAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	var raw [16]byte
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	name := hex.EncodeToString(raw[:]) + ".enc"
	sealed := aead.Seal(nonce, nonce, buf, []byte(name))
	// The key is cached per directory name; make sure the directory itself is still there.
	if err := os.MkdirAll(s.kycDir(), 0o700); err != nil {
		return "", err
	}
	return name, s.putFile(r.Context(), areaKYC, name, sealed, 0o600)
}

func (s *Server) openKYCImage(name string) ([]byte, error) {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return nil, os.ErrNotExist
	}
	sealed, _, err := s.getFile(context.Background(), areaKYC, name)
	if err != nil {
		return nil, err
	}
	aead, err := s.kycAEAD()
	if err != nil {
		return nil, err
	}
	if len(sealed) < aead.NonceSize() {
		return nil, errors.New("photo is damaged")
	}
	return aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], []byte(name))
}

// kycRequired: people outside the unit-wide roles must send their identity before using the app, again after a
// rejection, and whenever an Admin or Sale Admin asks for it (anyone, then).
func (s *Server) kycRequired(r *http.Request) bool {
	uid, ok := platformhttp.UserID(r.Context())
	if !ok {
		return false
	}
	if tenant, ok := platformhttp.TenantID(r.Context()); ok && !s.ekycEnabled(r.Context(), tenant) {
		return false
	}
	if s.lite.kycExempt(r.Context(), uid) {
		return false
	}
	k, _, err := s.lite.KYC(r.Context(), uid)
	if err == nil && k.Status == "requested" {
		return true
	}
	if s.dataScope(r).All {
		return false
	}
	return err == nil && (k.Status == "none" || k.Status == "rejected" || k.Status == "requested")
}

// ---- the person ----

func (s *Server) getOwnKYC(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	k, _, err := s.lite.KYC(r.Context(), uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	phone, step := s.lite.phoneState(r.Context(), uid.String())
	platformhttp.WriteData(w, http.StatusOK, struct {
		kycRecord
		PhoneActive bool   `json:"phone_active"`
		PhoneStep   string `json:"phone_step"`
	}{k, phone, step})
}

func (s *Server) submitKYC(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid, _ := platformhttp.UserID(ctx)
	tenant, _ := platformhttp.TenantID(ctx)
	current, found, err := s.lite.KYC(ctx, uid)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if found && current.Status == "approved" { // a new eKYC needs an Admin's request
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "identity is already approved")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, int64(len(kycSides))*kycMaxBytes+64<<10)
	if err := r.ParseMultipartForm(int64(len(kycSides)) * kycMaxBytes); err != nil {
		badRequest(w, r, "each photo must be 6 MB or smaller")
		return
	}
	// Face photos and card images are sensitive data: the eKYC site asks with an unticked box (consent.go).
	if s.needConsent(ctx, uid, consentBiometric) {
		if r.FormValue("consent") != "1" {
			badRequest(w, r, "Vui lòng đánh dấu đồng ý cho xử lý ảnh giấy tờ và dữ liệu sinh trắc học (dữ liệu cá nhân nhạy cảm) trước khi gửi")
			return
		}
		if err := s.recordConsent(r, uid, consentBiometric, "ekyc"); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	k, fromQR := parseCCCDQR(r.FormValue("qr"))
	if !fromQR { // read from the card photos (OCR) and checked by the person; the admin checks it against the photos
		k = kycRecord{
			IDNumber: strings.TrimSpace(r.FormValue("id_number")), FullName: strings.TrimSpace(r.FormValue("full_name")),
			DateOfBirth: strings.TrimSpace(r.FormValue("date_of_birth")), Gender: strings.TrimSpace(r.FormValue("gender")),
			Address: strings.TrimSpace(r.FormValue("address")), IssueDate: strings.TrimSpace(r.FormValue("issue_date")),
		}
		if !cccdOnly.MatchString(k.IDNumber) || k.FullName == "" {
			badRequest(w, r, "id number (12 digits) and full name are required")
			return
		}
		for _, d := range []string{k.DateOfBirth, k.IssueDate} {
			if d != "" {
				if _, err := time.Parse("2006-01-02", d); err != nil {
					badRequest(w, r, "dates must be yyyy-mm-dd")
					return
				}
			}
		}
	}
	// An address from before the 2025 reorganisation becomes today's "street, ward, province".
	if conv, ok := convertAddress(k.Address); ok {
		k.Address = conv.Address
	}
	issuer := strings.TrimSpace(r.FormValue("id_issue_place"))
	if !validIssuer(issuer) {
		issuer = ""
		if k.IssueDate != "" {
			issuer = cccdIssuer(k.IssueDate)
		}
	}
	k.IssuePlace = issuer
	if len(k.FullName) > 120 || len(k.Address) > 300 || len(k.Gender) > 10 {
		badRequest(w, r, "identity data is too long")
		return
	}
	// The liveness challenge: issued by the server moments ago, for this person, used once, every step done
	// in order and at a human pace.
	ch, ok := s.lite.takeChallenge(ctx, uid, r.FormValue("challenge_id"))
	if !ok {
		badRequest(w, r, "the face check expired, please do it again")
		return
	}
	var at []int64
	if err := json.Unmarshal([]byte(r.FormValue("timings")), &at); err != nil || len(at) != len(ch.Steps) {
		badRequest(w, r, "the face check is incomplete")
		return
	}
	for i := range at {
		if at[i] < 300 || (i > 0 && at[i]-at[i-1] < 300) || at[i] > int64(challengeTTL/time.Millisecond) {
			badRequest(w, r, "the face check was not done at a human pace, please do it again")
			return
		}
	}
	files := map[string]string{}
	drop := func() {
		for _, name := range files {
			s.deleteFile(context.Background(), areaKYC, name)
		}
	}
	for _, side := range kycSides {
		name, err := s.saveKYCImage(r, side)
		if err != nil {
			drop()
			badRequest(w, r, err.Error())
			return
		}
		files[side] = name
	}
	steps := make([]map[string]any, 0, len(ch.Steps))
	for i, action := range ch.Steps {
		step := map[string]any{"action": action, "at_ms": at[i], "file": ""}
		if photographed(action) { // only the turns to the left and right are photographed
			field := fmt.Sprintf("step_%d", i)
			name, err := s.saveKYCImage(r, field)
			if err != nil {
				drop()
				badRequest(w, r, err.Error())
				return
			}
			files[field] = name
			step["file"] = name
		}
		steps = append(steps, step)
	}
	live, _ := json.Marshal(steps)
	qr := 0
	if fromQR {
		qr = 1
	}
	_, err = s.lite.db.ExecContext(ctx, `
INSERT INTO kyc_request (user_id, tenant_id, status, id_number, old_id_number, full_name, date_of_birth, gender, address, issue_date, from_qr, front_file, back_file, portrait_file, portrait_left_file, portrait_right_file, liveness, device, ip, issue_place, note, submitted_at, reviewed_by, reviewed_at)
VALUES (?,?,'pending',?,?,?,?,?,?,?,?,?,?,?,'','',?,?,?,?,'',?,'',0)
ON CONFLICT(user_id) DO UPDATE SET tenant_id=excluded.tenant_id, status='pending', id_number=excluded.id_number, old_id_number=excluded.old_id_number,
  full_name=excluded.full_name, date_of_birth=excluded.date_of_birth, gender=excluded.gender, address=excluded.address, issue_date=excluded.issue_date,
  from_qr=excluded.from_qr, front_file=excluded.front_file, back_file=excluded.back_file,  portrait_file=excluded.portrait_file, portrait_left_file='', portrait_right_file='', liveness=excluded.liveness, device=excluded.device, ip=excluded.ip, issue_place=excluded.issue_place, note='', submitted_at=excluded.submitted_at, reviewed_by='', reviewed_at=0`,
		uid.String(), tenant.String(), k.IDNumber, k.OldIDNumber, k.FullName, k.DateOfBirth, k.Gender, k.Address, k.IssueDate, qr, files["front"], files["back"], files["portrait"], string(live), trim(r.UserAgent(), 300), platformhttp.ClientIP(r), k.IssuePlace, time.Now().Unix())
	if err != nil {
		drop()
		writeInternal(w, r, err)
		return
	}
	if found { // the previous photos are replaced
		for _, name := range current.files {
			if name != "" {
				s.deleteFile(context.Background(), areaKYC, name)
			}
		}
	}
	// Fill the identity section of the profile from the card.
	if p, _, err := s.lite.Account(ctx, uid); err == nil {
		p.IDNumber, p.Address = k.IDNumber, k.Address
		if k.DateOfBirth != "" {
			p.DateOfBirth = k.DateOfBirth
		}
		if k.IssueDate != "" {
			p.IDIssueDate = k.IssueDate
		}
		if k.IssuePlace != "" {
			p.IDIssuePlace = k.IssuePlace
		}
		_ = s.lite.SaveAccount(ctx, uid, p)
	}
	s.kycToMember(ctx, tenant, uid, k)
	s.idLog(ctx, tenant, uid, "kyc.submitted", uid, map[string]any{"from_qr": fromQR, "device": deviceOf(r.UserAgent()), "ip": platformhttp.ClientIP(r)}) // identity_log.go
	s.endEKYCSession(r)
	if u, err := s.q.GetUserByID(ctx, uid); err == nil {
		name := u.DisplayName
		if name == "" {
			name = k.FullName
		}
		s.notifyManagers(tenant, "mgr_kyc_submitted", map[string]string{"ten": name, "email": u.Email, "link": s.appBase(r) + "/setting/kyc"})
	}
	out, _, _ := s.lite.KYC(ctx, uid)
	platformhttp.WriteData(w, http.StatusOK, out)
}

// cccdIssuer: chip cards issued from 1 July 2024 name the Ministry of Public Security, earlier ones the police
// department for administrative management of social order.
func cccdIssuer(issued string) string {
	if issued >= "2024-07-01" {
		return "Bộ Công an"
	}
	return "Cục Cảnh sát quản lý hành chính về trật tự xã hội"
}

func (s *Server) ownKYCImage(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	s.writeKYCImage(w, r, uid)
}

func (s *Server) writeKYCImage(w http.ResponseWriter, r *http.Request, uid uuid.UUID) {
	k, found, err := s.lite.KYC(r.Context(), uid)
	if err != nil || !found {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	buf, err := s.openKYCImage(k.files[chi.URLParam(r, "side")])
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(buf))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(buf)
}

// ---- Admin and Sale Admin ----

// kycReviewer: only unit-wide roles that manage members check identities.
func (s *Server) kycReviewer(w http.ResponseWriter, r *http.Request) bool {
	if !s.can(r, "publishers.manage") || !s.dataScope(r).All {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "only Admin and Sale Admin review identities")
		return false
	}
	return true
}

func (s *Server) kycSubject(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	if !s.kycReviewer(w, r) {
		return uuid.Nil, false
	}
	uid, err := uuid.Parse(chi.URLParam(r, "userID"))
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return uuid.Nil, false
	}
	tenant, _ := platformhttp.TenantID(r.Context())
	var n int
	if err := s.pool.QueryRow(r.Context(), `SELECT count(*) FROM tenant_users WHERE tenant_id = $1 AND user_id = $2`, tenant, uid).Scan(&n); err != nil || n == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return uuid.Nil, false
	}
	return uid, true
}

func (s *Server) listKYC(w http.ResponseWriter, r *http.Request) {
	if !s.kycReviewer(w, r) {
		return
	}
	ctx := r.Context()
	tenant, _ := platformhttp.TenantID(ctx)
	if err := s.lite.ensureKYC(ctx); err != nil {
		writeInternal(w, r, err)
		return
	}
	rows, err := s.lite.db.QueryContext(ctx, `SELECT `+kycColumns+` FROM kyc_request WHERE tenant_id = ? ORDER BY CASE status WHEN 'pending' THEN 0 ELSE 1 END, submitted_at DESC LIMIT 1000`, tenant.String())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var list []kycRecord
	for rows.Next() {
		if k, err := scanKYC(rows); err == nil {
			list = append(list, k)
		}
	}
	rows.Close()
	numbers, _ := s.lite.MemberNumbers(ctx, tenant)
	out := make([]map[string]any, 0, len(list))
	for _, k := range list {
		uid, err := uuid.Parse(k.UserID)
		if err != nil {
			continue
		}
		var member uuid.UUID
		var email, name string
		if s.pool.QueryRow(ctx, `SELECT tu.id, u.email, u.display_name FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND tu.user_id = $2`, tenant, uid).Scan(&member, &email, &name) != nil {
			continue
		}
		out = append(out, map[string]any{"kyc": k, "email": email, "display_name": name, "rd_code": numbers[member].RD, "uid_code": numbers[member].UID})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) kycImage(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.kycSubject(w, r)
	if !ok {
		return
	}
	s.writeKYCImage(w, r, uid)
}

func (s *Server) reviewKYC(w http.ResponseWriter, r *http.Request) {
	uid, ok := s.kycSubject(w, r)
	if !ok {
		return
	}
	var body struct {
		Decision string `json:"decision"` // approved | rejected
		Note     string `json:"note"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || (body.Decision != "approved" && body.Decision != "rejected") {
		badRequest(w, r, "decision must be approved or rejected")
		return
	}
	body.Note = strings.TrimSpace(body.Note)
	if body.Decision == "rejected" && body.Note == "" {
		badRequest(w, r, "say why the identity was rejected")
		return
	}
	if len(body.Note) > 500 {
		badRequest(w, r, "note is too long")
		return
	}
	k, err := s.decideKYC(r, uid, body.Decision, body.Note)
	if errors.Is(err, errKYCNotPending) {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "nothing waiting for review")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, k)
}

var errKYCNotPending = errors.New("nothing waiting for review")

// decideKYC records an approve / send back on a pending identity and tells the person; reviewKYC and Admin's
// changes applied on HUB (admin_apply.go) share it. errKYCNotPending when nothing waits for review.
func (s *Server) decideKYC(r *http.Request, uid uuid.UUID, decision, note string) (kycRecord, error) {
	ctx := r.Context()
	actor, _ := platformhttp.UserID(ctx)
	res, err := s.lite.db.ExecContext(ctx, `UPDATE kyc_request SET status = ?, note = ?, reviewed_by = ?, reviewed_at = ? WHERE user_id = ? AND status = 'pending'`,
		decision, note, actor.String(), time.Now().Unix(), uid.String())
	if err != nil {
		return kycRecord{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return kycRecord{}, errKYCNotPending
	}
	// No contract step yet: an approved identity approves the account.
	if decision == "approved" {
		tenant, _ := platformhttp.TenantID(ctx)
		_, _ = s.pool.Exec(ctx, `UPDATE publishers p SET status = 'approved', updated_at = now() FROM users u WHERE u.id = $2 AND p.email = u.email AND p.tenant_id = $1 AND p.status = 'pending'`, tenant, uid)
		// Mời CTV (owner, 2026-11-07): an invited person who already has a disbursed order gets their inviter the MOI-CTV order now,
		// not at the next 5-minute scan.
		s.scanReferralUserSoon(tenant, uid)
	}
	k, _, _ := s.lite.KYC(ctx, uid)
	s.idLog(ctx, uuid.Nil, uuid.Nil, "kyc."+decision, uid, map[string]any{"note": note}) // identity_log.go
	{
		tenant, _ := platformhttp.TenantID(ctx)
		name := ""
		if u, err := s.q.GetUserByID(ctx, uid); err == nil {
			name = u.DisplayName
		}
		key := "kyc_approved"
		if decision == "rejected" {
			key = "kyc_rejected"
		}
		s.notifyUsers(tenant, key, []uuid.UUID{uid}, map[string]string{"ten": name, "ly_do": note, "link": s.appBase(r)})
	}
	return k, nil
}

// kycToMember copies the card onto the person's member record in this unit (name and identity), which is what
// admins see in the member list and what contracts and payouts use.
func (s *Server) kycToMember(ctx context.Context, tenant, uid uuid.UUID, k kycRecord) {
	var publisher uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT p.id FROM publishers p JOIN users u ON u.email = p.email WHERE p.tenant_id = $1 AND u.id = $2`, tenant, uid).Scan(&publisher)
	if err != nil {
		return
	}
	if k.FullName != "" {
		_, _ = s.pool.Exec(ctx, `UPDATE publishers SET name = $1, updated_at = now() WHERE id = $2`, k.FullName, publisher)
	}
	profiles, err := s.memberProfiles(ctx, []uuid.UUID{publisher})
	if err != nil {
		return
	}
	p := profiles[publisher]
	p.IDNumber, p.Address = k.IDNumber, k.Address
	if k.DateOfBirth != "" {
		p.DateOfBirth = k.DateOfBirth
	}
	if k.IssueDate != "" {
		p.IDIssueDate = k.IssueDate
	}
	if k.IssuePlace != "" {
		p.IDIssuePlace = k.IssuePlace
	}
	_ = s.saveMemberProfile(ctx, publisher, p)
}

// validIssuer: one of the issuing authorities on the reference list.
func validIssuer(v string) bool {
	loadRefData()
	for _, x := range refIssuers {
		if x == v {
			return true
		}
	}
	return false
}
