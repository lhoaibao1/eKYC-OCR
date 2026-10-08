package server

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
)

// Avatars (owner, 2026-09-30): everyone starts with the mascot; a person can upload their own photo. The upload is
// cut to a centred square, scaled to 256 px and stored as a JPEG under data/avatars/<user id>.jpg. Nothing is stored
// for people who keep the mascot, so the answer to "does this person have a photo?" is whether the file exists.

const (
	avatarMaxBytes  = 5 << 20
	avatarSide      = 256
	avatarMaxPixels = 40_000_000
)

func (s *Server) avatarDir() string { return filepath.Join(filepath.Dir(s.brandDir()), "avatars") }

func (s *Server) avatarPath(user uuid.UUID) string {
	return filepath.Join(s.avatarDir(), user.String()+".jpg")
}

// avatarURL is the person's own photo (versioned by its age so a new one shows at once), or "" for the mascot.
func (s *Server) avatarURL(user uuid.UUID) string {
	st, err := os.Stat(s.avatarPath(user))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("/api/v1/avatars/%s?v=%d", user, st.ModTime().Unix())
}

// squareAvatar cuts the middle square out of a photo, scales it and flattens it on white (a transparent PNG has no
// backdrop of its own in a round frame).
func squareAvatar(buf []byte) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(buf))
	if err != nil {
		return nil, errors.New("image could not be read")
	}
	if cfg.Width < 16 || cfg.Height < 16 || cfg.Width*cfg.Height > avatarMaxPixels {
		return nil, errors.New("image is too small or too large")
	}
	img, _, err := image.Decode(bytes.NewReader(buf))
	if err != nil {
		return nil, errors.New("image could not be read")
	}
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	sq := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.Draw(sq, sq.Bounds(), img, image.Pt(b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2), draw.Src)
	small := shrinkKeepAlpha(sq, avatarSide)
	out := image.NewRGBA(small.Bounds())
	draw.Draw(out, out.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), small, image.Point{}, draw.Over)
	var enc bytes.Buffer
	if err := jpeg.Encode(&enc, out, &jpeg.Options{Quality: 86}); err != nil {
		return nil, err
	}
	return enc.Bytes(), nil
}

// putOwnAvatar: POST /account/avatar (multipart "file").
func (s *Server) putOwnAvatar(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	if !signupLimiter.allow("avatar:"+uid.String(), 20, 10*time.Minute) {
		tooMany(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, avatarMaxBytes+64<<10)
	if err := r.ParseMultipartForm(avatarMaxBytes); err != nil {
		badRequest(w, r, "the photo must be 5 MB or smaller")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		badRequest(w, r, "choose a photo")
		return
	}
	defer file.Close()
	buf, err := io.ReadAll(io.LimitReader(file, avatarMaxBytes+1))
	if err != nil || len(buf) == 0 || len(buf) > avatarMaxBytes {
		badRequest(w, r, "the photo must be 5 MB or smaller")
		return
	}
	jpg, err := squareAvatar(buf)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	if err := os.MkdirAll(s.avatarDir(), 0o700); err != nil {
		writeInternal(w, r, err)
		return
	}
	tmp := s.avatarPath(uid) + ".tmp"
	if err := os.WriteFile(tmp, jpg, 0o600); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := os.Rename(tmp, s.avatarPath(uid)); err != nil {
		_ = os.Remove(tmp)
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"avatar_url": s.avatarURL(uid)})
}

// deleteOwnAvatar: DELETE /account/avatar — back to the mascot.
func (s *Server) deleteOwnAvatar(w http.ResponseWriter, r *http.Request) {
	uid, _ := platformhttp.UserID(r.Context())
	_ = os.Remove(s.avatarPath(uid))
	platformhttp.WriteData(w, http.StatusOK, map[string]string{"avatar_url": ""})
}

// getAvatar: GET /avatars/{userID} — a signed-in person may see the photo of anyone they share a unit with.
func (s *Server) getAvatar(w http.ResponseWriter, r *http.Request) {
	target, err := uuid.Parse(chi.URLParam(r, "userID"))
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	me, _ := platformhttp.UserID(r.Context())
	if me != target && platformhttp.PlatformRole(r.Context()) == "" {
		var shared bool
		if err := s.pool.QueryRow(r.Context(), `SELECT EXISTS (SELECT 1 FROM tenant_users a JOIN tenant_users b ON a.tenant_id = b.tenant_id WHERE a.user_id = $1 AND b.user_id = $2)`, me, target).Scan(&shared); err != nil || !shared {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
			return
		}
	}
	f, err := os.Open(s.avatarPath(target))
	if err != nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "not found")
		return
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable") // the URL carries the version
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", st.ModTime(), f)
}
