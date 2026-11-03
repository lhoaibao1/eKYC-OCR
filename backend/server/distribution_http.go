package server

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/3rdvn/affiliate-saas/backend/internal/artifact"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	"github.com/3rdvn/affiliate-saas/backend/internal/policy"
	"github.com/3rdvn/affiliate-saas/backend/internal/release"
	"github.com/3rdvn/affiliate-saas/backend/internal/signing"
	"github.com/3rdvn/affiliate-saas/backend/internal/updater"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

func (s *Server) releaseKey(w http.ResponseWriter, r *http.Request) {
	if s.signer == nil {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "signing key is not configured")
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"algorithm": signing.Algorithm, "key_id": s.signer.KeyID(), "public_key": s.signer.PublicBase64(),
	})
}

func (s *Server) attachArtifact(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "releases.write") {
		return
	}
	if s.signer == nil || s.blobs == nil {
		platformhttp.WriteError(w, r, http.StatusServiceUnavailable, "unavailable", "signing key is not configured")
		return
	}
	row, ok := s.loadRelease(w, r)
	if !ok {
		return
	}
	if row.Status == release.Retired {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "retired release cannot take an artifact")
		return
	}
	if _, err := s.q.GetHubArtifactByRelease(r.Context(), row.ID); err == nil {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "artifact already attached")
		return
	} else if !isNotFound(err) {
		writeInternal(w, r, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, artifact.MaxBytes+4096)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		badRequest(w, r, "artifact is too large")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		badRequest(w, r, "file is required")
		return
	}
	defer file.Close()
	name, err := artifact.SafeFilename(header.Filename)
	if err != nil {
		badRequest(w, r, "archive is unsafe")
		return
	}
	blob, err := s.blobs.Put(file)
	if err != nil {
		if errors.Is(err, artifact.ErrTooLarge) {
			badRequest(w, r, "artifact is too large")
			return
		}
		writeInternal(w, r, err)
		return
	}
	raw, err := s.blobs.ReadAll(blob.Key)
	if err != nil {
		s.blobs.Delete(blob.Key)
		writeInternal(w, r, err)
		return
	}
	if err := artifact.ValidateArchive(raw); err != nil {
		s.blobs.Delete(blob.Key)
		badRequest(w, r, "archive is unsafe")
		return
	}
	ver, err := artifact.PackageVersion(raw)
	if err != nil || ver != row.Version {
		s.blobs.Delete(blob.Key)
		badRequest(w, r, "package version does not match the release")
		return
	}
	sig := base64.StdEncoding.EncodeToString(s.signer.Sign(raw))
	id, err := s.q.CreateHubArtifact(r.Context(), dbgen.CreateHubArtifactParams{
		ReleaseID: row.ID, Filename: name, SizeBytes: blob.Size, Checksum: blob.Checksum,
		StorageKey: blob.Key, SignatureKeyID: s.signer.KeyID(), Signature: sig,
	})
	if err != nil {
		s.blobs.Delete(blob.Key)
		if conflict(err) {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "artifact already attached")
			return
		}
		writeInternal(w, r, err)
		return
	}
	if err := s.auditPlatformMeta(r, "artifact.create", id.String(), auditJSON(nil, map[string]string{
		"release_id": row.ID.String(), "filename": name, "checksum": blob.Checksum, "key_id": s.signer.KeyID(),
	})); err != nil {
		writeInternal(w, r, err)
		return
	}
	s.writeArtifact(w, r, row.ID, http.StatusCreated)
}

func (s *Server) getArtifact(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "releases.read") {
		return
	}
	row, ok := s.loadRelease(w, r)
	if !ok {
		return
	}
	s.writeArtifact(w, r, row.ID, http.StatusOK)
}

func (s *Server) writeArtifact(w http.ResponseWriter, r *http.Request, releaseID uuid.UUID, status int) {
	art, err := s.q.GetHubArtifactByRelease(r.Context(), releaseID)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "artifact not found")
			return
		}
		writeInternal(w, r, err)
		return
	}
	payload := artifactJSON(art)
	payload["checksum_verified"] = false
	payload["signature_verified"] = false
	if s.blobs != nil {
		if raw, err := s.blobs.ReadAll(art.StorageKey); err == nil {
			sum := sha256.Sum256(raw)
			payload["checksum_verified"] = hex.EncodeToString(sum[:]) == art.Checksum
			if s.signer != nil {
				sig, decErr := base64.StdEncoding.DecodeString(art.Signature)
				payload["signature_verified"] = decErr == nil && signing.Verify(s.signer.PublicKey(), art.SignatureKeyID, s.signer.KeyID(), raw, sig) == nil
			}
		}
	}
	platformhttp.WriteData(w, status, payload)
}

