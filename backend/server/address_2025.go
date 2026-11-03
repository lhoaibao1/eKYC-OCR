package server

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Converting an address written before the 2025 reorganisation (ward, district, province — 63 provinces) into
// today's two levels (ward, province — 34 provinces), e.g. the permanent address printed on an older ID card.
// Mapping from the MIT-licensed vietnamadminunits dataset (Tran Ngoc Minh Hieu, v1.0.4), reduced to old
// "province_district_ward" keys → new province and ward codes of refdata/provinces.json. An old ward that was
// split between several new ones maps to the dataset's default; the result says so, for the person to check.

//go:embed refdata/ward_2025.json
var ward2025JSON []byte

var (
	ward2025Once sync.Once
	ward2025     struct {
		P map[string]int    `json:"p"` // old province key → new province code
		W map[string][3]int `json:"w"` // old province_district_ward key → [new province, new ward, split]
	}
)

var nonKey = regexp.MustCompile(`[^a-z0-9]`)
var leadingZero = regexp.MustCompile(`([a-z])0+([0-9])`)

// adminKey folds a place name the way the dataset keys it: no accents, no spaces, lower case, abbreviations
// ("TP.", "Q.", "P."…) spelled out, and "Phường 05" as "phuong5".
func adminKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, ab := range [][2]string{{"tp.", "thành phố "}, {"tp ", "thành phố "}, {"tx.", "thị xã "}, {"tt.", "thị trấn "}, {"q.", "quận "}, {"h.", "huyện "}, {"p.", "phường "}, {"x.", "xã "}, {"t.", "tỉnh "}} {
		if strings.HasPrefix(s, ab[0]) {
			s = ab[1] + strings.TrimPrefix(s, ab[0])
			break
		}
	}
	return leadingZero.ReplaceAllString(nonKey.ReplaceAllString(fold(s), ""), "$1$2")
}

// withTypes gives the key as written and, when it carries no unit type, with each possible one.
func withTypes(k string, types ...string) []string {
	for _, t := range types {
		if strings.HasPrefix(k, t) {
			return []string{k}
		}
	}
	out := []string{k}
	for _, t := range types {
		out = append(out, t+k)
	}
	return out
}

type convertedAddress struct {
	ProvinceCode int    `json:"province_code"`
	Province     string `json:"province"`
	WardCode     int    `json:"ward_code"`
	Ward         string `json:"ward"`
	Street       string `json:"street"`
	Converted    bool   `json:"converted"` // it was an old (three-level) address
	Split        bool   `json:"split"`     // the old ward was split; the ward is the most likely one — check it
	Address      string `json:"address"`   // "street, ward, province" as stored
}

func convertAddress(raw string) (convertedAddress, bool) {
	loadRefData()
	ward2025Once.Do(func() { _ = json.Unmarshal(ward2025JSON, &ward2025) })
	parts := []string{}
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) < 2 {
		return convertedAddress{}, false
	}
	provinceByKey := map[string]refProvince{}
	for _, p := range refProvinces {
		provinceByKey[adminKey(p.Name)] = p
	}
	result := func(pc, wc int, street []string, converted, split bool) convertedAddress {
		out := convertedAddress{ProvinceCode: pc, WardCode: wc, Street: strings.Join(street, ", "), Converted: converted, Split: split}
		for _, p := range refProvinces {
			if p.Code == pc {
				out.Province = p.Name
			}
		}
		for _, w := range refWards[pc] {
			if w.Code == wc {
				out.Ward = w.Name
			}
		}
		out.Address = strings.Join(nonEmpty(out.Street, out.Ward, out.Province), ", ")
		return out
	}
	n := len(parts)
	// Already today's form: "…, ward, province".
	for _, pk := range withTypes(adminKey(parts[n-1]), "thanhpho", "tinh") {
		if p, ok := provinceByKey[pk]; ok {
			for _, wk := range withTypes(adminKey(parts[n-2]), "phuong", "xa", "dackhu") {
				for _, w := range refWards[p.Code] {
					if adminKey(w.Name) == wk {
						return result(p.Code, w.Code, parts[:n-2], false, false), true
					}
				}
			}
		}
	}
	// The old form: "…, ward, district, province".
	if n >= 3 {
		for _, pk := range withTypes(adminKey(parts[n-1]), "thanhpho", "tinh") {
			for _, dk := range withTypes(adminKey(parts[n-2]), "quan", "huyen", "thixa", "thanhpho") {
				for _, wk := range withTypes(adminKey(parts[n-3]), "phuong", "xa", "thitran") {
					if hit, ok := ward2025.W[pk+"_"+dk+"_"+wk]; ok {
						return result(hit[0], hit[1], parts[:n-3], true, hit[2] == 1), true
					}
				}
			}
		}
		// The ward was not recognised: at least the province.
		for _, pk := range withTypes(adminKey(parts[n-1]), "thanhpho", "tinh") {
			if pc, ok := ward2025.P[pk]; ok {
				return result(pc, 0, parts[:n-1], true, false), true
			}
		}
	}
	return convertedAddress{}, false
}

func nonEmpty(xs ...string) []string {
	out := []string{}
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			out = append(out, x)
		}
	}
	return out
}

// refConvertAddress: GET /ref/address?q= — an address in today's form (converted when it is an old one).
func (s *Server) refConvertAddress(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(q) > 400 {
		badRequest(w, r, "address is too long")
		return
	}
	out, ok := convertAddress(q)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "address not recognised")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}
