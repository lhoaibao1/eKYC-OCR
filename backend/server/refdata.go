package server

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"

	"github.com/go-chi/chi/v5"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Reference lists for forms: banks (VietQR list), provinces and wards (the two-level map in force since
// 1 July 2025: 34 provinces, 3,321 wards/communes) and ID-card issuing authorities. Embedded so forms never
// depend on a third-party service being up. Snapshot taken 2026-09-29.

//go:embed refdata/banks.json
var banksJSON []byte

//go:embed refdata/provinces.json
var provincesJSON []byte

type refWard struct {
	Code int    `json:"code"`
	Name string `json:"name"`
}

type refProvince struct {
	Code  int       `json:"code"`
	Name  string    `json:"name"`
	Wards []refWard `json:"wards,omitempty"`
}

var (
	refOnce      sync.Once
	refProvinces []refProvince
	refWards     map[int][]refWard
	refIssuers   []string
)

func loadRefData() {
	refOnce.Do(func() {
		_ = json.Unmarshal(provincesJSON, &refProvinces)
		refWards = map[int][]refWard{}
		for i := range refProvinces {
			refWards[refProvinces[i].Code] = refProvinces[i].Wards
			refProvinces[i].Wards = nil
		}
		refIssuers = []string{
			"Bộ Công an",
			"Cục Cảnh sát quản lý hành chính về trật tự xã hội",
			"Cục Cảnh sát đăng ký quản lý cư trú và dữ liệu quốc gia về dân cư",
		}
		for _, p := range refProvinces { // old ID cards were issued by the provincial police
			refIssuers = append(refIssuers, "Công an "+p.Name)
		}
	})
}

func cacheLong(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "public, max-age=86400")
}

func (s *Server) refBanks(w http.ResponseWriter, r *http.Request) {
	cacheLong(w)
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"data":`))
	_, _ = w.Write(banksJSON)
	_, _ = w.Write([]byte(`}`))
}

func (s *Server) refProvincesList(w http.ResponseWriter, r *http.Request) {
	loadRefData()
	cacheLong(w)
	platformhttp.WriteData(w, http.StatusOK, refProvinces)
}

func (s *Server) refWardsList(w http.ResponseWriter, r *http.Request) {
	loadRefData()
	code, err := strconv.Atoi(chi.URLParam(r, "code"))
	wards, ok := refWards[code]
	if err != nil || !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "province not found")
		return
	}
	cacheLong(w)
	platformhttp.WriteData(w, http.StatusOK, wards)
}

func (s *Server) refIDIssuers(w http.ResponseWriter, r *http.Request) {
	loadRefData()
	cacheLong(w)
	platformhttp.WriteData(w, http.StatusOK, refIssuers)
}
