package server

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/3rdvn/affiliate-saas/backend/internal/api_license"
	"github.com/3rdvn/affiliate-saas/backend/internal/usage"
	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

var (
	hostRE  = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)
	colorRE = regexp.MustCompile(`^$|^#[0-9a-fA-F]{6}$`)
)

func (s *Server) publicMeta(w http.ResponseWriter, r *http.Request) {
	staging := s.cfg.AppEnv != "production"
	payload := map[string]any{
		"env":     s.cfg.AppEnv,
		"staging": staging,
		"label":   "",
	}
	if staging {
		payload["label"] = "STAGING"
	}
	host := requestHost(r)
	if row, err := s.q.GetDomainByHost(r.Context(), host); err == nil && row.Status == "active" {
		payload["brand"] = map[string]any{
			"name":            textOf(row.BrandName),
			"logo_url":        textOf(row.LogoUrl),
			"favicon_url":     textOf(row.FaviconUrl),
			"primary_color":   textOf(row.PrimaryColor),
			"secondary_color": textOf(row.SecondaryColor),
		}
	}
	platformhttp.WriteData(w, http.StatusOK, payload)
}

func (s *Server) setTenantStatus(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "tenants.write") {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.Status != "active" && body.Status != "suspended" {
		badRequest(w, r, "status must be active or suspended")
		return
	}
	prev, err := s.q.GetTenant(r.Context(), id)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "tenant not found")
			return
		}
		writeInternal(w, r, err)
		return
	}
	row, err := s.q.SetTenantStatus(r.Context(), dbgen.SetTenantStatusParams{ID: id, Status: body.Status})
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "tenant not found")
			return
		}
		writeInternal(w, r, err)
		return
	}
	if err := s.auditPlatformMeta(r, "tenant.status", row.Slug, auditJSON(map[string]string{"status": prev.Status}, map[string]string{"status": row.Status})); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": row.ID, "slug": row.Slug, "status": row.Status})
}

func (s *Server) listControlDomains(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "domains.read") {
		return
	}
	rows, err := s.q.ListDomains(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"id": row.ID, "tenant_id": row.TenantID, "tenant_slug": row.TenantSlug,
			"hostname": row.Hostname, "kind": row.Kind, "status": row.Status,
			"created_at": timePtr(row.CreatedAt),
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) createControlDomain(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "domains.write") {
		return
	}
	var body struct {
		TenantID uuid.UUID `json:"tenant_id"`
		Hostname string    `json:"hostname"`
		Kind     string    `json:"kind"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	row, err := s.insertDomain(r, body.TenantID, body.Hostname, body.Kind)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	if err := s.auditPlatform(r, "domain.create", row.Hostname); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, domainJSON(row))
}

func (s *Server) setDomainStatus(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "domains.write") {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if !validDomainStatus(body.Status) {
		badRequest(w, r, "status must be pending, verified, active, or disabled")
		return
	}
	prev, err := s.q.GetDomain(r.Context(), id)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "domain not found")
			return
		}
		writeInternal(w, r, err)
		return
	}
	row, err := s.q.SetDomainStatus(r.Context(), dbgen.SetDomainStatusParams{ID: id, Status: body.Status})
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "domain not found")
			return
		}
		writeInternal(w, r, err)
		return
	}
	if err := s.auditPlatformMeta(r, "domain.status", row.Hostname, auditJSON(map[string]string{"status": prev.Status}, map[string]string{"status": row.Status})); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, domainJSON(row))
}

func (s *Server) getControlBranding(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "tenants.read") {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.brandingOrEmpty(r, id))
}

func (s *Server) putControlBranding(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "tenants.write") {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	if err := s.saveBranding(r, id); err != nil {
		writeDomainErr(w, r, err)
		return
	}
	if err := s.auditPlatform(r, "branding.update", id.String()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.brandingOrEmpty(r, id))
}

func (s *Server) controlCreateAPILicense(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "api_licenses.write") {
		return
	}
	var body apiLicenseBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.TenantID == uuid.Nil {
		badRequest(w, r, "tenant_id is required")
		return
	}
	payload, err := s.issueAPILicense(r, body.TenantID, body)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	if err := s.auditPlatform(r, "api_license.create", payload["client_id"].(string)); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, payload)
}

func (s *Server) controlUpdateAPILicense(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "api_licenses.write") {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	var body apiLicenseBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.TenantID == uuid.Nil {
		badRequest(w, r, "tenant_id is required")
		return
	}
	if body.Status != "active" && body.Status != "revoked" {
		badRequest(w, r, "status must be active or revoked")
		return
	}
	n, err := s.writeAPILicense(r, id, body)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	if n == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "api license not found")
		return
	}
	if err := s.auditPlatform(r, "api_license.update", id.String()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "status": body.Status})
}

func (s *Server) controlRotateAPILicense(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "api_licenses.write") {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	var body struct {
		TenantID uuid.UUID `json:"tenant_id"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	secret, clientID, err := s.rotateAPILicense(r, id, body.TenantID)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	if err := s.auditPlatform(r, "api_license.rotate", clientID); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "client_id": clientID, "secret": secret})
}

