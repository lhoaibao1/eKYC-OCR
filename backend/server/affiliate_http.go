package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/auth"
	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

func (s *Server) allow(w http.ResponseWriter, r *http.Request, module, perm string) bool {
	if !s.moduleAllowed(w, r, module) {
		return false
	}
	if perm != "" && !s.can(r, perm) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "missing permission")
		return false
	}
	return true
}

func (s *Server) createAdvertiser(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "advertisers", "advertisers.manage") {
		return
	}
	var body struct {
		Name       string          `json:"name"`
		Connection json.RawMessage `json:"connection"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		badRequest(w, r, "name is required")
		return
	}
	conn := "{}"
	if len(body.Connection) > 0 {
		if !json.Valid(body.Connection) {
			badRequest(w, r, "connection must be json")
			return
		}
		conn = string(body.Connection)
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.CreateAdvertiser(r.Context(), dbgen.CreateAdvertiserParams{
		TenantID: tenantID, Name: strings.TrimSpace(body.Name), Status: "active",
		IntegrationStatus: "unconfigured", Connection: conn,
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, advertiserJSON(row))
}

func (s *Server) getAdvertiser(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "advertisers", "advertisers.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.GetAdvertiser(r.Context(), dbgen.GetAdvertiserParams{ID: id, TenantID: tenantID})
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "advertiser not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	totals, err := s.advertiserTotals(r)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	item := advertiserJSON(row)
	if s.can(r, "conversions.read") {
		addAdvertiserTotal(item, totals[row.ID])
	}
	platformhttp.WriteData(w, http.StatusOK, item)
}

func (s *Server) listAdvertisers(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "advertisers", "advertisers.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListAdvertisers(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	profiles := s.advertiserProfiles(r.Context(), tenantID)
	totals, err := s.advertiserTotals(r)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	// Projects and campaigns per advertiser, for the list's optional columns.
	projects, campaigns := map[uuid.UUID]int{}, map[uuid.UUID]int{}
	if rs, err := s.pool.Query(r.Context(), `SELECT p.advertiser_id, count(DISTINCT p.id), count(c.id) FROM projects p LEFT JOIN campaigns c ON c.project_id = p.id WHERE p.tenant_id = $1 GROUP BY p.advertiser_id`, tenantID); err == nil {
		for rs.Next() {
			var id uuid.UUID
			var np, nc int
			if rs.Scan(&id, &np, &nc) == nil {
				projects[id], campaigns[id] = np, nc
			}
		}
		rs.Close()
	}
	manage := s.can(r, "advertisers.manage")
	scope := s.dataScope(r)
	for _, row := range rows {
		if !scope.AdvertiserID(row.ID) {
			continue
		}
		item := advertiserJSON(row)
		if s.can(r, "conversions.read") {
			addAdvertiserTotal(item, totals[row.ID])
		}
		item["created_at"] = stamp(row.CreatedAt)
		item["updated_at"] = stamp(row.UpdatedAt)
		item["projects"], item["campaigns"] = projects[row.ID], campaigns[row.ID]
		if p, ok := profiles[row.ID.String()]; ok { // profile fields for the list (never the API key itself)
			item["company_name"], item["tax_code"], item["address"], item["website"] = p.CompanyName, p.TaxCode, p.Address, p.Website
			item["am_name"], item["am_phone"], item["am_email"], item["am_zalo"] = p.AMName, p.AMPhone, p.AMEmail, p.AMZalo
			item["ams"] = p.AMs
			item["logo_url"], item["note"] = p.LogoURL, p.Note
			if manage {
				item["api_url"], item["api_pub_id"], item["api_auth"] = p.APIURL, p.APIPubID, p.APIAuth
				if p.HasAPIKey {
					item["api_key_tail"] = "…" + p.APIKeyTail
				}
			}
		}
		out = append(out, item)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) updateAdvertiser(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "advertisers", "advertisers.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Name              string          `json:"name"`
		Status            string          `json:"status"`
		IntegrationStatus string          `json:"integration_status"`
		Connection        json.RawMessage `json:"connection"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.Status != "active" && body.Status != "disabled" {
		badRequest(w, r, "invalid status")
		return
	}
	if body.IntegrationStatus != "unconfigured" && body.IntegrationStatus != "configured" && body.IntegrationStatus != "error" {
		badRequest(w, r, "invalid integration status")
		return
	}
	conn := "{}"
	if len(body.Connection) > 0 {
		if !json.Valid(body.Connection) {
			badRequest(w, r, "connection must be json")
			return
		}
		conn = string(body.Connection)
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.UpdateAdvertiser(r.Context(), dbgen.UpdateAdvertiserParams{
		ID: id, TenantID: tenantID, Name: strings.TrimSpace(body.Name), Status: body.Status,
		IntegrationStatus: body.IntegrationStatus, Connection: conn,
	})
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "advertiser not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, advertiserJSON(row))
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.manage") {
		return
	}
	var body struct {
		AdvertiserID uuid.UUID `json:"advertiser_id"`
		Name         string    `json:"name"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || strings.TrimSpace(body.Name) == "" {
		badRequest(w, r, "advertiser_id and name are required")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	adv, err := s.q.GetAdvertiser(r.Context(), dbgen.GetAdvertiserParams{ID: body.AdvertiserID, TenantID: tenantID})
	if isNotFound(err) || adv.Status != "active" {
		badRequest(w, r, "advertiser is not active in this tenant")
		return
	}
	row, err := s.q.CreateProject(r.Context(), dbgen.CreateProjectParams{
		TenantID: tenantID, AdvertiserID: adv.ID, Name: strings.TrimSpace(body.Name), Status: "active",
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, projectJSON(row))
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.GetProject(r.Context(), dbgen.GetProjectParams{ID: id, TenantID: tenantID})
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "project not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, projectJSON(row))
}

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListProjects(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	scope := s.dataScope(r)
	for _, row := range rows {
		if scope.Project(row.ID) {
			out = append(out, projectJSON(row))
		}
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.Status != "active" && body.Status != "inactive" {
		badRequest(w, r, "invalid status")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.UpdateProject(r.Context(), dbgen.UpdateProjectParams{
		ID: id, TenantID: tenantID, Name: strings.TrimSpace(body.Name), Status: body.Status,
	})
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "project not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, projectJSON(row))
}

func (s *Server) createCampaign(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	var body campaignBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	spec, dest, starts, ends, err := body.validated()
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	project, err := s.q.GetProject(r.Context(), dbgen.GetProjectParams{ID: body.ProjectID, TenantID: tenantID})
	if isNotFound(err) || project.Status != "active" {
		badRequest(w, r, "project is not active in this tenant")
		return
	}
	token, hash, err := newPostbackToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	body.Slug = campaignCode(body.Slug)
	if s.campaignCodeTaken(r.Context(), tenantID, body.Slug, uuid.Nil) {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "Mã chiến dịch đã có, chọn mã khác")
		return
	}
	raw, _ := json.Marshal(spec)
	row, err := s.q.CreateCampaign(r.Context(), dbgen.CreateCampaignParams{
		TenantID: tenantID, ProjectID: project.ID, Name: strings.TrimSpace(body.Name), Slug: body.Slug,
		Status: body.Status, DestinationUrl: dest, PostbackTokenHash: hash, Eligibility: body.Eligibility,
		Commission: string(raw), StartsAt: pgTimePtr(starts), EndsAt: pgTimePtr(ends), ConversionCap: body.ConversionCap,
	})
	if conflict(err) {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "slug already exists")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.SaveContent(r.Context(), row.ID, row.TenantID, row.Name, row.DestinationUrl, row.Eligibility, strings.TrimSpace(body.Content)); err != nil {
		writeInternal(w, r, err)
		return
	}
	out := campaignJSON(row.ID, row.TenantID, row.ProjectID, row.Name, row.Slug, row.Status, row.DestinationUrl, row.Eligibility, row.Commission, row.ConversionCap)
	out["content"] = strings.TrimSpace(body.Content)
	out["postback_token"] = token
	s.keepPostbackToken(r.Context(), tenantID, row.ID, token)
	platformhttp.WriteData(w, http.StatusCreated, out)
}

func (s *Server) listCampaigns(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListCampaigns(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	ratings := s.lite.campaignRatings(r.Context(), tenantID)
	position := s.catalogOrder(r.Context(), tenantID)
	referralID := s.referralCampaignID(r.Context(), tenantID) // Mời CTV: its table rows are order-value tiers
	people, err := s.participantCounts(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	scope := s.dataScope(r)
	hidden := s.hiddenCampaigns(r) // B2B-only campaigns (owner, 2026-12-02), hub_hidden.go
	for _, row := range rows {
		if _, h := hidden[row.ID]; h || !scope.Campaign(row.ID) {
			continue
		}
		item := campaignJSON(row.ID, row.TenantID, row.ProjectID, row.Name, row.Slug, row.Status, row.DestinationUrl, row.Eligibility, row.Commission, row.ConversionCap)
		c, err := s.lite.Content(r.Context(), row.ID)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		offer, err := s.lite.Offer(r.Context(), row.ID)
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		item["content"] = c.Body
		item["participants"] = people[row.ID]
		item["position"] = position[row.ID]
		if rt, ok := ratings[row.ID]; ok {
			item["rating"] = rt
		}
		item["created_at"] = stamp(row.CreatedAt)
		item["starts_at"] = stamp(row.StartsAt)
		item["ends_at"] = stamp(row.EndsAt)
		item["offer"] = map[string]any{"banner_url": offer.BannerURL, "thumb_url": offer.ThumbURL, "category": offer.Category, "badge": offer.Badge, "commission_rates": offer.CommissionRates, "highlights": offer.Highlights, "effect": offer.Effect, "referral": referralID != uuid.Nil && row.ID == referralID}
		if c.Name != "" {
			item["name"] = c.Name
			item["destination_url"] = c.Destination
			item["eligibility"] = c.Eligibility
		}
		out = append(out, item)
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) getCampaign(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.GetCampaign(r.Context(), dbgen.GetCampaignParams{ID: id, TenantID: tenantID})
	if isNotFound(err) || (err == nil && s.campaignHiddenFrom(r, row.ID)) { // hidden from HUB (owner, 2026-12-02)
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := campaignJSON(row.ID, row.TenantID, row.ProjectID, row.Name, row.Slug, row.Status, row.DestinationUrl, row.Eligibility, row.Commission, row.ConversionCap)
	c, err := s.lite.Content(r.Context(), row.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out["content"] = c.Body
	if c.Name != "" {
		out["name"] = c.Name
		out["destination_url"] = c.Destination
		out["eligibility"] = c.Eligibility
	}
	offer, err := s.lite.Offer(r.Context(), row.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	people, err := s.participantCounts(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	stats, err := s.offerStats(r.Context(), tenantID, row.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	offer.Referral = s.isReferralCampaign(r.Context(), tenantID, row.ID)
	out["offer"] = offer
	out["participants"] = people[row.ID]
	if rt, ok := s.lite.campaignRatings(r.Context(), tenantID)[row.ID]; ok {
		out["rating"] = rt
	}
	out["stats"] = stats
	out["created_at"] = stamp(row.CreatedAt)
	out["starts_at"] = stamp(row.StartsAt)
	out["ends_at"] = stamp(row.EndsAt)
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) updateCampaign(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body campaignBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	spec, dest, starts, ends, err := body.validated()
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	code := campaignCode(body.Slug)
	if s.campaignCodeTaken(r.Context(), tenantID, code, id) {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "Mã chiến dịch đã có, chọn mã khác")
		return
	}
	if _, err := s.pool.Exec(r.Context(), `UPDATE campaigns SET slug = $3 WHERE id = $1 AND tenant_id = $2 AND slug <> $3`, id, tenantID, code); err != nil {
		writeInternal(w, r, err)
		return
	}
	raw, _ := json.Marshal(spec)
	row, err := s.q.UpdateCampaign(r.Context(), dbgen.UpdateCampaignParams{
		ID: id, TenantID: tenantID, Name: strings.TrimSpace(body.Name), Status: body.Status,
		DestinationUrl: dest, Eligibility: body.Eligibility, Commission: string(raw),
		StartsAt: pgTimePtr(starts), EndsAt: pgTimePtr(ends), ConversionCap: body.ConversionCap,
	})
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.SaveContent(r.Context(), row.ID, row.TenantID, row.Name, row.DestinationUrl, row.Eligibility, strings.TrimSpace(body.Content)); err != nil {
		writeInternal(w, r, err)
		return
	}
	// A new Publisher price applies to the campaign's unpaid orders at once (owner, 2026-10-27: TNEX set to 1.4 %, a
	// member without an AM line still showed 0 on an approved order).
	s.recomputeAfterPricing(tenantID, []uuid.UUID{row.ID})
	out := campaignJSON(row.ID, row.TenantID, row.ProjectID, row.Name, row.Slug, row.Status, row.DestinationUrl, row.Eligibility, row.Commission, row.ConversionCap)
	out["content"] = strings.TrimSpace(body.Content)
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) rotatePostbackToken(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "postback", "postback.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetCampaign(r.Context(), dbgen.GetCampaignParams{ID: id, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	token, hash, err := newPostbackToken()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.q.RotateCampaignToken(r.Context(), dbgen.RotateCampaignTokenParams{ID: id, TenantID: tenantID, PostbackTokenHash: hash}); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.keepPostbackToken(r.Context(), tenantID, id, token)
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "postback_token": token})
}

func (s *Server) createPublisher(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "publishers", "publishers.manage") {
		return
	}
	var body struct {
		Name        string `json:"name"`
		Email       string `json:"email"`
		GroupCode   string `json:"group_code"`
		PostbackURL string `json:"postback_url"`
		RoleID      string `json:"role_id"`    // the login account's role
		ManagerID   string `json:"manager_id"` // optional TeamLead / AM who manages them
		Password    string `json:"password"`   // optional; empty sends an invitation email instead
		// The advertiser a user with the role Advertiser belongs to (advertiser_role.go).
		AdvertiserID string `json:"advertiser_id"`
		// Employee code from the old system (RD…), kept so partner orders carrying it are assigned to them.
		MemberCode string `json:"member_code"`
		memberProfile
	}
	if err := platformhttp.Decode(r, &body); err != nil || strings.TrimSpace(body.Name) == "" || !strings.Contains(body.Email, "@") {
		badRequest(w, r, "name and email are required")
		return
	}
	ctx := r.Context()
	tenantID, _ := platformhttp.TenantID(ctx)
	roleID, err := uuid.Parse(body.RoleID)
	if err != nil {
		badRequest(w, r, "role is required")
		return
	}
	role, err := s.lite.GetRole(ctx, roleID, tenantID)
	if err != nil {
		badRequest(w, r, "unknown role")
		return
	}
	var roleCode string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT code FROM roles WHERE id = ?`, role.ID.String()).Scan(&roleCode)
	if roleCode != "publisher" && !s.can(r, "rbac.manage") {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "only people who manage permissions can give this role")
		return
	}
	managerID, err := s.checkManager(ctx, tenantID, roleCode, body.ManagerID)
	if err != nil {
		badRequest(w, r, "manager does not fit this role")
		return
	}
	advertiser, msg := s.checkMemberAdvertiser(ctx, tenantID, roleCode, body.AdvertiserID)
	if msg != "" {
		badRequest(w, r, msg)
		return
	}
	memberCode := ""
	if strings.TrimSpace(body.MemberCode) != "" {
		if !s.can(r, "rbac.manage") {
			platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "only people who manage permissions can set an employee code")
			return
		}
		if memberCode, err = normalMemberCode(body.MemberCode); err != nil {
			badRequest(w, r, err.Error())
			return
		}
		if s.lite.memberCodeTaken(ctx, tenantID, memberCode, uuid.Nil) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "Mã NV "+memberCode+" đã có người dùng")
			return
		}
	}
	manager := ""
	if managerID != uuid.Nil {
		manager = managerID.String()
	}
	group, msg := s.memberGroupFor(ctx, tenantID, body.GroupCode)
	if msg != "" {
		badRequest(w, r, msg)
		return
	}
	if manager == "" {
		if d := s.defaultManager(r, tenantID, roleCode, group); d != uuid.Nil {
			manager = d.String()
		}
	}
	body.GroupCode = group.Code
	if body.Password != "" && (len(body.Password) < 8 || len(body.Password) > 200) {
		badRequest(w, r, "password must be 8 to 200 characters")
		return
	}
	body.normalize()
	if msg := body.invalid(); msg != "" {
		badRequest(w, r, msg)
		return
	}
	if body.PostbackURL != "" && !httpURL(body.PostbackURL) {
		badRequest(w, r, "postback_url must be http(s)")
		return
	}
	row, err := s.q.CreatePublisher(ctx, dbgen.CreatePublisherParams{
		TenantID: tenantID, Name: strings.TrimSpace(body.Name), Email: platformhttp.NormalizeEmail(body.Email),
		Status: "pending", GroupCode: strings.TrimSpace(body.GroupCode), PostbackUrl: body.PostbackURL,
	})
	if conflict(err) {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "publisher email exists")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.saveMemberProfile(r.Context(), row.ID, body.memberProfile); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := s.lite.setMemberAdvertiser(ctx, tenantID, row.ID, advertiser); err != nil {
		writeInternal(w, r, err)
		return
	}
	// Someone moved from the old system with no password typed gets "Tài khoản đã được khởi tạo" with a first
	// password instead of the invitation link (owner, 2026-10-03).
	welcome := ""
	if memberCode != "" && body.Password == "" {
		if welcome, err = firstPassword(); err != nil {
			writeInternal(w, r, err)
			return
		}
		body.Password = welcome
	}
	account, err := s.createPublisherAccount(ctx, tenantID, row.Name, row.Email, body.Password, roleID, manager, body.memberProfile)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if memberCode != "" && account["created"] {
		if err := s.setMemberCodeByEmail(ctx, tenantID, row.Email, memberCode); err != nil {
			writeInternal(w, r, err)
			return
		}
		if welcome != "" {
			account["welcomed"] = s.sendWelcome(ctx, row.Email, row.Name, memberCode, welcome, false) == nil
		}
		account["orders_assigned"] = s.assignByMemberCode(ctx, tenantID) > 0
	}
	if account["created"] {
		s.notifyMemberCreated(ctx, tenantID, row.Email, row.Name, roleID)
	}
	out := publisherJSON(row)
	applyProfile(out, body.memberProfile)
	out["account"] = account
	platformhttp.WriteData(w, http.StatusCreated, out)
}

