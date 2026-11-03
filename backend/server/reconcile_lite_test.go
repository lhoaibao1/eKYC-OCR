package server

import (
	"context"
	"errors"
	"testing"
)

func TestRetryLiteRetriesBusyOnly(t *testing.T) {
	calls := 0
	err := retryLite(context.Background(), func() error {
		calls++
		if calls < 3 {
			return errors.New("database is locked (5) (SQLITE_BUSY)")
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Fatalf("busy: err=%v calls=%d, want success on the 3rd", err, calls)
	}
	calls = 0
	other := errors.New("no such table: user_roles")
	if err := retryLite(context.Background(), func() error { calls++; return other }); !errors.Is(err, other) || calls != 1 {
		t.Fatalf("other error: err=%v calls=%d, want it returned at once", err, calls)
	}
}

func TestIDsMissing(t *testing.T) {
	got := idsMissing([]string{"a", "b", "c"}, []string{"b"})
	if len(got) != 2 || got[0] != "a" || got[1] != "c" {
		t.Fatalf("got %v", got)
	}
	if len(idsMissing(nil, []string{"x"})) != 0 {
		t.Fatal("nothing wanted, nothing missing")
	}
}
