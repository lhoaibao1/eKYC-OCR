package server

import (
	"net/http"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// Advertisers, projects and campaigns are kept on Admin (owner, 2026-12-08: "khi t thêm dự án vào admin thì nó tự
// line qua rồi đó, có thể tắt bên HUB được rồi"): Admin pushes them to HUB every few seconds (advertisers, projects,
// integration profiles, campaigns, campaign content / offer / pictures, advertiser profiles and the project settings
// — đấu nối, báo cáo, trạng thái, đối soát, đồng bộ), straight into HUB's databases. A change made on HUB would be
// overwritten by Admin's next push and never reach Admin, so with the release item admin_catalog on, HUB refuses
// them. Everything HUB still does itself stays open: pulling orders (run / preview / test), postback tests, members
// joining and their links, Khoán hoa hồng, the catalog's order, industries and banners, Tích hợp API.
const adminCatalogItem = "admin_catalog"

// adminOwned wraps a handler that changes something Admin owns.
func (s *Server) adminOwned(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.featureOn(r.Context(), adminCatalogItem) {
			platformhttp.WriteError(w, r, http.StatusConflict, "admin_managed",
				"Advertiser, dự án và chiến dịch giờ quản lý tại Admin; sửa ở Admin, HUB tự cập nhật sau vài giây.")
			return
		}
		h(w, r)
	}
}
