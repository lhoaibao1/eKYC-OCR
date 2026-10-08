package server

import "testing"

func TestExpandURLDropsEmptyPlaceholders(t *testing.T) {
	vals := map[string]string{"click_id": "ck1", "sub1": "", "utm_source": "fb", "utm_medium": ""}
	got := expandURL("https://p.vn/a?ref=x%2Fy&aff_sub={click_id}&s1={sub1}&utm_source={utm_source}&utm_medium={utm_medium}&keep=", vals)
	if got != "https://p.vn/a?ref=x%2Fy&aff_sub=ck1&utm_source=fb&keep=" {
		t.Fatal(got)
	}
	if got := expandURL("https://p.vn/{click_id}", vals); got != "https://p.vn/ck1" {
		t.Fatal(got)
	}
	if got := expandURL("https://p.vn/a?s={sub1}#top", vals); got != "https://p.vn/a#top" {
		t.Fatal(got)
	}
}
