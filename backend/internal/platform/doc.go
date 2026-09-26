// Package platform documents a Go visibility constraint.
//
// The shared platform packages live in the module-root internal/platform tree.
// Go forbids worker/ from importing backend/internal. Both processes use one
// platform implementation. See docs/DECISIONS.md.
package platform
