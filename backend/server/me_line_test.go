package server

import (
	"testing"

	"github.com/google/uuid"
)

func TestBelowWalksTheWholeSubtree(t *testing.T) {
	am, tl, pub1, pub2, other := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	managers := map[uuid.UUID]uuid.UUID{tl: am, pub1: tl, pub2: am, other: uuid.New()}
	if got := len(below(managers, am)); got != 3 {
		t.Fatalf("AM runs tl + 2 publishers, got %d", got)
	}
	if got := len(below(managers, tl)); got != 1 {
		t.Fatalf("TeamLead runs 1, got %d", got)
	}
	if got := len(below(managers, pub1)); got != 0 {
		t.Fatalf("publisher runs nobody, got %d", got)
	}
	// a loop in bad data must not hang
	loop := map[uuid.UUID]uuid.UUID{am: tl, tl: am}
	if got := len(below(loop, am)); got != 1 {
		t.Fatalf("loop: got %d", got)
	}
}
