package server

import (
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/3rdvn/affiliate-saas/backend/internal/policy"
	"github.com/3rdvn/affiliate-saas/backend/internal/release"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

func (s *Server) installationUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	api, ok := s.authenticateInstallation(w, r)
	if !ok {
		return
	}
	row, err := s.q.GetHubInstanceByAPILicense(r.Context(), api.ID)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "instance not found")
			return
		}
		writeInternal(w, r, err)
		return
	}
	s.writeUpdatePolicy(w, r, dbgen.GetHubInstanceRow(row))
}

func (s *Server) instanceUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "instances.read") {
		return
	}
	row, ok := s.loadInstance(w, r)
	if !ok {
		return
	}
	s.writeUpdatePolicy(w, r, row)
}

func (s *Server) writeUpdatePolicy(w http.ResponseWriter, r *http.Request, row dbgen.GetHubInstanceRow) {
	decision, _, err := s.decideFor(r, row)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, policyJSON(decision))
}

func (s *Server) decideFor(r *http.Request, row dbgen.GetHubInstanceRow) (policy.Result, string, error) {
	lic, err := s.q.GetLicense(r.Context(), row.LicenseID)
	if err != nil {
		if isNotFound(err) {
			return policy.Result{}, "", errNotFound("license not found")
		}
		return policy.Result{}, "", err
	}
	ent, err := s.entitlement(r.Context(), lic.ID, lic.PlanID, lic.Status, lic.StartsAt.Time, timePtr(lic.ExpiresAt))
	if err != nil {
		return policy.Result{}, "", err
	}
	published, err := s.q.ListPublishedHubReleases(r.Context())
	if err != nil {
		return policy.Result{}, "", err
	}
	releases := make([]policy.Release, 0, len(published))
	for _, item := range published {
		releases = append(releases, policy.Release{
			Version: item.Version, Channel: item.Channel, Status: item.Status,
			Product: release.Product, Notes: item.ReleaseNotes,
			PublishedAt: publishedTime(item.PublishedAt), RequiredModules: item.RequiredModules,
		})
	}
	decision, err := policy.Decide(policy.Input{
		InstanceID: row.ID.String(), CurrentVersion: row.CurrentVersion, Channel: row.Channel, Status: row.Status,
		LicenseOpen: policy.LicenseOpen(lic.Status, lic.StartsAt.Time, timePtr(lic.ExpiresAt), time.Now()),
		Modules:     ent.Modules, Releases: releases,
	})
	if err != nil {
		return policy.Result{}, "", err
	}
	return decision, lic.Status, nil
}

func policyJSON(d policy.Result) map[string]any {
	out := map[string]any{
		"instance_id": d.InstanceID, "current_version": d.CurrentVersion, "channel": d.Channel,
		"status": d.Status, "update_available": d.UpdateAvailable,
	}
	if d.Denied != "" {
		out["denied"] = d.Denied
	}
	if d.UpdateAvailable && d.Release != nil {
		out["latest_allowed_version"] = d.Release.Version
		published := any(nil)
		if !d.Release.PublishedAt.IsZero() {
			published = d.Release.PublishedAt.UTC().Format(time.RFC3339)
		}
		out["release"] = map[string]any{
			"version": d.Release.Version, "release_notes": d.Release.Notes, "published_at": published,
		}
	}
	return out
}

func publishedTime(ts pgtype.Timestamptz) time.Time {
	if !ts.Valid {
		return time.Time{}
	}
	return ts.Time
}
