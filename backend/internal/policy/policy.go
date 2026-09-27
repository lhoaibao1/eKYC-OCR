package policy

import (
	"time"

	"github.com/3rdvn/affiliate-saas/backend/internal/instance"
	"github.com/3rdvn/affiliate-saas/backend/internal/licensing"
	"github.com/3rdvn/affiliate-saas/backend/internal/release"
)

const (
	DeniedSuspended = "instance_suspended"
	DeniedRevoked   = "instance_revoked"
	DeniedLicense   = "license_blocked"
)

type Release struct {
	Version         string
	Channel         string
	Status          string
	Product         string
	Notes           string
	PublishedAt     time.Time
	RequiredModules []string
}

type Input struct {
	InstanceID     string
	CurrentVersion string
	Channel        string
	Status         string
	LicenseOpen    bool
	Modules        map[string]bool
	Releases       []Release
}

type Result struct {
	InstanceID      string
	CurrentVersion  string
	Channel         string
	Status          string
	UpdateAvailable bool
	Release         *Release
	Denied          string
}

// Decide selects the newest PUBLISHED release this installation may receive.
// It does not choose the globally newest release, and it does not name a package.
func Decide(in Input) (Result, error) {
	out := Result{
		InstanceID: in.InstanceID, CurrentVersion: in.CurrentVersion,
		Channel: in.Channel, Status: in.Status,
	}
	if _, err := release.Compare(in.CurrentVersion, in.CurrentVersion); err != nil {
		return Result{}, err
	}
	switch in.Status {
	case instance.Suspended:
		out.Denied = DeniedSuspended
		return out, nil
	case instance.Revoked:
		out.Denied = DeniedRevoked
		return out, nil
	case instance.Active:
	default:
		out.Denied = DeniedSuspended
		return out, nil
	}
	if !in.LicenseOpen {
		out.Denied = DeniedLicense
		return out, nil
	}
	var best *Release
	for i := range in.Releases {
		rel := in.Releases[i]
		if rel.Product != release.Product || rel.Status != release.Published || rel.Channel != in.Channel {
			continue
		}
		if rel.Channel == release.Partner && release.PreRelease(rel.Version) {
			continue
		}
		cmp, err := release.Compare(rel.Version, in.CurrentVersion)
		if err != nil || cmp <= 0 {
			continue
		}
		if !modulesAllow(rel.RequiredModules, in.Modules) {
			continue
		}
		if best == nil {
			cp := rel
			best = &cp
			continue
		}
		newer, err := release.Compare(rel.Version, best.Version)
		if err != nil || newer <= 0 {
			continue
		}
		cp := rel
		best = &cp
	}
	if best != nil {
		out.UpdateAvailable = true
		out.Release = best
	}
	return out, nil
}

func modulesAllow(required []string, allowed map[string]bool) bool {
	for _, module := range required {
		if !allowed[module] {
			return false
		}
	}
	return true
}

// LicenseOpen matches the commercial gate: TRIAL or ACTIVE, already started, not expired.
func LicenseOpen(status string, starts time.Time, expires *time.Time, now time.Time) bool {
	if status != licensing.StatusTrial && status != licensing.StatusActive {
		return false
	}
	if now.Before(starts) {
		return false
	}
	if expires != nil && !expires.After(now) {
		return false
	}
	return true
}
