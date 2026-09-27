package release

import (
	"errors"
	"strings"
)

const Product = "3rdvn-hub"

const (
	Draft     = "DRAFT"
	Candidate = "CANDIDATE"
	Approved  = "APPROVED"
	Published = "PUBLISHED"
	Retired   = "RETIRED"
)

const (
	Internal = "INTERNAL"
	UAT      = "UAT"
	Demo     = "DEMO"
	Partner  = "PARTNER"
)

var (
	ErrVersion    = errors.New("version must be SemVer without build metadata")
	ErrChannel    = errors.New("invalid channel")
	ErrTransition = errors.New("invalid release transition")
	ErrDraftOnly  = errors.New("only a draft can be edited")
	ErrPartnerRC  = errors.New("partner channel cannot publish a pre-release")
)

func Channels() []string {
	return []string{Internal, UAT, Demo, Partner}
}

func ValidChannel(channel string) bool {
	switch channel {
	case Internal, UAT, Demo, Partner:
		return true
	default:
		return false
	}
}

// Parse accepts SemVer 2.0.0 without build metadata. The channel is not part of the version.
func Parse(raw string) error {
	_, err := parseSemver(raw)
	return err
}

// Compare reports SemVer precedence: -1 if a < b, 0 if equal, 1 if a > b.
// Pre-release identifiers are not compared as raw strings, and build metadata is rejected.
func Compare(a, b string) (int, error) {
	av, err := parseSemver(a)
	if err != nil {
		return 0, err
	}
	bv, err := parseSemver(b)
	if err != nil {
		return 0, err
	}
	return av.cmp(bv), nil
}

type semver struct {
	major string
	minor string
	patch string
	pre   []string
}

func parseSemver(raw string) (semver, error) {
	if raw == "" || strings.Contains(raw, "+") || strings.ContainsAny(raw, " \t") {
		return semver{}, ErrVersion
	}
	main, pre, hasPre := strings.Cut(raw, "-")
	parts := strings.Split(main, ".")
	if len(parts) != 3 {
		return semver{}, ErrVersion
	}
	for _, part := range parts {
		if !numericIdent(part) {
			return semver{}, ErrVersion
		}
	}
	out := semver{major: parts[0], minor: parts[1], patch: parts[2]}
	if !hasPre {
		return out, nil
	}
	if pre == "" {
		return semver{}, ErrVersion
	}
	out.pre = strings.Split(pre, ".")
	for _, ident := range out.pre {
		if !preIdent(ident) {
			return semver{}, ErrVersion
		}
	}
	return out, nil
}

func (v semver) cmp(o semver) int {
	if c := cmpNumeric(v.major, o.major); c != 0 {
		return c
	}
	if c := cmpNumeric(v.minor, o.minor); c != 0 {
		return c
	}
	if c := cmpNumeric(v.patch, o.patch); c != 0 {
		return c
	}
	if len(v.pre) == 0 && len(o.pre) == 0 {
		return 0
	}
	if len(v.pre) == 0 {
		return 1
	}
	if len(o.pre) == 0 {
		return -1
	}
	n := len(v.pre)
	if len(o.pre) < n {
		n = len(o.pre)
	}
	for i := 0; i < n; i++ {
		if c := cmpIdent(v.pre[i], o.pre[i]); c != 0 {
			return c
		}
	}
	return cmpInt(len(v.pre), len(o.pre))
}

func cmpIdent(a, b string) int {
	aNum := numericIdent(a)
	bNum := numericIdent(b)
	switch {
	case aNum && bNum:
		return cmpNumeric(a, b)
	case aNum:
		return -1
	case bNum:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

func cmpNumeric(a, b string) int {
	if len(a) != len(b) {
		return cmpInt(len(a), len(b))
	}
	return strings.Compare(a, b)
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func PreRelease(raw string) bool {
	return strings.Contains(raw, "-")
}

func PartnerPreRelease(channel, version string) bool {
	return channel == Partner && PreRelease(version)
}

func Next(from, to string) error {
	ok := false
	switch from {
	case Draft:
		ok = to == Candidate
	case Candidate:
		ok = to == Approved
	case Approved:
		ok = to == Published
	case Published:
		ok = to == Retired
	}
	if !ok {
		return ErrTransition
	}
	return nil
}

func numericIdent(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return !(len(s) > 1 && s[0] == '0')
}

func preIdent(s string) bool {
	if s == "" {
		return false
	}
	numeric := true
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c == '-':
			numeric = false
		default:
			return false
		}
	}
	if numeric && len(s) > 1 && s[0] == '0' {
		return false
	}
	return true
}