func artifactJSON(art dbgen.HubArtifact) map[string]any {
	return map[string]any{
		"id": art.ID, "release_id": art.ReleaseID, "filename": art.Filename, "size_bytes": art.SizeBytes,
		"checksum_algorithm": art.ChecksumAlgorithm, "checksum": art.Checksum,
		"signature_algorithm": art.SignatureAlgorithm, "signature_key_id": art.SignatureKeyID, "signature": art.Signature,
		"created_at": stamp(art.CreatedAt),
	}
}

func (s *Server) downloadInstallation(w http.ResponseWriter, r *http.Request) {
	apiLic, ok := s.authenticateInstallation(w, r)
	if !ok {
		return
	}
	row, err := s.q.GetHubInstanceByAPILicense(r.Context(), apiLic.ID)
	if err != nil {
		if isNotFound(err) {
			platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "instance not found")
			return
		}
		writeInternal(w, r, err)
		return
	}
	s.streamAuthorized(w, r, dbgen.GetHubInstanceRow(row))
}

func (s *Server) streamAuthorized(w http.ResponseWriter, r *http.Request, row dbgen.GetHubInstanceRow) {
	decision, _, err := s.decideFor(r, row)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	if decision.Denied != "" || !decision.UpdateAvailable || decision.Release == nil {
		msg := "no update is available"
		if decision.Denied != "" {
			msg = decision.Denied
		}
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", msg)
		return
	}
	rel, err := s.q.GetPublishedReleaseVersion(r.Context(), dbgen.GetPublishedReleaseVersionParams{
		Channel: row.Channel, Version: decision.Release.Version,
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	if asked := strings.TrimSpace(r.URL.Query().Get("release_id")); asked != "" && asked != rel.ID.String() {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "release is not eligible")
		return
	}
	if asked := strings.TrimSpace(r.URL.Query().Get("version")); asked != "" && asked != rel.Version {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "release is not eligible")
		return
	}
	raw, art, err := s.verifiedArtifact(r, rel.ID)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", "attachment; filename=\""+art.Filename+"\"")
	w.Header().Set("X-Checksum-Algorithm", art.ChecksumAlgorithm)
	w.Header().Set("X-Checksum-Sha256", art.Checksum)
	w.Header().Set("X-Signature-Algorithm", art.SignatureAlgorithm)
	w.Header().Set("X-Signature-Key-Id", art.SignatureKeyID)
	w.Header().Set("X-Signature", art.Signature)
	w.Header().Set("X-Hub-Version", rel.Version)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (s *Server) verifiedArtifact(r *http.Request, releaseID uuid.UUID) ([]byte, dbgen.HubArtifact, error) {
	var zero dbgen.HubArtifact
	if s.blobs == nil || s.signer == nil {
		return nil, zero, errUnavailable("signing key is not configured")
	}
	art, err := s.q.GetHubArtifactByRelease(r.Context(), releaseID)
	if err != nil {
		if isNotFound(err) {
			return nil, zero, errNotFound("artifact not found")
		}
		return nil, zero, err
	}
	raw, err := s.blobs.ReadAll(art.StorageKey)
	if err != nil {
		return nil, zero, err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != art.Checksum {
		return nil, zero, errConflict("checksum mismatch")
	}
	sig, err := base64.StdEncoding.DecodeString(art.Signature)
	if err != nil {
		return nil, zero, errConflict("signature mismatch")
	}
	if err := signing.Verify(s.signer.PublicKey(), art.SignatureKeyID, s.signer.KeyID(), raw, sig); err != nil {
		return nil, zero, errConflict("signature mismatch")
	}
	return raw, art, nil
}

func (s *Server) tenantUpdateStatus(w http.ResponseWriter, r *http.Request) {
	row, ok := s.tenantInstall(w, r)
	if !ok {
		return
	}
	decision, licenseStatus, err := s.decideFor(r, row)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, customerUpdateJSON(decision, licenseStatus))
}