func (s *Server) controlNotify(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "tenants.write") {
		return
	}
	var body struct {
		TenantID uuid.UUID `json:"tenant_id"`
		Title    string    `json:"title"`
		Body     string    `json:"body"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	body.Title = strings.TrimSpace(body.Title)
	if body.TenantID == uuid.Nil || body.Title == "" {
		badRequest(w, r, "tenant_id and title are required")
		return
	}
	if err := s.q.InsertNotification(r.Context(), dbgen.InsertNotificationParams{
		TenantID: body.TenantID, UserID: pgtype.UUID{}, Title: body.Title, Body: strings.TrimSpace(body.Body),
	}); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.auditPlatform(r, "notification.create", body.TenantID.String()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"title": body.Title})
}

func (s *Server) getTenantBranding(w http.ResponseWriter, r *http.Request) {
	tenantID, _ := platformhttp.TenantID(r.Context())
	platformhttp.WriteData(w, http.StatusOK, s.brandingOrEmpty(r, tenantID))
}

func (s *Server) putTenantBranding(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if !s.moduleAllowed(w, r, "white_label") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if err := s.saveBranding(r, tenantID); err != nil {
		writeDomainErr(w, r, err)
		return
	}
	if err := s.auditTenant(r, "branding.update", tenantID.String()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, s.brandingOrEmpty(r, tenantID))
}

func (s *Server) listTenantDomains(w http.ResponseWriter, r *http.Request) {
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListTenantDomains(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, domainJSON(row))
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) createTenantDomain(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "settings.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if !s.moduleAllowed(w, r, "custom_domain") {
		return
	}
	var body struct {
		Hostname string `json:"hostname"`
		Kind     string `json:"kind"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.insertDomain(r, tenantID, body.Hostname, body.Kind)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	if err := s.auditTenant(r, "domain.request", row.Hostname); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, domainJSON(row))
}

func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "notifications.read") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if !s.moduleAllowed(w, r, "notifications") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	userID, _ := platformhttp.UserID(r.Context())
	rows, err := s.q.ListNotifications(r.Context(), dbgen.ListNotificationsParams{TenantID: tenantID, UserID: pgUUID(userID)})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"id": row.ID, "title": row.Title, "body": row.Body,
			"created_at": timePtr(row.CreatedAt), "read_at": timePtr(row.ReadAt),
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) readNotification(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "notifications.read") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	userID, _ := platformhttp.UserID(r.Context())
	if _, err := s.q.MarkNotificationRead(r.Context(), dbgen.MarkNotificationReadParams{ID: id, TenantID: tenantID, UserID: pgUUID(userID)}); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) listTenantAudit(w http.ResponseWriter, r *http.Request) {
	if !s.can(r, "audit.read") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return
	}
	if !s.moduleAllowed(w, r, "audit") || !s.tenantWide(w, r) {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListTenantAudit(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"id": row.ID, "actor_user_id": uuidText(row.ActorUserID), "action": row.Action, "target": row.Target,
			"metadata": row.Metadata, "request_id": row.RequestID, "created_at": timePtr(row.CreatedAt),
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) controlTenantUsage(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "usage.read") {
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return
	}
	if _, err := s.q.GetTenant(r.Context(), id); err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "tenant not found")
			return
		}
		writeInternal(w, r, err)
		return
	}
	s.writeUsage(w, r, id)
}

func (s *Server) tenantUsage(w http.ResponseWriter, r *http.Request) {
	tenantID, _ := platformhttp.TenantID(r.Context())
	if scope := s.dataScope(r); !scope.All {
		s.writeScopedUsage(w, r, tenantID, scope)
		return
	}
	s.writeUsage(w, r, tenantID)
}

