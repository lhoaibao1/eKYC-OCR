package licensing

import "time"

const (
	StatusTrial     = "TRIAL"
	StatusActive    = "ACTIVE"
	StatusSuspended = "SUSPENDED"
	StatusExpired   = "EXPIRED"
	StatusCancelled = "CANCELLED"
)

type Input struct {
	Status       string
	StartsAt     time.Time
	ExpiresAt    *time.Time
	PlanModules  []string
	Overrides    map[string]bool
	Dependencies map[string][]string
}

type Result struct {
	EffectiveStatus string
	Modules         map[string]bool
}

// Evaluate is the only license gate. A past expiry blocks even when the stored
// status is still TRIAL or ACTIVE. Dependencies stay closed: a module is off
// when any dependency is off.
func Evaluate(in Input, now time.Time) Result {
	status := in.Status
	open := status == StatusTrial || status == StatusActive
	if in.ExpiresAt != nil && !in.ExpiresAt.After(now) {
		status = StatusExpired
		open = false
	}
	if now.Before(in.StartsAt) {
		open = false
	}
	if status == StatusSuspended || status == StatusExpired || status == StatusCancelled {
		open = false
	}
	enabled := map[string]bool{}
	if !open {
		return Result{EffectiveStatus: status, Modules: enabled}
	}
	for _, m := range in.PlanModules {
		enabled[m] = true
	}
	for m, on := range in.Overrides {
		if on {
			enabled[m] = true
		} else {
			delete(enabled, m)
		}
	}
	changed := true
	for changed {
		changed = false
		for m := range enabled {
			for _, dep := range in.Dependencies[m] {
				if !enabled[dep] {
					delete(enabled, m)
					changed = true
					break
				}
			}
		}
	}
	return Result{EffectiveStatus: status, Modules: enabled}
}

func (r Result) Allows(module string) bool {
	return r.Modules[module]
}
