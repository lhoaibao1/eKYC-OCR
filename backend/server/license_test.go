package server

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// The key is made once and never replaced; a license it signed checks out, a changed or expired one does not; a
// document message verifies only unchanged.
func TestLicenseAndDocSignature(t *testing.T) {
	wd, _ := os.Getwd()
	dir := t.TempDir()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)

	if _, err := loadSignKey(); err != errNoSignKey {
		t.Fatalf("no key yet: %v", err)
	}
	k, err := createSignKey()
	if err != nil {
		t.Fatal(err)
	}
	again, err := createSignKey()
	if err != nil || again.Fingerprint() != k.Fingerprint() {
		t.Fatal("the key was replaced")
	}
	if st, _ := os.Stat(signKeyFile); st.Mode().Perm() != 0o600 {
		t.Fatalf("key file mode %v", st.Mode().Perm())
	}

	today := time.Now().In(vnLocation())
	p := licensePayload{Format: licenseFormat, ID: "LIC-1", Company: "Công ty A", MaxUsers: 50, Modules: []string{}, IssuedAt: today.Format("2006-01-02"),
		ValidFrom: today.AddDate(0, 0, -1).Format("2006-01-02"), ValidUntil: today.AddDate(0, 0, 30).Format("2006-01-02")}
	sign := func(p licensePayload) licenseFile {
		msg, _ := json.Marshal(p)
		return licenseFile{Payload: p, KeyID: k.Fingerprint(), Signature: k.Sign(msg)}
	}
	f := sign(p)
	// Through a file and back, as an installation reads it.
	raw, _ := json.MarshalIndent(f, "", "  ")
	var read licenseFile
	if err := json.Unmarshal(raw, &read); err != nil {
		t.Fatal(err)
	}
	if c := checkLicense(read); !c.Valid || c.DaysLeft == nil || *c.DaysLeft != 30 {
		t.Fatalf("good license: %+v", c)
	}
	tampered := read
	tampered.Payload.MaxUsers = 5000
	if c := checkLicense(tampered); c.Valid {
		t.Fatal("a changed license passed")
	}
	old := p
	old.ValidUntil = today.AddDate(0, 0, -1).Format("2006-01-02")
	if c := checkLicense(sign(old)); c.Valid {
		t.Fatal("an expired license passed")
	}
	stranger := read
	stranger.KeyID = "0000-0000-0000-0000"
	if c := checkLicense(stranger); c.Valid {
		t.Fatal("a license from an unknown key passed")
	}

	msg := docMessage("ABC", "contract", "ref", "Hợp đồng PUCN/•••234", "deadbeef", 1)
	sig := k.Sign(msg)
	if !verifySigned(k.Fingerprint(), msg, sig) {
		t.Fatal("document signature did not verify")
	}
	if verifySigned(k.Fingerprint(), docMessage("ABC", "contract", "ref", "Hợp đồng PUCN/•••234", "deadbee0", 1), sig) {
		t.Fatal("a changed document verified")
	}
	if maskNumber("PUCN/079096001234") != "PUCN/•••••••••234" {
		t.Fatal(maskNumber("PUCN/079096001234"))
	}
}