// writeScopedUsage gives the dashboard figures for the members in reach only (a Publisher sees their own
// clicks, orders and commission; a TeamLead their team's). Unit-wide quotas and user counts are left out.
func (s *Server) writeScopedUsage(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID, scope dataScope) {
	ctx := r.Context()
	var clicks, conversions, approved, pending, paid, payable, paidMinor int64
	if rows, err := s.q.ListClicks(ctx, tenantID); err == nil {
		for _, c := range rows {
			if scope.Click(c.PublisherID, c.CampaignID) {
				clicks++
			}
		}
	}
	perCampaign := map[uuid.UUID]int64{}
	if rows, err := s.q.ListConversions(ctx, tenantID); err == nil {
		for _, c := range rows {
			if !scope.Order(c.PublisherID, c.ProjectID) {
				continue
			}
			conversions++
			perCampaign[c.CampaignID]++
			switch c.Status {
			case "approved":
				approved++
			case "pending":
				pending++
			case "paid":
				paid++
			}
		}
	}
	if rows, err := s.q.ListEarnings(ctx, tenantID); err == nil {
		for _, e := range rows {
			if !scope.Publisher(e.PublisherID) {
				continue
			}
			switch e.Status {
			case "payable":
				payable += e.Amount
			case "settled":
				paidMinor += e.Amount
			}
		}
	}
	top := make([]map[string]any, 0)
	if len(perCampaign) > 0 {
		if camps, err := s.q.ListCampaigns(ctx, tenantID); err == nil {
			for _, c := range camps {
				if n := perCampaign[c.ID]; n > 0 {
					top = append(top, map[string]any{"name": c.Name, "conversions": n})
				}
			}
			sort.Slice(top, func(i, j int) bool { return top[i]["conversions"].(int64) > top[j]["conversions"].(int64) })
			if len(top) > 5 {
				top = top[:5]
			}
		}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"clicks": clicks, "conversions": conversions, "approved": approved, "pending": pending, "paid": paid,
		"publishers": len(scope.Publishers), "payable_minor": payable, "paid_minor": paidMinor,
		"limits": map[string]int64{}, "top_campaigns": top, "windows": map[string]any{}, "scoped": true,
	})
}

