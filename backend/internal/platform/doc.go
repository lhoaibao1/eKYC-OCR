// Package platform is intentionally empty.
// Shared config, database, logging, and HTTP helpers live in
// github.com/3rdvn/affiliate-saas/internal/platform so the worker can import them.
// Go forbids worker/ from importing backend/internal.
package platform
