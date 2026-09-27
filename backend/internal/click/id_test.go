package click

import (
	"strings"
	"testing"
)

func TestPublicID(t *testing.T) {
	a, err := NewPublicID()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewPublicID()
	if err != nil {
		t.Fatal(err)
	}
	if a == b || !strings.HasPrefix(a, "clk_") || len(a) != 4+32 {
		t.Fatalf("%s %s", a, b)
	}
}
