package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"
)

// 3RDVN's signing key (owner, 2026-10-22: "license có chữ ký số bên t" — answered: HUB makes the key). One Ed25519
// key pair: the private half stays in secrets/3rdvn-sign.key (root only, never sent anywhere, not in backups — keep an
// offline copy), the public half and its fingerprint are shown so anyone can check a license or a document. It signs
// software licenses (license_http.go) and HUB's documents (doc_sign.go).
const signKeyFile = "secrets/3rdvn-sign.key"

var signKeyMu sync.Mutex

type signKey struct {
	priv ed25519.PrivateKey
	pub  ed25519.PublicKey
}

// fingerprint: the first 16 hex characters of SHA-256 of the public key, grouped for reading aloud.
func keyFingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	h := strings.ToUpper(hex.EncodeToString(sum[:8]))
	return h[0:4] + "-" + h[4:8] + "-" + h[8:12] + "-" + h[12:16]
}

func (k *signKey) Fingerprint() string { return keyFingerprint(k.pub) }
func (k *signKey) PublicB64() string   { return base64.StdEncoding.EncodeToString(k.pub) }
func (k *signKey) Sign(msg []byte) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(k.priv, msg))
}

var errNoSignKey = errors.New("chưa có khóa ký 3RDVN")

// loadSignKey reads the key; errNoSignKey when it was never made.
func loadSignKey() (*signKey, error) {
	raw, err := os.ReadFile(signKeyFile)
	if os.IsNotExist(err) {
		return nil, errNoSignKey
	}
	if err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, errors.New("khóa ký 3RDVN bị hỏng")
	}
	priv := ed25519.PrivateKey(b)
	return &signKey{priv: priv, pub: priv.Public().(ed25519.PublicKey)}, nil
}

// createSignKey makes the key once; it never replaces an existing one.
func createSignKey() (*signKey, error) {
	signKeyMu.Lock()
	defer signKeyMu.Unlock()
	if k, err := loadSignKey(); err == nil {
		return k, nil
	} else if !errors.Is(err, errNoSignKey) {
		return nil, err
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll("secrets", 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(signKeyFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(priv) + "\n"); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return &signKey{priv: priv, pub: pub}, nil
}

// trustedKeys: this server's own public key plus any listed in secrets/trusted-sign-keys (one base64 key per line),
// keyed by fingerprint.
func trustedKeys() map[string]ed25519.PublicKey {
	out := map[string]ed25519.PublicKey{}
	if k, err := loadSignKey(); err == nil {
		out[k.Fingerprint()] = k.pub
	}
	if raw, err := os.ReadFile("secrets/trusted-sign-keys"); err == nil {
		for _, line := range strings.Split(string(raw), "\n") {
			if b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(line)); err == nil && len(b) == ed25519.PublicKeySize {
				out[keyFingerprint(b)] = ed25519.PublicKey(b)
			}
		}
	}
	return out
}

func verifySigned(fp string, msg []byte, sigB64 string) bool {
	pub, ok := trustedKeys()[fp]
	if !ok {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	return err == nil && ed25519.Verify(pub, msg, sig)
}
