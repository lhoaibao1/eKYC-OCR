package instance

import (
	"errors"
	"net"
	"strings"

	"github.com/3rdvn/affiliate-saas/backend/internal/release"
)

const (
	Active    = "ACTIVE"
	Suspended = "SUSPENDED"
	Revoked   = "REVOKED"
)

var (
	ErrDomain     = errors.New("domain must be a hostname")
	ErrTransition = errors.New("invalid instance transition")
	ErrChannel    = errors.New("installation cannot choose this channel")
)

func NormalizeDomain(raw string) (string, error) {
	domain := strings.ToLower(strings.TrimSpace(raw))
	domain = strings.TrimPrefix(domain, "https://")
	domain = strings.TrimPrefix(domain, "http://")
	if cut, _, ok := strings.Cut(domain, "/"); ok {
		domain = cut
	}
	domain = strings.TrimSuffix(domain, ".")
	if host, _, err := net.SplitHostPort(domain); err == nil {
		domain = host
	}
	if domain == "" || strings.ContainsAny(domain, " \t") || net.ParseIP(domain) != nil || !strings.Contains(domain, ".") {
		return "", ErrDomain
	}
	return domain, nil
}

func Next(from, to string) error {
	switch from {
	case Active:
		if to == Suspended || to == Revoked {
			return nil
		}
	case Suspended:
		if to == Revoked {
			return nil
		}
	}
	return ErrTransition
}

func InstallationChannel(requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" || requested == release.Partner {
		return release.Partner, nil
	}
	return "", ErrChannel
}
