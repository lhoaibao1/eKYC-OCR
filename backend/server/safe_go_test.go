package server

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestSuperviseRestartsAfterPanic(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var runs atomic.Int32
	done := make(chan struct{})
	go func() {
		Supervise(ctx, "test", func(context.Context) {
			if runs.Add(1) == 1 {
				panic("boom")
			}
			cancel()
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("loop was not restarted after a panic")
	}
	if runs.Load() < 2 {
		t.Fatalf("runs = %d, want the loop started again", runs.Load())
	}
}

func TestGoSafeSwallowsPanic(t *testing.T) {
	done := make(chan struct{})
	goSafe("test", func() {
		defer close(done)
		panic("boom")
	})
	<-done
	time.Sleep(50 * time.Millisecond) // the process is still alive if we get here
}

func TestWindowLimiterKeepsFreshKeysWhenFull(t *testing.T) {
	l := &windowLimiter{hits: map[string][]time.Time{}}
	for i := 0; i < 10001; i++ {
		l.hits[string(rune(i))+"x"] = []time.Time{time.Now().Add(-2 * time.Hour)}
	}
	l.hits["victim"] = []time.Time{time.Now(), time.Now()}
	l.allow("attacker", 5, time.Minute)
	if len(l.hits["victim"]) != 2 {
		t.Fatal("a flood of keys wiped another key's attempts")
	}
}
