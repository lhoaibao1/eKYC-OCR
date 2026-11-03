package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/3rdvn/affiliate-saas/backend/internal/instance"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/3rdvn/affiliate-saas/backend/internal/release"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

type instanceBody struct {
	LicenseID      string `json:"license_id"`
	APILicenseID   string `json:"api_license_id"`
	Domain         string `json:"domain"`
	CurrentVersion string `json:"current_version"`
	Version        string `json:"version"`
	Channel        string `json:"channel"`
	TenantID       string `json:"tenant_id"` // ignored; ownership comes from the license and API license
}

func (b instanceBody) reportedVersion() string {
	if v := strings.TrimSpace(b.CurrentVersion); v != "" {
		return v
	}
	return strings.TrimSpace(b.Version)
}

func (s *Server) listInstances(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "instances.read") {
		return
	}
	rows, err := s.q.ListHubInstances(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, instanceJSON(dbgen.GetHubInstanceRow(row)))
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) getInstance(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "instances.read") {
		return
	}
	row, ok := s.loadInstance(w, r)
	if !ok {
		return
	}
	platformhttp.WriteData(w, http.StatusOK, instanceJSON(row))
}

func (s *Server) registerInstance(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "instances.write") {
		return
	}
	var body instanceBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	licenseID, licenseErr := uuid.Parse(strings.TrimSpace(body.LicenseID))
	apiID, apiErr := uuid.Parse(strings.TrimSpace(body.APILicenseID))
	version := body.reportedVersion()
	if licenseErr != nil || apiErr != nil || version == "" || strings.TrimSpace(body.Domain) == "" {
		badRequest(w, r, "license_id, api_license_id, domain, and current_version are required")
		return
	}
	if err := release.Parse(version); err != nil {
		badRequest(w, r, release.ErrVersion.Error())
		return
	}
	channel := strings.TrimSpace(body.Channel)
	if !release.ValidChannel(channel) {
		badRequest(w, r, release.ErrChannel.Error())
		return
	}
	domain, err := instance.NormalizeDomain(body.Domain)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	lic, api, ok := s.ownedInstall(w, r, licenseID, apiID)
	if !ok {
		return
	}
	if api.Status != "active" {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "api license is not active")
		return
	}
	id, err := s.q.CreateHubInstance(r.Context(), dbgen.CreateHubInstanceParams{
		TenantID: lic.TenantID, LicenseID: lic.ID, ApiLicenseID: api.ID,
		Domain: domain, CurrentVersion: version, Channel: channel,
	})
	if err != nil {
		s.writeInstanceStoreErr(w, r, err)
		return
	}
	if err := s.auditPlatformMeta(r, "instance.register", id.String(), auditJSON(nil, map[string]string{
		"tenant_id": lic.TenantID.String(), "license_id": lic.ID.String(), "api_license_id": api.ID.String(),
		"domain": domain, "current_version": version, "channel": channel, "status": instance.Active,
	})); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeInstance(w, r, id, http.StatusCreated)
}

func (s *Server) registerInstallation(w http.ResponseWriter, r *http.Request) {
	api, ok := s.authenticateInstallation(w, r)
	if !ok {
		return
	}
	var body instanceBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	licenseID, licenseErr := uuid.Parse(strings.TrimSpace(body.LicenseID))
	version := body.reportedVersion()
	if licenseErr != nil || version == "" || strings.TrimSpace(body.Domain) == "" {
		badRequest(w, r, "license_id, domain, and current_version are required")
		return
	}
	if err := release.Parse(version); err != nil {
		badRequest(w, r, release.ErrVersion.Error())
		return
	}
	channel, err := instance.InstallationChannel(body.Channel)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	domain, err := instance.NormalizeDomain(body.Domain)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	lic, ok := s.loadLicenseForInstall(w, r, licenseID, api.TenantID)
	if !ok {
		return
	}
	id, err := s.q.CreateHubInstance(r.Context(), dbgen.CreateHubInstanceParams{
		TenantID: lic.TenantID, LicenseID: lic.ID, ApiLicenseID: api.ID,
		Domain: domain, CurrentVersion: version, Channel: channel,
	})
	if err != nil {
		s.writeInstanceStoreErr(w, r, err)
		return
	}
	if err := s.auditPlatformMeta(r, "instance.register", id.String(), auditJSON(nil, map[string]string{
		"tenant_id": lic.TenantID.String(), "license_id": lic.ID.String(), "api_license_id": api.ID.String(),
		"domain": domain, "current_version": version, "channel": channel, "status": instance.Active,
	})); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeInstance(w, r, id, http.StatusCreated)
}

