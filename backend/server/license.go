package server

import (
	"net/http"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/internal/licensing"
	"github.com/3rdvn/affiliate-saas/backend/internal/rbac"
	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

func (s *Server) evaluateLicense(r *http.Request, lic dbgen.GetCurrentLicenseRow) (licensing.Result, error) {
	mods, err := s.q.ListPlanModules(r.Context(), lic.PlanID)
	if err != nil {
		return licensing.Result{}, err
	}
	overrides, err := s.q.ListLicenseOverrides(r.Context(), lic.ID)
	if err != nil {
		return licensing.Result{}, err
	}
	deps, err := s.q.ListModuleDeps(r.Context())
	if err != nil {
		return licensing.Result{}, err
	}
	ov := map[string]bool{}
	for _, o := range overrides {
		ov[o.ModuleKey] = o.Enabled
	}
	dep := map[string][]string{}
	for _, d := range deps {
		dep[d.ModuleKey] = append(dep[d.ModuleKey], d.DependsOn)
	}
	return licensing.Evaluate(licensing.Input{
		Status:       lic.Status,
		StartsAt:     lic.StartsAt.Time,
		ExpiresAt:    timePtr(lic.ExpiresAt),
		PlanModules:  mods,
		Overrides:    ov,
		Dependencies: dep,
	}, time.Now()), nil
}

func (s *Server) authz(r *http.Request) (map[string]rbac.Decision, string, error) {
	tenantUserID, _ := platformhttp.TenantUserID(r.Context())
	grants, err := s.q.ListUserGrants(r.Context(), tenantUserID)
	if err != nil {
		return nil, "", err
	}
	overs, err := s.q.ListOverrides(r.Context(), tenantUserID)
	if err != nil {
		return nil, "", err
	}
	scopes, err := s.q.ListUserScopes(r.Context(), tenantUserID)
	if err != nil {
		return nil, "", err
	}
	gs := make([]rbac.Grant, 0, len(grants))
	for _, g := range grants {
		gs = append(gs, rbac.Grant{Permission: g.PermissionKey, Scope: g.Scope})
	}
	os := make([]rbac.Override, 0, len(overs))
	for _, o := range overs {
		os = append(os, rbac.Override{Permission: o.PermissionKey, Effect: o.Effect})
	}
	keys := map[string]struct{}{}
	for _, g := range gs {
		keys[g.Permission] = struct{}{}
	}
	for _, o := range os {
		keys[o.Permission] = struct{}{}
	}
	out := map[string]rbac.Decision{}
	for key := range keys {
		out[key] = rbac.Decide(gs, os, key)
	}
	return out, rbac.Widest(scopes), nil
}

func (s *Server) can(r *http.Request, permission string) bool {
	decisions, _, err := s.authz(r)
	if err != nil {
		return false
	}
	return decisions[permission].Allowed
}
