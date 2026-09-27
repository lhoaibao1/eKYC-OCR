package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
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
	platformhttp.WriteData(w, http.StatusOK, advertiserJSON(row))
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
	for _, row := range rows {
		out = append(out, advertiserJSON(row))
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
	for _, row := range rows {
		out = append(out, projectJSON(row))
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
	out := campaignJSON(row.ID, row.TenantID, row.ProjectID, row.Name, row.Slug, row.Status, row.DestinationUrl, row.Eligibility, row.Commission, row.ConversionCap)
	out["postback_token"] = token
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
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, campaignJSON(row.ID, row.TenantID, row.ProjectID, row.Name, row.Slug, row.Status, row.DestinationUrl, row.Eligibility, row.Commission, row.ConversionCap))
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
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, campaignJSON(row.ID, row.TenantID, row.ProjectID, row.Name, row.Slug, row.Status, row.DestinationUrl, row.Eligibility, row.Commission, row.ConversionCap))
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
	platformhttp.WriteData(w, http.StatusOK, campaignJSON(row.ID, row.TenantID, row.ProjectID, row.Name, row.Slug, row.Status, row.DestinationUrl, row.Eligibility, row.Commission, row.ConversionCap))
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
	}
	if err := platformhttp.Decode(r, &body); err != nil || strings.TrimSpace(body.Name) == "" || !strings.Contains(body.Email, "@") {
		badRequest(w, r, "name and email are required")
		return
	}
	if body.PostbackURL != "" && !httpURL(body.PostbackURL) {
		badRequest(w, r, "postback_url must be http(s)")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.CreatePublisher(r.Context(), dbgen.CreatePublisherParams{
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
	platformhttp.WriteData(w, http.StatusCreated, publisherJSON(row))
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
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, publisherJSON(row))
}

func (s *Server) listPublishers(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "publishers", "publishers.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListPublishers(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, publisherJSON(row))
	}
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
	var body struct {
		Name        string `json:"name"`
		Status      string `json:"status"`
		GroupCode   string `json:"group_code"`
		PostbackURL string `json:"postback_url"`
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
	platformhttp.WriteData(w, http.StatusOK, publisherJSON(row))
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
}

func (b campaignBody) validated() (commission.Spec, string, *time.Time, *time.Time, error) {
	b.Slug = strings.ToLower(strings.TrimSpace(b.Slug))
	if strings.TrimSpace(b.Name) == "" || !slugRE.MatchString(b.Slug) {
		return commission.Spec{}, "", nil, nil, errString("name and slug are required")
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
