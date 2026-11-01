package server

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Web Push (owner, 2026-10-08: "cái thông báo cho có chứ có làm đc qq gì đâu"): the installed app gets real phone
// notifications — on iPhone (iOS 16.4+, app added to the Home Screen) and Android alike. Standard protocol, no
// third-party service: the message is encrypted for the phone (RFC 8291, aes128gcm) and signed with this server's
// VAPID key (RFC 8292); the browser vendor's push service (Apple, Google, Mozilla) only relays it.

var b64u = base64.RawURLEncoding

type vapidKeys struct {
	priv   *ecdsa.PrivateKey
	public string // uncompressed P-256 point, base64url — what the app passes to pushManager.subscribe
}

// vapid loads this server's key pair from SQLite, creating it the first time.
func (s *Server) vapid(ctx context.Context) (*vapidKeys, error) {
	if _, err := s.lite.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS push_vapid (id INTEGER PRIMARY KEY CHECK (id = 1), private_pem TEXT NOT NULL, public_b64 TEXT NOT NULL)`); err != nil {
		return nil, err
	}
	var privPEM, pub string
	err := s.lite.db.QueryRowContext(ctx, `SELECT private_pem, public_b64 FROM push_vapid WHERE id = 1`).Scan(&privPEM, &pub)
	if err != nil {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			return nil, err
		}
		privPEM = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}))
		pub = b64u.EncodeToString(uncompressed(&key.PublicKey))
		if _, err := s.lite.db.ExecContext(ctx, `INSERT OR IGNORE INTO push_vapid (id, private_pem, public_b64) VALUES (1, ?, ?)`, privPEM, pub); err != nil {
			return nil, err
		}
		// Another process may have won the race: read back what is stored.
		if err := s.lite.db.QueryRowContext(ctx, `SELECT private_pem, public_b64 FROM push_vapid WHERE id = 1`).Scan(&privPEM, &pub); err != nil {
			return nil, err
		}
	}
	block, _ := pem.Decode([]byte(privPEM))
	if block == nil {
		return nil, errors.New("vapid: bad key")
	}
	key, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	return &vapidKeys{priv: key, public: pub}, nil
}

func uncompressed(p *ecdsa.PublicKey) []byte {
	k, err := p.ECDH()
	if err != nil {
		return nil
	}
	return k.Bytes()
}

// vapidJWT signs the claim set for one push service origin (ES256, raw r||s).
func vapidJWT(key *ecdsa.PrivateKey, audience, subject string, exp time.Time) (string, error) {
	head := b64u.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	claims, _ := json.Marshal(map[string]any{"aud": audience, "exp": exp.Unix(), "sub": subject})
	unsigned := head + "." + b64u.EncodeToString(claims)
	sum := sha256.Sum256([]byte(unsigned))
	r, sv, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	sv.FillBytes(sig[32:])
	return unsigned + "." + b64u.EncodeToString(sig), nil
}

func hmacSHA256(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(data)
	return m.Sum(nil)
}

// encryptPush encrypts one message for a subscription (RFC 8291 §3.4, one aes128gcm record).
func encryptPush(payload, uaPublic, authSecret []byte) ([]byte, error) {
	curve := ecdh.P256()
	ua, err := curve.NewPublicKey(uaPublic)
	if err != nil {
		return nil, fmt.Errorf("p256dh: %w", err)
	}
	as, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return encryptPushWith(payload, ua, authSecret, as, salt)
}

func encryptPushWith(payload []byte, ua *ecdh.PublicKey, authSecret []byte, as *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	secret, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPublic := as.PublicKey().Bytes()
	// IKM = HKDF(auth_secret, ecdh_secret, "WebPush: info" || 0 || ua_public || as_public, 32)
	prkKey := hmacSHA256(authSecret, secret)
	info := append(append(append([]byte("WebPush: info\x00"), ua.Bytes()...), asPublic...), 1)
	ikm := hmacSHA256(prkKey, info)
	prk := hmacSHA256(salt, ikm)
	cek := hmacSHA256(prk, append([]byte("Content-Encoding: aes128gcm\x00"), 1))[:16]
	nonce := hmacSHA256(prk, append([]byte("Content-Encoding: nonce\x00"), 1))[:12]
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain := append(append([]byte{}, payload...), 2) // 0x02: last (and only) record
	sealed := gcm.Seal(nil, nonce, plain, nil)
	var out bytes.Buffer
	out.Write(salt)
	_ = binary.Write(&out, binary.BigEndian, uint32(4096))
	out.WriteByte(byte(len(asPublic)))
	out.Write(asPublic)
	out.Write(sealed)
	return out.Bytes(), nil
}

type pushSub struct {
	ID       string
	Endpoint string
	P256dh   string
	Auth     string
}

var errPushGone = errors.New("push subscription gone")

// sendPush delivers one message to one subscription. errPushGone means the phone dropped it (delete it).
func (s *Server) sendPush(ctx context.Context, keys *vapidKeys, sub pushSub, payload []byte) error {
	ua, err := b64u.DecodeString(strings.TrimRight(sub.P256dh, "="))
	if err != nil {
		return err
	}
	auth, err := b64u.DecodeString(strings.TrimRight(sub.Auth, "="))
	if err != nil {
		return err
	}
	body, err := encryptPush(payload, ua, auth)
	if err != nil {
		return err
	}
	u, err := url.Parse(sub.Endpoint)
	if err != nil || u.Scheme != "https" {
		return errPushGone
	}
	jwt, err := vapidJWT(keys.priv, u.Scheme+"://"+u.Host, "https://app.3rdvn.io.vn", time.Now().Add(12*time.Hour))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "high")
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+keys.public)
	client := &http.Client{Timeout: 15 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return errPushGone
	case res.StatusCode >= 300:
		return fmt.Errorf("push %d: %s", res.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}
