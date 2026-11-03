package server

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Nền trang đăng nhập Đối soát (owner, 2026-10-31: "Áp dụng luôn 2 mẫu t có thể thay đổi trong cài đặt"): the two
// Superdesign backgrounds — "night" (navy, bar chart + trend line) and "light" (navy diagonal band over a ledger) —
// and "classic", the first Power BI style sign-in, which is the default ("thêm 1 cái mặc định nữa").
// One choice for the whole unit, read before sign-in, so it is a SQLite setting on uuid.Nil.

const doisoatLookKey = "doisoat_look"

type doisoatLook struct {
	Login string `json:"login"`
}

func (s *Server) loadDoisoatLook(r *http.Request) doisoatLook {
	look := doisoatLook{Login: "classic"}
	if raw, err := s.lite.TenantSetting(r.Context(), uuid.Nil, doisoatLookKey); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &look)
	}
	if look.Login != "light" && look.Login != "night" {
		look.Login = "classic"
	}
	return look
}

// GET /api/v1/doisoat/look — public: the sign-in page needs it.
func (s *Server) getDoisoatLook(w http.ResponseWriter, r *http.Request) {
	platformhttp.WriteData(w, http.StatusOK, s.loadDoisoatLook(r))
}

// PUT /api/v1/tenant/doisoat/look {login: "classic"|"night"|"light"}
func (s *Server) putDoisoatLook(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") || !s.dataScope(r).All {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "chỉ admin đổi giao diện")
		return
	}
	var body doisoatLook
	if err := platformhttp.Decode(r, &body); err != nil || (body.Login != "night" && body.Login != "light" && body.Login != "classic") {
		badRequest(w, r, "chọn nền Mặc định, Đêm hoặc Sáng")
		return
	}
	raw, _ := json.Marshal(body)
	if err := s.lite.SaveTenantSetting(r.Context(), uuid.Nil, doisoatLookKey, string(raw)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, body)
}
