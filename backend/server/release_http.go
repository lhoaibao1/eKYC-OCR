package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/3rdvn/affiliate-saas/backend/internal/release"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

type releaseBody struct {
	Version         string   `json:"version"`
	Channel         string   `json:"channel"`
	ReleaseNotes    string   `json:"release_notes"`
	Compatibility   string   `json:"compatibility"`
	RequiredModules []string `json:"required_modules"`
}

func (s *Server) listReleases(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "releases.read") {
		return
	}
	rows, err := s.q.ListHubReleases(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, releaseJSON(dbgen.GetHubReleaseRow(row)))
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) getRelease(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "releases.read") {
		return
	}
	row, ok := s.loadRelease(w, r)
	if !ok {
		return
	}
	platformhttp.WriteData(w, http.StatusOK, releaseJSON(row))
}

func (s *Server) createRelease(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "releases.write") {
		return
	}
	body, ok := s.readReleaseBody(w, r)
	if !ok {
		return
	}
	actor, _ := platformhttp.UserID(r.Context())
	id, err := s.q.CreateHubRelease(r.Context(), dbgen.CreateHubReleaseParams{
		Version: body.Version, Channel: body.Channel, ReleaseNotes: body.ReleaseNotes,
		Compatibility: body.Compatibility, RequiredModules: body.RequiredModules, CreatedBy: pgUUID(actor),
	})
	if err != nil {
		s.writeReleaseStoreErr(w, r, err)
		return
	}
	if err := s.auditPlatformMeta(r, "release.create", id.String(), auditJSON(map[string]string{}, map[string]string{
		"status": release.Draft, "version": body.Version, "channel": body.Channel,
	})); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeRelease(w, r, id, http.StatusCreated)
}

func (s *Server) updateRelease(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "releases.write") {
		return
	}
	row, ok := s.loadRelease(w, r)
	if !ok {
		return
	}
	if row.Status != release.Draft {
		s.writeReleaseRule(w, r, release.ErrDraftOnly)
		return
	}
	if _, err := s.q.GetHubArtifactByRelease(r.Context(), row.ID); err == nil {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "artifact already attached")
		return
	} else if !isNotFound(err) {
		writeInternal(w, r, err)
		return
	}
	body, ok := s.readReleaseBody(w, r)
	if !ok {
		return
	}
	id, err := s.q.UpdateHubReleaseDraft(r.Context(), dbgen.UpdateHubReleaseDraftParams{
		Version: body.Version, Channel: body.Channel, ReleaseNotes: body.ReleaseNotes,
		Compatibility: body.Compatibility, RequiredModules: body.RequiredModules, ID: row.ID,
	})
	if err != nil {
		s.writeReleaseStoreErr(w, r, err)
		return
	}
	s.writeRelease(w, r, id, http.StatusOK)
}

func (s *Server) candidateRelease(w http.ResponseWriter, r *http.Request) {
	s.moveRelease(w, r, release.Candidate, "release.candidate")
}

func (s *Server) approveRelease(w http.ResponseWriter, r *http.Request) {
	s.moveRelease(w, r, release.Approved, "release.approve")
}

func (s *Server) publishRelease(w http.ResponseWriter, r *http.Request) {
	s.moveRelease(w, r, release.Published, "release.publish")
}

func (s *Server) retireRelease(w http.ResponseWriter, r *http.Request) {
	s.moveRelease(w, r, release.Retired, "release.retire")
}

func (s *Server) moveRelease(w http.ResponseWriter, r *http.Request, to, action string) {
	if !s.requireAction(w, r, "releases.write") {
		return
	}
	row, ok := s.loadRelease(w, r)
	if !ok {
		return
	}
	if to == release.Published && release.PartnerPreRelease(row.Channel, row.Version) {
		s.writeReleaseRule(w, r, release.ErrPartnerRC)
		return
	}
	if err := release.Next(row.Status, to); err != nil {
		s.writeReleaseRule(w, r, err)
		return
	}
	actor, _ := platformhttp.UserID(r.Context())
	var err error
	switch to {
	case release.Candidate:
		_, err = s.q.MarkHubReleaseCandidate(r.Context(), row.ID)
	case release.Approved:
		_, err = s.q.MarkHubReleaseApproved(r.Context(), dbgen.MarkHubReleaseApprovedParams{ApprovedBy: pgUUID(actor), ID: row.ID})
	case release.Published:
		_, err = s.q.MarkHubReleasePublished(r.Context(), dbgen.MarkHubReleasePublishedParams{PublishedBy: pgUUID(actor), ID: row.ID})
	case release.Retired:
		_, err = s.q.MarkHubReleaseRetired(r.Context(), row.ID)
	default:
		s.writeReleaseRule(w, r, release.ErrTransition)
		return
	}
	if err != nil {
		if isNotFound(err) {
			s.writeReleaseRule(w, r, release.ErrTransition)
			return
		}
		s.writeReleaseStoreErr(w, r, err)
		return
	}
	if err := s.auditPlatformMeta(r, action, row.ID.String(), auditJSON(
		map[string]string{"status": row.Status},
		map[string]string{"status": to, "version": row.Version, "channel": row.Channel},
	)); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeRelease(w, r, row.ID, http.StatusOK)
}

