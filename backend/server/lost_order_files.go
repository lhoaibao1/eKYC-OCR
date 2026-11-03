package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Ảnh chứng minh cho phiếu báo mất đơn (owner, 2026-10-08: "báo mất đơn mà sao lại không có hình ảnh chứng minh
// đơn hàng"): screenshots of the partner's order / the customer's app go with the ticket. Stored encrypted like the
// identity photos, readable only by people who can see the ticket.

const (
	lostFileMaxBytes = 8 << 20
	lostFileMax      = 8
)

func (s *Server) lostDir() string { return filepath.Join(filepath.Dir(s.brandDir()), "lost-orders") }

func (s *Server) ensureLostOrderFiles(ctx context.Context) {
	if _, err := s.pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS lost_order_files (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL,
  ticket_id uuid NOT NULL REFERENCES lost_order_tickets(id) ON DELETE CASCADE,
  stored text NOT NULL,
  mime text NOT NULL,
  size int NOT NULL,
  uploaded_by uuid,
  created_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		slog.Warn("lost order files", "err", err.Error())
	}
	_, _ = s.pool.Exec(ctx, `CREATE INDEX IF NOT EXISTS lost_order_files_ticket_idx ON lost_order_files (ticket_id)`)
}

// lostTicketFor: the ticket in {id} if this person can see it (same rule as the list), with who filed it.
func (s *Server) lostTicketFor(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	if !s.can(r, "lost_orders.manage") && !s.allow(w, r, "leads", "leads.read") {
		return uuid.Nil, uuid.Nil, false
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return uuid.Nil, uuid.Nil, false
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	scope := s.dataScope(r)
	members := make([]uuid.UUID, 0, len(scope.Members))
	for m := range scope.Members {
		members = append(members, m)
	}
	var owner *uuid.UUID
	err = s.pool.QueryRow(ctx, `SELECT created_by_member FROM lost_order_tickets WHERE tenant_id=$1 AND id=$2
AND ($3 OR created_by_member = ANY($4) OR lower(trim(campaign_name)) = ANY($5))`, tenant, id, scope.All, members, s.scopeCampaignNames(ctx, tenant, scope)).Scan(&owner)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy phiếu")
		return uuid.Nil, uuid.Nil, false
	}
	by := uuid.Nil
	if owner != nil {
		by = *owner
	}
	return id, by, true
}

// POST /lost-orders/{id}/files (multipart "file", one or more) — the person who filed the ticket, or an admin.
func (s *Server) uploadLostOrderFiles(w http.ResponseWriter, r *http.Request) {
	id, owner, ok := s.lostTicketFor(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	me, _ := platformhttp.TenantUserID(ctx)
	if owner != me && !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ người gửi phiếu hoặc admin được thêm ảnh")
		return
	}
	if err := r.ParseMultipartForm(lostFileMax * lostFileMaxBytes); err != nil {
		badRequest(w, r, "ảnh quá lớn hoặc không đọc được")
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) == 0 {
		badRequest(w, r, "chưa chọn ảnh")
		return
	}
	tenant := s.tenantOf(r)
	var have int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM lost_order_files WHERE ticket_id = $1`, id).Scan(&have)
	if have+len(files) > lostFileMax {
		badRequest(w, r, "mỗi phiếu tối đa 8 ảnh")
		return
	}
	aead, err := s.kycAEAD()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := os.MkdirAll(s.lostDir(), 0o700); err != nil {
		writeInternal(w, r, err)
		return
	}
	saved := 0
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			badRequest(w, r, "không đọc được ảnh "+fh.Filename)
			return
		}
		buf, err := io.ReadAll(io.LimitReader(f, lostFileMaxBytes+1))
		f.Close()
		if err != nil || len(buf) == 0 || len(buf) > lostFileMaxBytes {
			badRequest(w, r, "mỗi ảnh tối đa 8 MB: "+fh.Filename)
			return
		}
		mime := http.DetectContentType(buf)
		if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" && mime != "image/gif" {
			badRequest(w, r, "chỉ nhận ảnh JPG, PNG, WEBP: "+fh.Filename)
			return
		}
		nonce := make([]byte, aead.NonceSize())
		var raw [16]byte
		if _, err := rand.Read(nonce); err != nil {
			writeInternal(w, r, err)
			return
		}
		if _, err := rand.Read(raw[:]); err != nil {
			writeInternal(w, r, err)
			return
		}
		name := hex.EncodeToString(raw[:]) + ".enc"
		if err := s.putFile(ctx, areaLost, name, aead.Seal(nonce, nonce, buf, []byte(name)), 0o600); err != nil {
			writeInternal(w, r, err)
			return
		}
		if _, err := s.pool.Exec(ctx, `INSERT INTO lost_order_files (tenant_id, ticket_id, stored, mime, size, uploaded_by) VALUES ($1,$2,$3,$4,$5,$6)`,
			tenant, id, name, mime, len(buf), pgUUID(me)); err != nil {
			s.deleteFile(ctx, areaLost, name)
			writeInternal(w, r, err)
			return
		}
		saved++
	}
	_, _ = s.pool.Exec(ctx, `UPDATE lost_order_tickets SET updated_at = now() WHERE id = $1`, id)
	platformhttp.WriteData(w, http.StatusCreated, map[string]int{"saved": saved})
}

// GET /lost-orders/{id}/files/{file} — one proof image, for people who can see the ticket.
func (s *Server) getLostOrderFile(w http.ResponseWriter, r *http.Request) {
	id, _, ok := s.lostTicketFor(w, r)
	if !ok {
		return
	}
	fid, err := uuid.Parse(chi.URLParam(r, "file"))
	if err != nil {
		badRequest(w, r, "invalid file")
		return
	}
	var stored, mime string
	if err := s.pool.QueryRow(r.Context(), `SELECT stored, mime FROM lost_order_files WHERE id = $1 AND ticket_id = $2`, fid, id).Scan(&stored, &mime); err != nil || strings.ContainsAny(stored, `/\`) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy ảnh")
		return
	}
	sealed, _, err := s.getFile(r.Context(), areaLost, stored)
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "không thấy ảnh")
		return
	}
	aead, err := s.kycAEAD()
	if err != nil || len(sealed) < aead.NonceSize() {
		writeInternal(w, r, errors.New("ảnh hỏng"))
		return
	}
	plain, err := aead.Open(nil, sealed[:aead.NonceSize()], sealed[aead.NonceSize():], []byte(stored))
	if err != nil {
		writeInternal(w, r, errors.New("ảnh hỏng"))
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, strings.NewReader(string(plain)))
}

// lostTicketFiles: file ids per ticket, for the list.
func (s *Server) lostTicketFiles(ctx context.Context, tickets []uuid.UUID) map[uuid.UUID][]uuid.UUID {
	out := map[uuid.UUID][]uuid.UUID{}
	if len(tickets) == 0 {
		return out
	}
	rows, err := s.pool.Query(ctx, `SELECT ticket_id, id FROM lost_order_files WHERE ticket_id = ANY($1) ORDER BY created_at`, tickets)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var t, f uuid.UUID
		if rows.Scan(&t, &f) == nil {
			out[t] = append(out[t], f)
		}
	}
	return out
}