// createPublisherAccount gives a new member a login with the chosen role. With no password it mails an
// invitation to set one. If the email already has an account nothing is changed.
func (s *Server) createPublisherAccount(ctx context.Context, tenant uuid.UUID, name, email, password string, role uuid.UUID, manager string, p memberProfile) (map[string]bool, error) {
	invite := password == ""
	if invite {
		var secret [32]byte
		if _, err := rand.Read(secret[:]); err != nil {
			return nil, err
		}
		password = hex.EncodeToString(secret[:])
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return nil, err
	}
	profile := &accountProfile{
		Phone: p.Phone, IDNumber: p.IDNumber, DateOfBirth: p.DateOfBirth, IDIssueDate: p.IDIssueDate, IDIssuePlace: p.IDIssuePlace,
		Address: p.Address, TaxCode: p.TaxCode, BankName: p.BankName, BankAccountNumber: p.BankAccountNumber, BankAccountName: p.BankAccountName,
	}
	user, err := s.createMemberAccount(ctx, newMember{
		Tenant: tenant, Email: email, Name: name, PasswordHash: hash, Manager: manager, Source: "member.create", RoleID: role, Profile: profile,
	})
	if errors.Is(err, errAccountExists) {
		return map[string]bool{"created": false, "existed": true}, nil
	}
	if err != nil {
		return nil, err
	}
	sent := false
	if invite {
		sent = s.sendInvite(ctx, user.ID, email, name) == nil
	}
	return map[string]bool{"created": true, "invited": sent}, nil
}

