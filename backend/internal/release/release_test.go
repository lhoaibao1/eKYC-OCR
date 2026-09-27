package release

import "testing"

func TestParse(t *testing.T) {
	ok := []string{"1.2.3", "0.0.0", "1.3.0-rc.1", "1.3.0-rc.2", "1.0.0-alpha.1"}
	for _, v := range ok {
		if err := Parse(v); err != nil {
			t.Fatalf("%s: %v", v, err)
		}
	}
	bad := []string{"", "1.2", "01.2.3", "1.2.3+git.abc", "1.2.3-rc.", "v1.2.3", "1.2.3-01"}
	for _, v := range bad {
		if err := Parse(v); err == nil {
			t.Fatalf("accepted %s", v)
		}
	}
	if !PreRelease("1.3.0-rc.1") || PreRelease("1.3.0") {
		t.Fatal("pre-release detection")
	}
}

func TestNext(t *testing.T) {
	path := []string{Draft, Candidate, Approved, Published, Retired}
	for i := 0; i < len(path)-1; i++ {
		if err := Next(path[i], path[i+1]); err != nil {
			t.Fatal(path[i], err)
		}
	}
	blocked := [][2]string{
		{Draft, Approved},
		{Draft, Published},
		{Candidate, Published},
		{Approved, Retired},
		{Published, Approved},
		{Retired, Published},
		{Retired, Draft},
	}
	for _, pair := range blocked {
		if err := Next(pair[0], pair[1]); err == nil {
			t.Fatalf("allowed %s -> %s", pair[0], pair[1])
		}
	}
}

func TestCompare(t *testing.T) {
	order := []string{
		"1.0.0-alpha",
		"1.0.0-alpha.1",
		"1.0.0-alpha.beta",
		"1.0.0-beta",
		"1.0.0-beta.2",
		"1.0.0-beta.11",
		"1.0.0-rc.1",
		"1.0.0",
		"1.2.9",
		"1.2.10",
		"1.3.0-rc.1",
		"1.3.0-rc.2",
		"1.3.0",
	}
	for i := 0; i < len(order); i++ {
		for j := 0; j < len(order); j++ {
			got, err := Compare(order[i], order[j])
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got != want {
				t.Fatalf("Compare(%s, %s) = %d, want %d", order[i], order[j], got, want)
			}
		}
	}
	if _, err := Compare("1.2.10", "1.2.9+build"); err == nil {
		t.Fatal("build metadata compared")
	}
}