func (s *Server) placeInstance(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "instances.write") {
		return
	}
	row, ok := s.loadInstance(w, r)
	if !ok {
		return
	}
	if row.Status == instance.Revoked {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "instance is revoked")
		return
	}
	var body instanceBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if strings.TrimSpace(body.Domain) == "" {
		badRequest(w, r, "domain is required")
		return
	}
	domain, err := instance.NormalizeDomain(body.Domain)
	if err != nil {
		badRequest(w, r, err.Error())
		return
	}
	channel := row.Channel
	if strings.TrimSpace(body.Channel) != "" {
		channel = strings.TrimSpace(body.Channel)
		if !release.ValidChannel(channel) {
			badRequest(w, r, release.ErrChannel.Error())
			return
		}
	}
	id, err := s.q.SetHubInstancePlacement(r.Context(), dbgen.SetHubInstancePlacementParams{
		Domain: domain, Channel: channel, ID: row.ID,
	})
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "instance is revoked")
			return
		}
		s.writeInstanceStoreErr(w, r, err)
		return
	}
	if err := s.auditPlatformMeta(r, "instance.place", id.String(), auditJSON(
		map[string]string{"domain": row.Domain, "channel": row.Channel},
		map[string]string{"domain": domain, "channel": channel},
	)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeInstance(w, r, id, http.StatusOK)
}

func (s *Server) setInstanceVersion(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "instances.write") {
		return
	}
	row, ok := s.loadInstance(w, r)
	if !ok {
		return
	}
	s.applyVersion(w, r, row, "")
}

func (s *Server) reportInstallationVersion(w http.ResponseWriter, r *http.Request) {
	api, ok := s.authenticateInstallation(w, r)
	if !ok {
		return
	}
	row, ok := s.loadInstanceByAPI(w, r, api.ID)
	if !ok {
		return
	}
	s.applyVersion(w, r, row, api.ID.String())
}

func (s *Server) applyVersion(w http.ResponseWriter, r *http.Request, row dbgen.GetHubInstanceRow, apiLicenseID string) {
	if row.Status != instance.Active {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "instance is not active")
		return
	}
	var body instanceBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	version := body.reportedVersion()
	if version == "" {
		badRequest(w, r, "current_version is required")
		return
	}
	if err := release.Parse(version); err != nil {
		badRequest(w, r, release.ErrVersion.Error())
		return
	}
	id, err := s.q.SetHubInstanceVersion(r.Context(), dbgen.SetHubInstanceVersionParams{CurrentVersion: version, ID: row.ID})
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "instance is not active")
			return
		}
		writeInternal(w, r, err)
		return
	}
	after := map[string]string{"current_version": version, "channel": row.Channel}
	if apiLicenseID != "" {
		after["api_license_id"] = apiLicenseID
	}
	if err := s.auditPlatformMeta(r, "instance.version", id.String(), auditJSON(
		map[string]string{"current_version": row.CurrentVersion, "channel": row.Channel}, after,
	)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeInstance(w, r, id, http.StatusOK)
}

func (s *Server) heartbeatInstance(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "instances.write") {
		return
	}
	row, ok := s.loadInstance(w, r)
	if !ok {
		return
	}
	s.touchInstance(w, r, row)
}

func (s *Server) heartbeatInstallation(w http.ResponseWriter, r *http.Request) {
	api, ok := s.authenticateInstallation(w, r)
	if !ok {
		return
	}
	row, ok := s.loadInstanceByAPI(w, r, api.ID)
	if !ok {
		return
	}
	s.touchInstance(w, r, row)
}

func (s *Server) touchInstance(w http.ResponseWriter, r *http.Request, row dbgen.GetHubInstanceRow) {
	if row.Status != instance.Active {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "instance is not active")
		return
	}
	id, err := s.q.TouchHubInstance(r.Context(), row.ID)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "instance is not active")
			return
		}
		writeInternal(w, r, err)
		return
	}
	s.writeInstance(w, r, id, http.StatusOK)
}

func (s *Server) suspendInstance(w http.ResponseWriter, r *http.Request) {
	s.moveInstance(w, r, instance.Suspended, "instance.suspend")
}

func (s *Server) revokeInstance(w http.ResponseWriter, r *http.Request) {
	s.moveInstance(w, r, instance.Revoked, "instance.revoke")
}