func (s *Server) getPublisher(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "publishers", "publishers.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: id, TenantID: tenantID})
	if isNotFound(err) || (err == nil && !s.dataScope(r).Publisher(row.ID)) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := publisherJSON(row)
	profiles, err := s.memberProfiles(r.Context(), []uuid.UUID{row.ID})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	applyProfile(out, profiles[row.ID])
	out["account"] = s.publisherAccount(r.Context(), tenantID, row.ID, row.Email)
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) listPublishers(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "publishers", "publishers.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	all, err := s.q.ListPublishers(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	scope := s.dataScope(r)
	rows := all[:0]
	for _, row := range all {
		if scope.Publisher(row.ID) {
			rows = append(rows, row)
		}
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	profiles, err := s.memberProfiles(r.Context(), ids)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		item := publisherJSON(row)
		applyProfile(item, profiles[row.ID])
		out = append(out, item)
	}
	s.enrichMembers(r.Context(), tenantID, rows, out)
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) updatePublisher(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "publishers", "publishers.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if !s.dataScope(r).Publisher(id) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	var body struct {
		Name        string    `json:"name"`
		Status      string    `json:"status"`
		GroupCode   string    `json:"group_code"`
		PostbackURL string    `json:"postback_url"`
		Email       *string   `json:"email"`      // nil leaves the email alone
		RoleID      *string   `json:"role_id"`    // nil leaves the login's role alone
		ManagerID   *string   `json:"manager_id"` // nil leaves the manager alone, "" removes it
		Leads       *[]string `json:"leads"`      // group ids the member heads; nil leaves them alone
		// The advertiser of a user with the role Advertiser; nil keeps the current one.
		AdvertiserID *string `json:"advertiser_id"`
		memberProfile
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.Status != "pending" && body.Status != "approved" && body.Status != "disabled" {
		badRequest(w, r, "invalid status")
		return
	}
	if body.PostbackURL != "" && !httpURL(body.PostbackURL) {
		badRequest(w, r, "postback_url must be http(s)")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	group, msg := s.memberGroupFor(r.Context(), tenantID, body.GroupCode)
	if msg != "" {
		// A code typed before groups existed may stay as it is; only new codes must name a real group.
		current, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: id, TenantID: tenantID})
		if err != nil || !strings.EqualFold(strings.TrimSpace(current.GroupCode), strings.TrimSpace(body.GroupCode)) {
			badRequest(w, r, msg)
			return
		}
	} else {
		body.GroupCode = group.Code
	}
	// Role Advertiser needs its advertiser; checked before anything is changed.
	var advertiser string
	{
		current, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: id, TenantID: tenantID})
		if err != nil {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
			return
		}
		targetCode := s.memberRoleCodeByEmail(r.Context(), tenantID, current.Email)
		if body.RoleID != nil {
			if rid, err := uuid.Parse(*body.RoleID); err == nil {
				_ = s.lite.db.QueryRowContext(r.Context(), `SELECT code FROM roles WHERE id = ? AND tenant_id = ?`, rid.String(), tenantID.String()).Scan(&targetCode)
			}
		}
		wanted := s.lite.memberAdvertiser(r.Context(), tenantID, id)
		if body.AdvertiserID != nil {
			wanted = *body.AdvertiserID
		}
		if advertiser, msg = s.checkMemberAdvertiser(r.Context(), tenantID, targetCode, wanted); msg != "" {
			badRequest(w, r, msg)
			return
		}
	}
	if body.Email != nil {
		current, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: id, TenantID: tenantID})
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
			return
		}
		if err != nil {
			writeInternal(w, r, err)
			return
		}
		next, ok := validSignupEmail(*body.Email)
		if !ok {
			badRequest(w, r, "email is invalid")
			return
		}
		if next != current.Email {
			if code, msg := s.changeMemberEmail(r, tenantID, id, current.Email, next); msg != "" {
				platformhttp.WriteError(w, r, code, "email", msg)
				return
			}
		}
	}
	row, err := s.q.UpdatePublisher(r.Context(), dbgen.UpdatePublisherParams{
		ID: id, TenantID: tenantID, Name: strings.TrimSpace(body.Name), Status: body.Status,
		GroupCode: strings.TrimSpace(body.GroupCode), PostbackUrl: body.PostbackURL,
	})
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	body.normalize()
	if msg := body.invalid(); msg != "" {
		badRequest(w, r, msg)
		return
	}
	if err := s.saveMemberProfile(r.Context(), row.ID, body.memberProfile); err != nil {
		writeInternal(w, r, err)
		return
	}
	out := publisherJSON(row)
	profiles, err := s.memberProfiles(r.Context(), []uuid.UUID{row.ID})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	applyProfile(out, profiles[row.ID])
	if body.RoleID != nil || body.ManagerID != nil {
		if code, msg := s.updatePublisherAccount(r, tenantID, row, body.RoleID, body.ManagerID, profiles[row.ID]); msg != "" {
			platformhttp.WriteError(w, r, code, "account", msg)
			return
		}
	}
	if body.Leads != nil {
		if code, msg := s.setLeadGroups(r, tenantID, row, *body.Leads); msg != "" {
			platformhttp.WriteError(w, r, code, "leads", msg)
			return
		}
	}
	if err := s.lite.setMemberAdvertiser(r.Context(), tenantID, row.ID, advertiser); err != nil {
		writeInternal(w, r, err)
		return
	}
	out["account"] = s.publisherAccount(r.Context(), tenantID, row.ID, row.Email)
	platformhttp.WriteData(w, http.StatusOK, out)
}

