package signing

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"strings"
)

const Algorithm = "ed25519"

var ErrKey = errors.New("signing key is not configured")
var ErrSignature = errors.New("artifact signature is not valid")

type Signer struct {
	id   string
	priv ed25519.PrivateKey
	pub  ed25519.PublicKey
}

func (s *Signer) KeyID() string { return s.id }

func (s *Signer) PublicKey() ed25519.PublicKey { return s.pub }

func (s *Signer) Sign(message []byte) []byte {
	return ed25519.Sign(s.priv, message)
}

func (s *Signer) PublicBase64() string {
	return base64.StdEncoding.EncodeToString(s.pub)
}

func Load(source, keyID, privateKey, privateFile string) (*Signer, error) {
	source = strings.TrimSpace(source)
	if source == "" || source == "none" {
		return nil, nil
	}
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return nil, ErrKey
	}
	var raw []byte
	var err error
	switch source {
	case "env":
		raw, err = base64.StdEncoding.DecodeString(strings.TrimSpace(privateKey))
	case "file":
		raw, err = os.ReadFile(strings.TrimSpace(privateFile))
		if err == nil {
			raw, err = base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		}
	default:
		return nil, ErrKey
	}
	if err != nil {
		return nil, ErrKey
	}
	if len(raw) != ed25519.PrivateKeySize {
		return nil, ErrKey
	}
	priv := ed25519.PrivateKey(raw)
	pub := priv.Public().(ed25519.PublicKey)
	return &Signer{id: keyID, priv: priv, pub: pub}, nil
}

func Verify(pub ed25519.PublicKey, keyID, wantKeyID string, message, signature []byte) error {
	if keyID == "" || keyID != wantKeyID || len(pub) != ed25519.PublicKeySize {
		return ErrSignature
	}
	if !ed25519.Verify(pub, message, signature) {
		return ErrSignature
	}
	return nil
}
