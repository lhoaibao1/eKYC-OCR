package conversion

import "testing"

func TestTransitions(t *testing.T) {
	if !CanTransition(Pending, Approved) || !CanTransition(Hold, Rejected) || !CanTransition(Approved, Paid) {
		t.Fatal("expected legal transitions")
	}
	if CanTransition(Paid, Pending) || CanTransition(Rejected, Approved) || CanTransition(Pending, Paid) {
		t.Fatal("illegal transition accepted")
	}
}
