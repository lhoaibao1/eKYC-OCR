package api_license

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"strings"
)

func HashSecret(pepper, secret string) []byte {
	mac := hmac.New(sha256.New, []byte(pepper))
	_, _ = mac.Write([]byte(secret))
	return mac.Sum(nil)
}

func SecretEqual(pepper, secret string, hash []byte) bool {
	return hmac.Equal(HashSecret(pepper, secret), hash)
}

func NewCredentials() (clientID, secret string, err error) {
	id, err := randHex(16)
	if err != nil {
		return "", "", err
	}
	sec, err := randHex(32)
	if err != nil {
		return "", "", err
	}
	return "ak_" + id, "sk_" + sec, nil
}

func SplitBearer(token string) (clientID, secret string, err error) {
	clientID, secret, ok := strings.Cut(token, ".")
	if !ok || !strings.HasPrefix(clientID, "ak_") || !strings.HasPrefix(secret, "sk_") {
		return "", "", errors.New("invalid api credentials")
	}
	return clientID, secret, nil
}

func IPAllowed(allowlist []string, ip string) bool {
	if len(allowlist) == 0 {
		return true
	}
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return false
	}
	for _, item := range allowlist {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if strings.Contains(item, "/") {
			_, network, err := net.ParseCIDR(item)
			if err == nil && network.Contains(parsed) {
				return true
			}
			continue
		}
		if net.ParseIP(item) != nil && net.ParseIP(item).Equal(parsed) {
			return true
		}
	}
	return false
}

func randHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