func (s *Server) moveInstance(w http.ResponseWriter, r *http.Request, to, action string) {
	if !s.requireAction(w, r, "instances.write") {
		return
	}
	row, ok := s.loadInstance(w, r)
	if !ok {
		return
	}
	if err := instance.Next(row.Status, to); err != nil {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", instance.ErrTransition.Error())
		return
	}
	id, err := s.q.SetHubInstanceStatus(r.Context(), dbgen.SetHubInstanceStatusParams{
		Status: to, ID: row.ID, FromStatus: row.Status,
	})
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", instance.ErrTransition.Error())
			return
		}
		writeInternal(w, r, err)
		return
	}
	if err := s.auditPlatformMeta(r, action, id.String(), auditJSON(
		map[string]string{"status": row.Status},
		map[string]string{"status": to},
	)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeInstance(w, r, id, http.StatusOK)
}

func (s *Server) ownedInstall(w http.ResponseWriter, r *http.Request, licenseID, apiID uuid.UUID) (dbgen.License, dbgen.GetAPILicenseRow, bool) {
	lic, err := s.q.GetLicense(r.Context(), licenseID)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "license not found")
			return dbgen.License{}, dbgen.GetAPILicenseRow{}, false
		}
		writeInternal(w, r, err)
		return dbgen.License{}, dbgen.GetAPILicenseRow{}, false
	}
	api, err := s.q.GetAPILicense(r.Context(), apiID)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "api license not found")
			return dbgen.License{}, dbgen.GetAPILicenseRow{}, false
		}
		writeInternal(w, r, err)
		return dbgen.License{}, dbgen.GetAPILicenseRow{}, false
	}
	if lic.TenantID != api.TenantID {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "license does not match api license")
		return dbgen.License{}, dbgen.GetAPILicenseRow{}, false
	}
	return lic, api, true
}

func (s *Server) loadLicenseForInstall(w http.ResponseWriter, r *http.Request, licenseID, tenantID uuid.UUID) (dbgen.License, bool) {
	lic, err := s.q.GetLicense(r.Context(), licenseID)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "license not found")
			return dbgen.License{}, false
		}
		writeInternal(w, r, err)
		return dbgen.License{}, false
	}
	if lic.TenantID != tenantID {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "license does not match api license")
		return dbgen.License{}, false
	}
	return lic, true
}

func (s *Server) loadInstance(w http.ResponseWriter, r *http.Request) (dbgen.GetHubInstanceRow, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return dbgen.GetHubInstanceRow{}, false
	}
	row, err := s.q.GetHubInstance(r.Context(), id)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "instance not found")
			return dbgen.GetHubInstanceRow{}, false
		}
		writeInternal(w, r, err)
		return dbgen.GetHubInstanceRow{}, false
	}
	return row, true
}

func (s *Server) loadInstanceByAPI(w http.ResponseWriter, r *http.Request, apiID uuid.UUID) (dbgen.GetHubInstanceRow, bool) {
	row, err := s.q.GetHubInstanceByAPILicense(r.Context(), apiID)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "instance not found")
			return dbgen.GetHubInstanceRow{}, false
		}
		writeInternal(w, r, err)
		return dbgen.GetHubInstanceRow{}, false
	}
	return dbgen.GetHubInstanceRow(row), true
}

func (s *Server) writeInstance(w http.ResponseWriter, r *http.Request, id uuid.UUID, status int) {
	row, err := s.q.GetHubInstance(r.Context(), id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, status, instanceJSON(row))
}

func (s *Server) writeInstanceStoreErr(w http.ResponseWriter, r *http.Request, err error) {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		msg := "instance already registered"
		if strings.Contains(pg.ConstraintName, "domain") {
			msg = "domain already registered"
		}
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", msg)
		return
	}
	writeInternal(w, r, err)
}

func instanceJSON(row dbgen.GetHubInstanceRow) map[string]any {
	return map[string]any{
		"id": row.ID, "tenant_id": row.TenantID, "tenant_name": row.TenantName,
		"license_id": row.LicenseID, "license_status": row.LicenseStatus,
		"api_license_id": row.ApiLicenseID, "client_id": row.ClientID,
		"domain": row.Domain, "current_version": row.CurrentVersion, "channel": row.Channel,
		"status": row.Status, "last_seen_at": stamp(row.LastSeenAt),
		"registered_at": stamp(row.RegisteredAt), "updated_at": stamp(row.UpdatedAt),
	}
}
