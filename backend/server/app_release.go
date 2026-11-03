package server

import (
	"encoding/json"
	"net/http"
	"os"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Released versions (owner, 2026-10-24: "thêm phiên bản phát hành … buộc user phải update lên giao diện mới nhất";
// 2026-10-25: "t sẽ tự ghi nội dung update cho desktop lẫn mobile … chia ra pwa & mini app riêng desktop riêng").
// config/release.json holds two channels the owner names and describes when they press "Áp dụng cho Prod" on UAT
// (uat.go, scripts/promote-uat): "desktop" (the web app on a computer) and "mobile" (the web app on a phone and the
// Zalo Mini App), each with its history; "mini" mirrors "mobile" and adds the oldest Mini App build still let in.
const releaseFile = "config/release.json"

type appRelease struct {
	Version string       `json:"version"`
	Min     string       `json:"min,omitempty"`
	Date    string       `json:"date"`
	Notes   []string     `json:"notes"`
	History []appRelease `json:"history,omitempty"`
}

// The Đối soát app has its own releases (owner, 2026-10-31: "Tách phần update phiên bản của nó sang"): its API
// runs from the HUB folder, so in DoisoatApp mode the notes come from the app's own release file
// (scripts/promote-doisoat: {"prod": {version, date, notes, build}, "history": [...]}), served as both channels.
func doisoatReleaseFile() string {
	if f := os.Getenv("HUB_RELEASE_FILE"); f != "" {
		return f
	}
	return "/opt/3rdvn-doisoat/release.json"
}

func readDoisoatRelease() (map[string]appRelease, error) {
	raw, err := os.ReadFile(doisoatReleaseFile())
	if os.IsNotExist(err) {
		return map[string]appRelease{}, nil
	}
	if err != nil {
		return nil, err
	}
	var rel struct {
		Prod    appRelease   `json:"prod"`
		History []appRelease `json:"history"`
	}
	if err := json.Unmarshal(raw, &rel); err != nil {
		return nil, err
	}
	cur := rel.Prod
	cur.History = rel.History
	return map[string]appRelease{"desktop": cur, "mobile": cur}, nil
}

func readRelease() (map[string]appRelease, error) {
	if DoisoatApp {
		return readDoisoatRelease()
	}
	raw, err := os.ReadFile(releaseFile)
	if err != nil {
		return nil, err
	}
	out := map[string]appRelease{}
	return out, json.Unmarshal(raw, &out)
}

// uatReleaseFile: where a UAT keeps the version of the build it runs (scripts/uat-release-note, written by each UAT
// deploy — owner, 2026-10-31: "đẩy lên UAT thì tất cả đều ghi rõ, phiên bản nhiêu đó").
func uatReleaseFile() string {
	if f := os.Getenv("HUB_UAT_RELEASE_FILE"); f != "" {
		return f
	}
	if DoisoatApp {
		return "/opt/3rdvn-doisoat/uat/release-uat.json"
	}
	return "data/uat-release.json"
}

// withUATRelease puts the UAT build on top of every channel, its earlier UAT builds and then Prod's below.
func withUATRelease(rel map[string]appRelease) map[string]appRelease {
	raw, err := os.ReadFile(uatReleaseFile())
	if err != nil {
		return rel
	}
	var u struct {
		UAT     appRelease   `json:"uat"`
		History []appRelease `json:"history"`
	}
	if json.Unmarshal(raw, &u) != nil || u.UAT.Version == "" {
		return rel
	}
	if len(rel) == 0 {
		rel = map[string]appRelease{"desktop": {}, "mobile": {}}
	}
	out := map[string]appRelease{}
	for ch, prod := range rel {
		cur := u.UAT
		cur.History = append([]appRelease{}, u.History...)
		if prod.Version != "" {
			p := prod
			p.History = nil
			p.Version += " (Prod)"
			cur.History = append(cur.History, p)
			cur.History = append(cur.History, prod.History...)
		}
		out[ch] = cur
	}
	return out
}

// GET /api/v1/app/release — public: the Mini App asks before anyone signs in.
func (s *Server) appRelease(w http.ResponseWriter, r *http.Request) {
	rel, err := readRelease()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if UATMode {
		rel = withUATRelease(rel)
	}
	w.Header().Set("Cache-Control", "no-store")
	platformhttp.WriteData(w, http.StatusOK, rel)
}