// memberGroupFor resolves a member's group code ("" = none) to a known channel or team.
func (s *Server) memberGroupFor(ctx context.Context, tenant uuid.UUID, code string) (memberGroup, string) {
	code = strings.TrimSpace(code)
	if code == "" {
		return memberGroup{}, ""
	}
	g, ok, err := s.lite.Group(ctx, tenant, strings.ToUpper(code))
	if err != nil || !ok {
		return memberGroup{}, "group not found, create it under Nhóm first"
	}
	return g, ""
}

// publisherAccount describes the login that belongs to a member (matched by email), or nil when none.
func (s *Server) publisherAccount(ctx context.Context, tenant, publisher uuid.UUID, email string) any {
	var member uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND u.email = $2`, tenant, email).Scan(&member)
	if err != nil {
		return nil
	}
	var roleID string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT role_id FROM user_roles WHERE tenant_user_id = ? LIMIT 1`, member.String()).Scan(&roleID)
	managers, _ := s.lite.Managers(ctx, tenant)
	mgr := ""
	if m, ok := managers[member]; ok {
		mgr = m.String()
	}
	return map[string]any{"member_id": member.String(), "role_id": roleID, "role_code": s.lite.memberRoleCode(ctx, member), "manager_id": mgr, "leads": s.lite.groupsHeadedBy(ctx, tenant, member),
		"advertiser_id": s.lite.memberAdvertiser(ctx, tenant, publisher)}
}

