package server

import "testing"

func TestZaloOrigin(t *testing.T) {
	for origin, want := range map[string]bool{
		"https://h5.zdn.vn":      true,
		"zbrowser://h5.zdn.vn":   true,
		"https://h5.zadn.vn":     false,
		"https://mini.zalo.me":   true,
		"https://evil.com":       false,
		"zbrowser://evil.com":    false,
		"javascript://h5.zdn.vn": false,
		"":                       false,
	} {
		if got := zaloOrigin(origin); got != want {
			t.Errorf("zaloOrigin(%q) = %v, want %v", origin, got, want)
		}
	}
}
