package rbac

type Grant struct {
	Permission string
	Scope      string
}

type Override struct {
	Permission string
	Effect     string
}

type Decision struct {
	Allowed bool
	Scope   string
}

var scopeRank = map[string]int{
	"SELF":       1,
	"TEAM":       2,
	"LINE":       3,
	"DEPARTMENT": 4,
	"TENANT":     5,
	"ALL":        6,
}

func Wider(a, b string) string {
	if scopeRank[a] >= scopeRank[b] {
		return a
	}
	return b
}

// Decide unions role grants, applies allow overrides, then deny. Deny wins.
// An allow override without a role grant uses scope TENANT.
func Decide(grants []Grant, overrides []Override, permission string) Decision {
	scope := ""
	allowed := false
	for _, g := range grants {
		if g.Permission != permission {
			continue
		}
		allowed = true
		scope = Wider(scope, g.Scope)
	}
	for _, o := range overrides {
		if o.Permission != permission {
			continue
		}
		if o.Effect == "allow" {
			allowed = true
			if scope == "" {
				scope = "TENANT"
			}
		}
	}
	for _, o := range overrides {
		if o.Permission == permission && o.Effect == "deny" {
			return Decision{Allowed: false, Scope: ""}
		}
	}
	if !allowed {
		return Decision{}
	}
	return Decision{Allowed: true, Scope: scope}
}

func Widest(scopes []string) string {
	out := ""
	for _, s := range scopes {
		out = Wider(out, s)
	}
	return out
}