func (s *Server) readReleaseBody(w http.ResponseWriter, r *http.Request) (releaseBody, bool) {
	var body releaseBody
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return body, false
	}
	body.Version = strings.TrimSpace(body.Version)
	body.Channel = strings.TrimSpace(body.Channel)
	if err := release.Parse(body.Version); err != nil {
		badRequest(w, r, release.ErrVersion.Error())
		return body, false
	}
	if !release.ValidChannel(body.Channel) {
		badRequest(w, r, release.ErrChannel.Error())
		return body, false
	}
	modules, ok := s.knownModules(w, r, body.RequiredModules)
	if !ok {
		return body, false
	}
	body.RequiredModules = modules
	return body, true
}

func (s *Server) loadRelease(w http.ResponseWriter, r *http.Request) (dbgen.GetHubReleaseRow, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		badRequest(w, r, "invalid id")
		return dbgen.GetHubReleaseRow{}, false
	}
	row, err := s.q.GetHubRelease(r.Context(), id)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "release not found")
			return dbgen.GetHubReleaseRow{}, false
		}
		writeInternal(w, r, err)
		return dbgen.GetHubReleaseRow{}, false
	}
	return row, true
}

func (s *Server) writeRelease(w http.ResponseWriter, r *http.Request, id uuid.UUID, status int) {
	row, err := s.q.GetHubRelease(r.Context(), id)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, status, releaseJSON(row))
}

func (s *Server) writeReleaseStoreErr(w http.ResponseWriter, r *http.Request, err error) {
	if isNotFound(err) {
		s.writeReleaseRule(w, r, release.ErrDraftOnly)
		return
	}
	if conflict(err) {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "version already exists on this channel")
		return
	}
	if checkViolation(err) {
		s.writeReleaseRule(w, r, release.ErrPartnerRC)
		return
	}
	writeInternal(w, r, err)
}

func (s *Server) writeReleaseRule(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, release.ErrPartnerRC):
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", release.ErrPartnerRC.Error())
	case errors.Is(err, release.ErrDraftOnly):
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", release.ErrDraftOnly.Error())
	default:
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", release.ErrTransition.Error())
	}
}

func (s *Server) knownModules(w http.ResponseWriter, r *http.Request, raw []string) ([]string, bool) {
	catalog, err := s.q.ListModules(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return nil, false
	}
	known := map[string]bool{}
	for _, module := range catalog {
		known[module.Key] = true
	}
	out := []string{}
	seen := map[string]bool{}
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		if !known[item] {
			badRequest(w, r, "unknown module")
			return nil, false
		}
		seen[item] = true
		out = append(out, item)
	}
	return out, true
}

func releaseJSON(row dbgen.GetHubReleaseRow) map[string]any {
	modules := row.RequiredModules
	if modules == nil {
		modules = []string{}
	}
	return map[string]any{
		"id": row.ID, "product": row.Product, "version": row.Version, "channel": row.Channel, "status": row.Status,
		"release_notes": row.ReleaseNotes, "compatibility": row.Compatibility, "required_modules": modules,
		"created_by": uuidText(row.CreatedBy), "approved_by": uuidText(row.ApprovedBy), "published_by": uuidText(row.PublishedBy),
		"created_email": textVal(row.CreatedEmail), "approved_email": textVal(row.ApprovedEmail), "published_email": textVal(row.PublishedEmail),
		"created_at": stamp(row.CreatedAt), "approved_at": stamp(row.ApprovedAt), "published_at": stamp(row.PublishedAt), "retired_at": stamp(row.RetiredAt),
	}
}

func stamp(ts pgtype.Timestamptz) any {
	if !ts.Valid {
		return nil
	}
	return ts.Time.UTC().Format(time.RFC3339)
}

func textVal(v pgtype.Text) string {
	if !v.Valid {
		return ""
	}
	return v.String
}