func (s *Server) tenantUpdateRun(w http.ResponseWriter, r *http.Request) {
	row, ok := s.tenantInstall(w, r)
	if !ok {
		return
	}
	if strings.TrimSpace(s.cfg.HubInstallRoot) == "" || s.blobs == nil || s.signer == nil {
		platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "update execution is not configured")
		return
	}
	decision, _, err := s.decideFor(r, row)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	if decision.Denied != "" {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", decision.Denied)
		return
	}
	if !decision.UpdateAvailable || decision.Release == nil {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"state": "up_to_date", "current_version": row.CurrentVersion})
		return
	}
	rel, err := s.q.GetPublishedReleaseVersion(r.Context(), dbgen.GetPublishedReleaseVersionParams{
		Channel: row.Channel, Version: decision.Release.Version,
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	raw, art, err := s.verifiedArtifact(r, rel.ID)
	if err != nil {
		writeDomainErr(w, r, err)
		return
	}
	sig, _ := base64.StdEncoding.DecodeString(art.Signature)
	historyID, err := s.q.InsertHubUpdate(r.Context(), dbgen.InsertHubUpdateParams{
		InstanceID: row.ID, PreviousVersion: row.CurrentVersion, TargetVersion: rel.Version,
		ReleaseID: pgUUID(rel.ID), ArtifactID: pgUUID(art.ID),
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	outcome := updater.Apply(s.cfg.HubInstallRoot, raw, updater.Input{
		ExpectedVersion: rel.Version, ExpectedChecksum: art.Checksum, Signature: sig,
		PublicKey: s.signer.PublicKey(), KeyID: s.signer.KeyID(), SignatureKeyID: art.SignatureKeyID,
		HealthCommand: s.cfg.HubHealthCommand,
	})
	if err := s.q.FinishHubUpdate(r.Context(), dbgen.FinishHubUpdateParams{
		Result: outcome.Result, FailureReason: outcome.Failure, RollbackResult: outcome.Rollback, ID: historyID,
	}); err != nil {
		writeInternal(w, r, err)
		return
	}
	if outcome.Result == updater.Succeeded {
		if _, err := s.q.SetHubInstanceVersion(r.Context(), dbgen.SetHubInstanceVersionParams{CurrentVersion: rel.Version, ID: row.ID}); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	_ = s.auditPlatformMeta(r, "update."+outcome.Result, row.ID.String(), auditJSON(
		map[string]string{"version": row.CurrentVersion},
		map[string]string{"version": rel.Version, "result": outcome.Result, "failure": outcome.Failure},
	))
	s.log.Info("hub update finished", "instance_id", row.ID.String(), "result", outcome.Result, "failure", outcome.Failure)
	current := row.CurrentVersion
	if outcome.Result == updater.Succeeded {
		current = rel.Version
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"state": outcome.Result, "previous_version": outcome.Previous, "target_version": rel.Version,
		"current_version": current, "failure_reason": outcome.Failure, "rollback_result": outcome.Rollback,
	})
}

func (s *Server) listInstanceUpdates(w http.ResponseWriter, r *http.Request) {
	if !s.requireAction(w, r, "instances.read") {
		return
	}
	row, ok := s.loadInstance(w, r)
	if !ok {
		return
	}
	items, err := s.q.ListHubUpdatesByInstance(r.Context(), row.ID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, map[string]any{
			"id": item.ID, "instance_id": item.InstanceID, "previous_version": item.PreviousVersion,
			"target_version": item.TargetVersion, "release_id": uuidText(item.ReleaseID), "artifact_id": uuidText(item.ArtifactID),
			"started_at": stamp(item.StartedAt), "completed_at": stamp(item.CompletedAt), "result": item.Result,
			"failure_reason": item.FailureReason, "rollback_result": item.RollbackResult,
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) tenantInstall(w http.ResponseWriter, r *http.Request) (dbgen.GetHubInstanceRow, bool) {
	tenantID, ok := platformhttp.TenantID(r.Context())
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "tenant_required")
		return dbgen.GetHubInstanceRow{}, false
	}
	rows, err := s.q.ListHubInstancesByTenant(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return dbgen.GetHubInstanceRow{}, false
	}
	if len(rows) == 0 {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "instance not found")
		return dbgen.GetHubInstanceRow{}, false
	}
	return dbgen.GetHubInstanceRow(rows[0]), true
}

func customerUpdateJSON(d policy.Result, licenseStatus string) map[string]any {
	state := "up_to_date"
	if d.Denied == policy.DeniedLicense {
		state = "license_blocked"
	} else if d.Denied != "" {
		state = "denied"
	} else if d.UpdateAvailable {
		state = "available"
	}
	out := map[string]any{
		"state": state, "current_version": d.CurrentVersion, "channel": d.Channel,
		"license_status": licenseStatus, "update_available": d.UpdateAvailable,
	}
	if d.Denied != "" {
		out["denied"] = d.Denied
	}
	if d.UpdateAvailable && d.Release != nil {
		out["latest_allowed_version"] = d.Release.Version
		out["release_notes"] = d.Release.Notes
	}
	return out
}

func errUnavailable(msg string) error {
	return surfaceError{status: http.StatusServiceUnavailable, code: "unavailable", msg: msg}
}
