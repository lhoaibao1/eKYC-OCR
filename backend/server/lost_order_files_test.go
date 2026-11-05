package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Proof images on a lost-order ticket: the person who filed it adds them and sees them; another member does not.
func TestLostOrderFiles(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	s.ensureLostOrderFiles(ctx)
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var roleID string
	if err := s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = 'publisher'`, tenant.String()).Scan(&roleID); err != nil {
		t.Fatal(err)
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	tag := hex.EncodeToString(b[:])
	type person struct{ member, user, pub uuid.UUID }
	mk := func(name string) person {
		email := name + "-" + tag + "@example.test"
		var p person
		if err := s.pool.QueryRow(ctx, `INSERT INTO publishers (tenant_id, name, email, status) VALUES ($1,$2,$3,'approved') RETURNING id`, tenant, name, email).Scan(&p.pub); err != nil {
			t.Fatal(err)
		}
		if _, err := s.createPublisherAccount(ctx, tenant, name, email, "password-123", uuid.MustParse(roleID), "", memberProfile{}); err != nil {
			t.Fatal(err)
		}
		if err := s.pool.QueryRow(ctx, `SELECT tu.id, u.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE u.email = $1`, email).Scan(&p.member, &p.user); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = s.pool.Exec(ctx, `DELETE FROM publishers WHERE id=$1`, p.pub)
			_, _ = s.pool.Exec(ctx, `DELETE FROM tenant_users WHERE id=$1`, p.member)
			_, _ = s.pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, p.user)
		})
		return p
	}
	filer, stranger := mk("filer"), mk("stranger")
	var ticket uuid.UUID
	if err := s.pool.QueryRow(ctx, `INSERT INTO lost_order_tickets (tenant_id, code, order_code, customer_phone, campaign_name, occurred_at, sale_amount, description, status, status_label, history, created_by_member)
VALUES ($1,$2,'AT1','','Camp '||$2,'',0,'','received','3RD tiếp nhận','[]'::jsonb,$3) RETURNING id`, tenant, "MDH-"+tag, filer.member).Scan(&ticket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = s.pool.Exec(ctx, `DELETE FROM lost_order_tickets WHERE id=$1`, ticket) })

	as := func(p person, req *http.Request, params map[string]string) *http.Request {
		rc := chi.NewRouteContext()
		for k, v := range params {
			rc.URLParams.Add(k, v)
		}
		c := context.WithValue(platformhttp.WithTenant(platformhttp.WithUser(ctx, p.user), tenant, p.member), chi.RouteCtxKey, rc)
		return req.WithContext(c)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)
	upload := func(p person, data []byte) int {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "proof.png")
		_, _ = fw.Write(data)
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		s.uploadLostOrderFiles(rec, as(p, req, map[string]string{"id": ticket.String()}))
		return rec.Code
	}
	// The test unit's plan has no "leads" module; "Xử lý báo mất đơn" lets both reach the ticket rules under test.
	for _, p := range []person{filer, stranger} {
		if err := s.lite.ReplaceOverrides(ctx, p.member, map[string]string{"lost_orders.manage": "allow"}); err != nil {
			t.Fatal(err)
		}
	}
	if code := upload(filer, []byte("not an image at all")); code != http.StatusBadRequest {
		t.Fatalf("non-image: %d, want 400", code)
	}
	if code := upload(stranger, pngBuf.Bytes()); code != http.StatusNotFound {
		t.Fatalf("another member's upload: %d, want 404", code)
	}
	if code := upload(filer, pngBuf.Bytes()); code != http.StatusCreated {
		t.Fatalf("filer upload: %d", code)
	}

	rec := httptest.NewRecorder()
	s.listLostOrders(rec, as(filer, httptest.NewRequest(http.MethodGet, "/", nil), nil))
	var list struct {
		Data []struct {
			ID    string   `json:"id"`
			Files []string `json:"files"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	var file string
	for _, row := range list.Data {
		if row.ID == ticket.String() && len(row.Files) == 1 {
			file = row.Files[0]
		}
	}
	if file == "" {
		t.Fatalf("ticket files not listed: %s", rec.Body.String())
	}
	get := func(p person) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.getLostOrderFile(rec, as(p, httptest.NewRequest(http.MethodGet, "/", nil), map[string]string{"id": ticket.String(), "file": file}))
		return rec
	}
	if r := get(filer); r.Code != 200 || !bytes.Equal(r.Body.Bytes(), pngBuf.Bytes()) || r.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("filer view: %d %s", r.Code, r.Header().Get("Content-Type"))
	}
	if r := get(stranger); r.Code != http.StatusNotFound {
		t.Fatalf("stranger view: %d, want 404", r.Code)
	}

	// Who filed it and who moved it, when (owner, 2026-11-05: "báo mất đơn đéo biết của ai luôn").
	adv := httptest.NewRequest(http.MethodPut, "/", bytes.NewBufferString(`{"status":"adv_confirmed","note":"đúng đơn"}`))
	rec = httptest.NewRecorder()
	s.advanceLostOrder(rec, as(filer, adv, map[string]string{"id": ticket.String()}))
	if rec.Code != http.StatusOK {
		t.Fatalf("advance: %d %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.listLostOrders(rec, as(filer, httptest.NewRequest(http.MethodGet, "/", nil), nil))
	var detail struct {
		Data []struct {
			ID       string `json:"id"`
			Reporter string `json:"reporter_name"`
			History  []struct {
				Status, By, Note, At string
			} `json:"history"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &detail)
	found := false
	for _, row := range detail.Data {
		if row.ID != ticket.String() {
			continue
		}
		found = true
		if row.Reporter != "filer" {
			t.Fatalf("reporter_name = %q, want filer", row.Reporter)
		}
		last := row.History[len(row.History)-1]
		if last.Status != "adv_confirmed" || last.By != "filer" || last.Note != "đúng đơn" || last.At == "" {
			t.Fatalf("last step = %+v", last)
		}
	}
	if !found {
		t.Fatalf("ticket not listed: %s", rec.Body.String())
	}
}
