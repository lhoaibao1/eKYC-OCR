package server

import "testing"

func TestDeviceOf(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 Zalo iOS":         "Điện thoại · iOS",
		"Mozilla/5.0 (Linux; Android 14; SM-A546E) AppleWebKit/537.36 Chrome/128 Mobile Safari/537.36": "Điện thoại · Android",
		"Mozilla/5.0 (Linux; Android 13; SM-X200) AppleWebKit/537.36 Chrome/128 Safari/537.36":         "Máy tính bảng · Android",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/128 Safari/537.36":        "Máy tính · Windows",
		"facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)":                    "Bot",
		"": "",
	} {
		if got := deviceOf(ua); got != want {
			t.Errorf("deviceOf(%q) = %q, want %q", ua, got, want)
		}
	}
}
