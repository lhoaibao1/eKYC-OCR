package scheduler

import "testing"

func TestFoundationHasNoJobs(t *testing.T) {
	s := New()
	if len(s.Jobs()) != 0 {
		t.Fatal("foundation worker must not register business jobs")
	}
}
