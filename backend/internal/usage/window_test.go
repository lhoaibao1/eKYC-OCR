package usage

import (
	"testing"
	"time"
)

func TestWindowsAreUTC(t *testing.T) {
	loc := time.FixedZone("ICT", 7*3600)
	in := time.Date(2026, 9, 26, 0, 30, 0, 0, loc)
	day := Day(in)
	if day.Hour() != 0 || day.Location() != time.UTC || day.Day() != 25 {
		t.Fatalf("day=%s", day)
	}
	min := Minute(in)
	if min.Minute() != 30 || min.Location() != time.UTC {
		t.Fatalf("minute=%s", min)
	}
}
