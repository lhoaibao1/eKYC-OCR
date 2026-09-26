package api_license

import "testing"

func TestSecretMatch(t *testing.T) {
	hash := HashSecret("pepper-pepper-pepper-pepper-pepper", "sk_abc")
	if !SecretEqual("pepper-pepper-pepper-pepper-pepper", "sk_abc", hash) {
		t.Fatal("expected match")
	}
	if SecretEqual("pepper-pepper-pepper-pepper-pepper", "sk_other", hash) {
		t.Fatal("expected mismatch")
	}
}

func TestAllowlist(t *testing.T) {
	if !IPAllowed(nil, "203.0.113.8") {
		t.Fatal("empty allowlist is open")
	}
	if !IPAllowed([]string{"203.0.113.0/24"}, "203.0.113.8") {
		t.Fatal("cidr should match")
	}
	if IPAllowed([]string{"198.51.100.10"}, "203.0.113.8") {
		t.Fatal("ip should not match")
	}
}

func TestBearer(t *testing.T) {
	id, secret, err := SplitBearer("ak_aa.sk_bb")
	if err != nil || id != "ak_aa" || secret != "sk_bb" {
		t.Fatal(err)
	}
	if _, _, err := SplitBearer("nope"); err == nil {
		t.Fatal("expected reject")
	}
}
