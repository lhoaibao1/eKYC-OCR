package signing

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestSignVerify(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw := base64.StdEncoding.EncodeToString(priv)
	signer, err := Load("env", "dev-1", raw, "")
	if err != nil || signer == nil {
		t.Fatal(err)
	}
	if signer.PublicBase64() == raw || signer.PublicBase64() != base64.StdEncoding.EncodeToString(pub) {
		t.Fatal("public key mixed with private")
	}
	msg := []byte("artifact-bytes")
	sig := signer.Sign(msg)
	if err := Verify(signer.PublicKey(), "dev-1", "dev-1", msg, sig); err != nil {
		t.Fatal(err)
	}
	if err := Verify(signer.PublicKey(), "dev-1", "dev-1", []byte("tampered"), sig); err == nil {
		t.Fatal("tamper accepted")
	}
	if err := Verify(signer.PublicKey(), "other", "dev-1", msg, sig); err == nil {
		t.Fatal("wrong key id accepted")
	}
	if err := Verify(signer.PublicKey(), "dev-1", "other", msg, sig); err == nil {
		t.Fatal("wrong expected key id accepted")
	}
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(other.Public().(ed25519.PublicKey), "dev-1", "dev-1", msg, sig); err == nil {
		t.Fatal("wrong key accepted")
	}
	if err := Verify(signer.PublicKey(), "dev-1", "dev-1", msg, []byte("nope")); err == nil {
		t.Fatal("bad signature accepted")
	}
	none, err := Load("none", "", "", "")
	if err != nil || none != nil {
		t.Fatal(none, err)
	}
	if _, err := Load("env", "dev-1", "%%%", ""); err == nil {
		t.Fatal("bad key accepted")
	}
	path := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(path, []byte(raw+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fromFile, err := Load("file", "dev-1", "", path)
	if err != nil || fromFile.KeyID() != "dev-1" {
		t.Fatal(err)
	}
}
