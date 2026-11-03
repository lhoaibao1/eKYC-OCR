package server

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"
)

// Review 2026-11-02: a panic in a goroutine is not caught by the HTTP recoverer and takes the whole API down —
// including the money loops. Every goroutine we start goes through these.

// recoverPanic logs a panic with its stack instead of letting it end the process. Use as `defer recoverPanic(name)`.
func recoverPanic(name string) {
	if r := recover(); r != nil {
		slog.Error("goroutine panic", "name", name, "panic", r, "stack", string(debug.Stack()))
	}
}

// goSafe runs fn in its own goroutine; a panic is logged, not fatal.
func goSafe(name string, fn func()) {
	go func() {
		defer recoverPanic(name)
		fn()
	}()
}

// Supervise runs a background loop and starts it again (after a pause) if it panics, until ctx is done.
func Supervise(ctx context.Context, name string, loop func(context.Context)) {
	for ctx.Err() == nil {
		panicked := func() (p bool) {
			defer func() {
				if r := recover(); r != nil {
					p = true
					slog.Error("background loop panic", "name", name, "panic", r, "stack", string(debug.Stack()))
				}
			}()
			loop(ctx)
			return false
		}()
		if !panicked {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
}