func (s *Server) writeUsage(w http.ResponseWriter, r *http.Request, tenantID uuid.UUID) {
	usageRow, err := s.q.TenantUsage(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	top, err := s.q.TopCampaigns(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	campaigns := make([]map[string]any, 0, len(top))
	for _, row := range top {
		campaigns = append(campaigns, map[string]any{"name": row.Name, "conversions": row.Conversions})
	}
	limits := map[string]int64{}
	if lic, err := s.q.GetCurrentLicense(r.Context(), tenantID); err == nil {
		if quotas, err := s.q.ListPlanQuotas(r.Context(), lic.PlanID); err == nil {
			for _, quota := range quotas {
				limits[quota.Metric] = quota.LimitValue
			}
		}
	}
	day := usage.Day(time.Now())
	windows := map[string]any{}
	rows, err := s.q.ListUsage(r.Context(), dbgen.ListUsageParams{
		TenantID: tenantID, WindowStart: pgTime(day), WindowStart_2: pgTime(day.Add(24 * time.Hour)),
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for _, metric := range []string{"api_requests", "clicks", "conversions"} {
		var count int64
		for _, row := range rows {
			if row.Metric == metric {
				count += row.Count
			}
		}
		windows[metric] = map[string]any{"count": count, "reset": "utc_day", "window_start": day.UTC()}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"clicks": usageRow.Clicks, "conversions": usageRow.Conversions, "approved": usageRow.Approved,
		"pending": usageRow.Pending, "paid": usageRow.Paid, "publishers": usageRow.Publishers,
		"campaigns": usageRow.Campaigns, "users": usageRow.Users,
		"payable_minor": usageRow.PayableMinor, "paid_minor": usageRow.PaidMinor,
		"limits": limits, "top_campaigns": campaigns, "windows": windows,
	})
}

func (s *Server) insertDomain(r *http.Request, tenantID uuid.UUID, hostname, kind string) (dbgen.Domain, error) {
	hostname = strings.ToLower(strings.TrimSpace(hostname))
	hostname = strings.TrimSuffix(hostname, ".")
	if kind != "subdomain" && kind != "custom" {
		return dbgen.Domain{}, errValidation("kind must be subdomain or custom")
	}
	if !hostRE.MatchString(hostname) {
		return dbgen.Domain{}, errValidation("hostname must be a bare DNS name")
	}
	if _, err := s.q.GetTenant(r.Context(), tenantID); err != nil {
		if isNotFound(err) {
			return dbgen.Domain{}, errNotFound("tenant not found")
		}
		return dbgen.Domain{}, err
	}
	row, err := s.q.InsertDomain(r.Context(), dbgen.InsertDomainParams{TenantID: tenantID, Hostname: hostname, Kind: kind})
	if err != nil {
		if conflict(err) {
			return dbgen.Domain{}, errConflict("hostname already exists")
		}
		return dbgen.Domain{}, err
	}
	return row, nil
}

func (s *Server) saveBranding(r *http.Request, tenantID uuid.UUID) error {
	var body struct {
		BrandName      string `json:"brand_name"`
		LogoURL        string `json:"logo_url"`
		FaviconURL     string `json:"favicon_url"`
		PrimaryColor   string `json:"primary_color"`
		SecondaryColor string `json:"secondary_color"`
		EmailFrom      string `json:"email_from"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		return errValidation("invalid json")
	}
	body.PrimaryColor = strings.TrimSpace(body.PrimaryColor)
	body.SecondaryColor = strings.TrimSpace(body.SecondaryColor)
	if !colorRE.MatchString(body.PrimaryColor) || !colorRE.MatchString(body.SecondaryColor) {
		return errValidation("colors must be empty or #rrggbb")
	}
	if _, err := s.q.GetTenant(r.Context(), tenantID); err != nil {
		if isNotFound(err) {
			return errNotFound("tenant not found")
		}
		return err
	}
	return s.q.SaveBranding(r.Context(), dbgen.SaveBrandingParams{
		TenantID: tenantID, BrandName: strings.TrimSpace(body.BrandName),
		LogoUrl: strings.TrimSpace(body.LogoURL), FaviconUrl: strings.TrimSpace(body.FaviconURL),
		PrimaryColor: body.PrimaryColor, SecondaryColor: body.SecondaryColor,
		EmailFrom: strings.TrimSpace(body.EmailFrom),
	})
}

func (s *Server) brandingOrEmpty(r *http.Request, tenantID uuid.UUID) map[string]any {
	row, err := s.q.GetBranding(r.Context(), tenantID)
	if err != nil {
		return map[string]any{
			"brand_name": "", "logo_url": "", "favicon_url": "",
			"primary_color": "", "secondary_color": "", "email_from": "",
		}
	}
	return map[string]any{
		"brand_name": row.BrandName, "logo_url": row.LogoUrl, "favicon_url": row.FaviconUrl,
		"primary_color": row.PrimaryColor, "secondary_color": row.SecondaryColor, "email_from": row.EmailFrom,
	}
}

func (s *Server) issueAPILicense(r *http.Request, tenantID uuid.UUID, body apiLicenseBody) (map[string]any, error) {
	if len(body.Scopes) == 0 || len(body.Modules) == 0 || body.RateLimitPerMinute < 0 || body.QuotaPerDay < 0 {
		return nil, errValidation("scopes, modules, and non-negative limits are required")
	}
	if body.IPAllowlist == nil {
		body.IPAllowlist = []string{}
	}
	exp, err := parseOptionalTime(body.ExpiresAt)
	if err != nil {
		return nil, err
	}
	if _, err := s.q.GetTenant(r.Context(), tenantID); err != nil {
		if isNotFound(err) {
			return nil, errNotFound("tenant not found")
		}
		return nil, err
	}
	clientID, secret, err := api_license.NewCredentials()
	if err != nil {
		return nil, err
	}
	row, err := s.q.CreateAPILicense(r.Context(), dbgen.CreateAPILicenseParams{
		TenantID: tenantID, ClientID: clientID, SecretHash: api_license.HashSecret(s.cfg.APILicenseSecret, secret),
		Name: strings.TrimSpace(body.Name), Scopes: body.Scopes, Modules: body.Modules,
		RateLimitPerMinute: body.RateLimitPerMinute, QuotaPerDay: body.QuotaPerDay,
		ExpiresAt: pgTimePtr(exp), IpAllowlist: body.IPAllowlist,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": row.ID, "client_id": row.ClientID, "secret": secret,
		"scopes": row.Scopes, "modules": row.Modules,
	}, nil
}

func (s *Server) writeAPILicense(r *http.Request, id uuid.UUID, body apiLicenseBody) (int64, error) {
	if len(body.Scopes) == 0 || len(body.Modules) == 0 || body.RateLimitPerMinute < 0 || body.QuotaPerDay < 0 {
		return 0, errValidation("scopes, modules, and non-negative limits are required")
	}
	if body.IPAllowlist == nil {
		body.IPAllowlist = []string{}
	}
	exp, err := parseOptionalTime(body.ExpiresAt)
	if err != nil {
		return 0, err
	}
	return s.q.UpdateAPILicense(r.Context(), dbgen.UpdateAPILicenseParams{
		ID: id, TenantID: body.TenantID, Name: strings.TrimSpace(body.Name),
		Scopes: body.Scopes, Modules: body.Modules,
		RateLimitPerMinute: body.RateLimitPerMinute, QuotaPerDay: body.QuotaPerDay,
		ExpiresAt: pgTimePtr(exp), IpAllowlist: body.IPAllowlist, Status: body.Status,
	})
}

func (s *Server) rotateAPILicense(r *http.Request, id, tenantID uuid.UUID) (string, string, error) {
	if tenantID == uuid.Nil {
		return "", "", errValidation("tenant_id is required")
	}
	_, secret, err := api_license.NewCredentials()
	if err != nil {
		return "", "", err
	}
	// NewCredentials returns a fresh client id we do not use. The secret is the only value stored.
	row, err := s.q.RotateAPILicenseSecret(r.Context(), dbgen.RotateAPILicenseSecretParams{
		ID: id, TenantID: tenantID, SecretHash: api_license.HashSecret(s.cfg.APILicenseSecret, secret),
	})
	if err != nil {
		if isNotFound(err) {
			return "", "", errNotFound("active api license not found")
		}
		return "", "", err
	}
	return secret, row.ClientID, nil
}

func (s *Server) auditPlatform(r *http.Request, action, target string) error {
	return s.auditPlatformMeta(r, action, target, "{}")
}

func (s *Server) auditPlatformMeta(r *http.Request, action, target, metadata string) error {
	if metadata == "" {
		metadata = "{}"
	}
	actor, _ := platformhttp.UserID(r.Context())
	return s.q.InsertPlatformAudit(r.Context(), dbgen.InsertPlatformAuditParams{
		ActorUserID: pgUUID(actor), Action: action, Target: target, Metadata: metadata,
		RequestID: platformhttp.RequestID(r.Context()),
	})
}

func auditJSON(before, after map[string]string) string {
	raw, err := json.Marshal(map[string]any{"before": before, "after": after})
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func (s *Server) auditTenant(r *http.Request, action, target string) error {
	actor, _ := platformhttp.UserID(r.Context())
	tenantID, _ := platformhttp.TenantID(r.Context())
	return s.q.InsertTenantAudit(r.Context(), dbgen.InsertTenantAuditParams{
		TenantID: tenantID, ActorUserID: pgUUID(actor), Action: action, Target: target, Metadata: "{}",
		RequestID: platformhttp.RequestID(r.Context()),
	})
}

type surfaceError struct {
	status int
	code   string
	msg    string
}

func (e surfaceError) Error() string { return e.msg }

func errValidation(msg string) error {
	return surfaceError{status: http.StatusBadRequest, code: "validation", msg: msg}
}
func errNotFound(msg string) error {
	return surfaceError{status: http.StatusNotFound, code: "not_found", msg: msg}
}
func errConflict(msg string) error {
	return surfaceError{status: http.StatusConflict, code: "conflict", msg: msg}
}

func writeDomainErr(w http.ResponseWriter, r *http.Request, err error) {
	var se surfaceError
	if errors.As(err, &se) {
		platformhttp.WriteError(w, r, se.status, se.code, se.msg)
		return
	}
	writeInternal(w, r, err)
}

func parseOptionalTime(raw *string) (*time.Time, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(*raw))
	if err != nil {
		return nil, errValidation("expires_at must be RFC3339")
	}
	return &t, nil
}

func validDomainStatus(status string) bool {
	switch status {
	case "pending", "verified", "active", "disabled":
		return true
	default:
		return false
	}
}

func domainJSON(row dbgen.Domain) map[string]any {
	return map[string]any{
		"id": row.ID, "tenant_id": row.TenantID, "hostname": row.Hostname,
		"kind": row.Kind, "status": row.Status, "created_at": timePtr(row.CreatedAt),
	}
}

func textOf(v pgtype.Text) string {
	if !v.Valid {
		return ""
	}
	return v.String
}

func requestHost(r *http.Request) string {
	host := strings.ToLower(strings.TrimSpace(r.Host))
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return host
}