// groupsHeadedBy lists the channels, regions and teams a member is the head of (HOD, AM, TeamLead).
func (l *liteDB) groupsHeadedBy(ctx context.Context, tenant, member uuid.UUID) []memberGroup {
	out := []memberGroup{}
	all, err := l.Groups(ctx, tenant)
	if err != nil {
		return out
	}
	for _, g := range all {
		if g.ManagerID == member.String() {
			out = append(out, g)
		}
	}
	return out
}

// setLeadGroups makes a member the head of exactly the groups in want (group ids) and of no others. A group has
// one head, so taking a group over replaces its previous head. The role must fit the kind (a TeamLead runs
// teams, an AM regions, a HOD channels), and whoever is changing it must be allowed to manage that group. The
// sales line follows: the head reports to the head of the group above, and the heads of groups below report to them.
func (s *Server) setLeadGroups(r *http.Request, tenant uuid.UUID, row dbgen.Publisher, want []string) (int, string) {
	ctx := r.Context()
	var member uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND u.email = $2`, tenant, row.Email).Scan(&member); err != nil {
		if len(want) == 0 {
			return 0, ""
		}
		return http.StatusBadRequest, "this member has no login yet — give them a role first"
	}
	groups, err := s.lite.Groups(ctx, tenant)
	if err != nil {
		return http.StatusInternalServerError, "could not read the groups"
	}
	wantSet := map[string]bool{}
	for _, id := range want {
		found := false
		for _, g := range groups {
			if g.ID == id || g.Code == id {
				wantSet[g.ID], found = true, true
			}
		}
		if !found {
			return http.StatusBadRequest, "group not found"
		}
	}
	role := s.lite.memberRoleCode(ctx, member)
	me := member.String()
	for _, g := range groups {
		isHead := g.ManagerID == me
		switch {
		case wantSet[g.ID] && !isHead:
			if groupKinds[g.Kind].role != role {
				return http.StatusBadRequest, "a " + role + " cannot run a " + g.Kind + " (a channel needs a HOD, a region an AM, a team a TeamLead)"
			}
			if !s.mayManageGroup(r, tenant, g) {
				return http.StatusForbidden, "you can only manage groups inside the ones you run"
			}
			if _, err := s.lite.db.ExecContext(ctx, `UPDATE member_group SET manager_member_id = ? WHERE id = ?`, me, g.ID); err != nil {
				return http.StatusInternalServerError, "could not save the group"
			}
			g.ManagerID = me
		case !wantSet[g.ID] && isHead:
			if !s.mayManageGroup(r, tenant, g) {
				return http.StatusForbidden, "you can only manage groups inside the ones you run"
			}
			if _, err := s.lite.db.ExecContext(ctx, `UPDATE member_group SET manager_member_id = '' WHERE id = ?`, g.ID); err != nil {
				return http.StatusInternalServerError, "could not save the group"
			}
		}
	}
	return 0, ""
}

// updatePublisherAccount applies a role and/or manager change to the member's login, creating the login
// (with an invitation email) when there is none yet. It returns an HTTP status and message on refusal.
func (s *Server) updatePublisherAccount(r *http.Request, tenant uuid.UUID, row dbgen.Publisher, roleIn, managerIn *string, p memberProfile) (int, string) {
	ctx := r.Context()
	var member, user uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT tu.id, u.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND u.email = $2`, tenant, row.Email).Scan(&member, &user)
	hasAccount := err == nil
	currentCode := ""
	if hasAccount {
		currentCode = s.lite.memberRoleCode(ctx, member)
	}
	roleCode := currentCode
	var roleID uuid.UUID
	if roleIn != nil {
		roleID, err = uuid.Parse(*roleIn)
		if err != nil {
			return http.StatusBadRequest, "role is required"
		}
		role, err := s.lite.GetRole(ctx, roleID, tenant)
		if err != nil {
			return http.StatusBadRequest, "unknown role"
		}
		_ = s.lite.db.QueryRowContext(ctx, `SELECT code FROM roles WHERE id = ?`, role.ID.String()).Scan(&roleCode)
		if roleCode != currentCode && roleCode != "publisher" && !s.can(r, "rbac.manage") {
			return http.StatusForbidden, "only people who manage permissions can give this role"
		}
		if currentCode == "admin" && roleCode != "admin" {
			var admins int
			_ = s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM user_roles ur JOIN roles r ON r.id = ur.role_id WHERE r.tenant_id = ? AND r.code = 'admin'`, tenant.String()).Scan(&admins)
			if admins <= 1 {
				return http.StatusConflict, "cannot remove the last admin"
			}
		}
	}
	manager := ""
	if managerIn != nil {
		mid, err := s.checkManager(ctx, tenant, roleCode, *managerIn)
		if err != nil {
			return http.StatusBadRequest, "manager does not fit this role"
		}
		if mid != uuid.Nil {
			manager = mid.String()
		}
	}
	if !hasAccount {
		if roleIn == nil {
			return http.StatusBadRequest, "role is required"
		}
		if manager == "" {
			if d := s.defaultManager(r, tenant, roleCode, memberGroup{}); d != uuid.Nil {
				manager = d.String()
			}
		}
		account, err := s.createPublisherAccount(ctx, tenant, row.Name, row.Email, "", roleID, manager, p)
		if err != nil {
			return http.StatusInternalServerError, "could not create the login"
		}
		if account["created"] {
			s.notifyMemberCreated(ctx, tenant, row.Email, row.Name, roleID)
		}
		return 0, ""
	}
	if roleIn != nil && roleCode != currentCode {
		if _, err := s.lite.db.ExecContext(ctx, `DELETE FROM user_roles WHERE tenant_user_id = ?`, member.String()); err != nil {
			return http.StatusInternalServerError, "could not change the role"
		}
		if err := s.lite.AssignRole(ctx, member, roleID); err != nil {
			return http.StatusInternalServerError, "could not change the role"
		}
	}
	// Only an Admin takes someone out of their line; a TeamLead / AM saving a form whose manager list came back
	// empty must not leave the member with nobody (owner, 2026-10-28: "mất luôn TL lẫn AM").
	if managerIn != nil && manager == "" && !s.can(r, "members.manage") {
		managerIn = nil
	}
	switch {
	case managerIn != nil && manager == "":
		_ = s.lite.ClearManager(ctx, member)
	case managerIn != nil:
		_ = s.lite.SetManager(ctx, tenant, member, uuid.MustParse(manager), "admin")
	case roleCode != currentCode:
		_ = s.lite.ClearManager(ctx, member) // a new level needs a manager from the level above it
	}
	_, _ = s.pool.Exec(ctx, `UPDATE users SET display_name = $1, updated_at = now() WHERE id = $2`, row.Name, user)
	if acc, _, err := s.lite.Account(ctx, user); err == nil {
		acc.DisplayName = row.Name
		copyIfSet := func(dst *string, src string) {
			if src != "" {
				*dst = src
			}
		}
		copyIfSet(&acc.Phone, p.Phone)
		copyIfSet(&acc.IDNumber, p.IDNumber)
		copyIfSet(&acc.DateOfBirth, p.DateOfBirth)
		copyIfSet(&acc.IDIssueDate, p.IDIssueDate)
		copyIfSet(&acc.IDIssuePlace, p.IDIssuePlace)
		copyIfSet(&acc.Address, p.Address)
		copyIfSet(&acc.TaxCode, p.TaxCode)
		copyIfSet(&acc.BankName, p.BankName)
		copyIfSet(&acc.BankAccountNumber, p.BankAccountNumber)
		copyIfSet(&acc.BankAccountName, p.BankAccountName)
		_ = s.lite.SaveAccount(ctx, user, acc)
	}
	actor, _ := platformhttp.UserID(ctx)
	_ = s.q.InsertTenantAudit(ctx, dbgen.InsertTenantAuditParams{
		TenantID: tenant, ActorUserID: pgUUID(actor), Action: "member.update", Target: member.String(), Metadata: "{}", RequestID: platformhttp.RequestID(ctx),
	})
	return 0, ""
}

func (s *Server) upsertMembership(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.manage") {
		return
	}
	campaignID, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		PublisherID uuid.UUID `json:"publisher_id"`
		Status      string    `json:"status"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	switch body.Status {
	case "invited", "pending", "approved", "rejected", "disabled":
	default:
		badRequest(w, r, "invalid membership status")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetCampaign(r.Context(), dbgen.GetCampaignParams{ID: campaignID, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	if _, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: body.PublisherID, TenantID: tenantID}); isNotFound(err) {
		badRequest(w, r, "publisher is not in this tenant")
		return
	}
	row, err := s.q.UpsertMembership(r.Context(), dbgen.UpsertMembershipParams{
		TenantID: tenantID, CampaignID: campaignID, PublisherID: body.PublisherID, Status: body.Status,
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if row.Status == "approved" || row.Status == "rejected" {
		if u, name := s.userOfPublisher(r.Context(), tenantID, body.PublisherID); u != uuid.Nil {
			key := map[string]string{"approved": "join_approved", "rejected": "join_rejected"}[row.Status]
			s.notifyUsers(tenantID, key, []uuid.UUID{u}, map[string]string{"chien_dich": s.campaignLabel(r.Context(), tenantID, campaignID), "ten": name, "link": s.appBase(r) + "/campaigns/" + campaignID.String()})
		}
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": row.ID, "status": row.Status, "publisher_id": row.PublisherID})
}

func (s *Server) listMemberships(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.read") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if s.campaignHiddenFrom(r, id) { // hidden from HUB (owner, 2026-12-02)
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListMemberships(r.Context(), dbgen.ListMembershipsParams{TenantID: tenantID, CampaignID: id})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "publisher_id": row.PublisherID, "status": row.Status})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

type campaignBody struct {
	ProjectID      uuid.UUID       `json:"project_id"`
	Name           string          `json:"name"`
	Slug           string          `json:"slug"`
	Status         string          `json:"status"`
	DestinationURL string          `json:"destination_url"`
	Eligibility    string          `json:"eligibility"`
	Commission     json.RawMessage `json:"commission"`
	StartsAt       *string         `json:"starts_at"`
	EndsAt         *string         `json:"ends_at"`
	ConversionCap  int64           `json:"conversion_cap"`
	Content        string          `json:"content"`
}

// campaignCodeRE: the campaign's own code (owner, 2026-10-02), set when it is created and used in its address
// (/campaigns/TINVAY, /partner/projects/TINVAY) instead of the system id. Stored in campaigns.slug, upper case,
// unique per unit regardless of case.
var campaignCodeRE = regexp.MustCompile(`^[A-Z0-9](?:[A-Z0-9_-]{0,38}[A-Z0-9])?$`)

func campaignCode(raw string) string { return strings.ToUpper(strings.TrimSpace(raw)) }

func (b campaignBody) validated() (commission.Spec, string, *time.Time, *time.Time, error) {
	if strings.TrimSpace(b.Name) == "" {
		return commission.Spec{}, "", nil, nil, errString("name and slug are required")
	}
	if !campaignCodeRE.MatchString(campaignCode(b.Slug)) {
		return commission.Spec{}, "", nil, nil, errString("Mã chiến dịch chỉ gồm chữ không dấu, số, - hoặc _ (tối đa 40 ký tự)")
	}
	switch b.Status {
	case "draft", "active", "paused", "ended", "archived":
	default:
		return commission.Spec{}, "", nil, nil, errString("invalid campaign status")
	}
	if b.Eligibility == "" {
		b.Eligibility = "approval"
	}
	if b.Eligibility != "open" && b.Eligibility != "approval" {
		return commission.Spec{}, "", nil, nil, errString("invalid eligibility")
	}
	if !httpURL(b.DestinationURL) {
		return commission.Spec{}, "", nil, nil, errString("destination_url must be http(s)")
	}
	spec, err := commission.Parse(string(b.Commission))
	if err != nil {
		return commission.Spec{}, "", nil, nil, errString("invalid commission")
	}
	starts, err := optTime(b.StartsAt)
	if err != nil {
		return commission.Spec{}, "", nil, nil, err
	}
	ends, err := optTime(b.EndsAt)
	if err != nil {
		return commission.Spec{}, "", nil, nil, err
	}
	if b.ConversionCap < 0 {
		return commission.Spec{}, "", nil, nil, errString("invalid cap")
	}
	return spec, b.DestinationURL, starts, ends, nil
}

func optTime(raw *string) (*time.Time, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, *raw)
	if err != nil {
		return nil, errString("timestamps must be RFC3339")
	}
	return &t, nil
}

func newPostbackToken() (string, []byte, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", nil, err
	}
	token := "pb_" + hex.EncodeToString(b[:])
	sum := sha256.Sum256([]byte(token))
	return token, sum[:], nil
}

func httpURL(raw string) bool {
	u, err := url.ParseRequestURI(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		badRequest(w, r, "invalid id")
		return uuid.Nil, false
	}
	return id, true
}

func advertiserJSON(row dbgen.Advertiser) map[string]any {
	return map[string]any{"id": row.ID, "name": row.Name, "status": row.Status, "integration_status": row.IntegrationStatus, "connection": json.RawMessage(row.Connection)}
}

func projectJSON(row dbgen.Project) map[string]any {
	return map[string]any{"id": row.ID, "advertiser_id": row.AdvertiserID, "name": row.Name, "status": row.Status}
}

func publisherJSON(row dbgen.Publisher) map[string]any {
	return map[string]any{"id": row.ID, "name": row.Name, "email": row.Email, "status": row.Status, "group_code": row.GroupCode, "postback_url": row.PostbackUrl}
}

func campaignJSON(id, tenant, project uuid.UUID, name, slug, status, dest, eligibility, commissionSpec string, cap int64) map[string]any {
	return map[string]any{
		"id": id, "project_id": project, "name": name, "slug": slug, "status": status,
		"destination_url": dest, "eligibility": eligibility, "commission": json.RawMessage(commissionSpec),
		"conversion_cap": cap, "tenant_id": tenant,
	}
}

func (s *Server) campaignCodeTaken(ctx context.Context, tenant uuid.UUID, code string, except uuid.UUID) bool {
	var taken bool
	_ = s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM campaigns WHERE tenant_id = $1 AND upper(slug) = $2 AND id <> $3)`, tenant, code, except).Scan(&taken)
	return taken
}

// GET /campaigns/code/{code} — {id, project_id, code}: opens a campaign or project by its code.
func (s *Server) campaignByCode(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "campaigns", "campaigns.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	code := campaignCode(chi.URLParam(r, "code"))
	var id, project uuid.UUID
	var slug string
	err := s.pool.QueryRow(r.Context(), `SELECT id, project_id, slug FROM campaigns WHERE tenant_id = $1 AND upper(slug) = $2`, tenantID, code).Scan(&id, &project, &slug)
	if isNotFound(err) || (err == nil && s.campaignHiddenFrom(r, id)) { // hidden from HUB (owner, 2026-12-02)
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": id, "project_id": project, "code": slug})
}

// memberRoleCodeByEmail: the role code of the login that belongs to a member record, or "".
func (s *Server) memberRoleCodeByEmail(ctx context.Context, tenant uuid.UUID, email string) string {
	var member uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tu.id FROM tenant_users tu JOIN users u ON u.id = tu.user_id WHERE tu.tenant_id = $1 AND u.email = $2`, tenant, email).Scan(&member); err != nil {
		return ""
	}
	return s.lite.memberRoleCode(ctx, member)
}
