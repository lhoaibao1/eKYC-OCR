package server

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
)

// fakeDevice plays a platform authenticator (Touch ID / Face ID) with a P-256 key, attestation "none".
type fakeDevice struct {
	key     *ecdsa.PrivateKey
	id      []byte
	counter uint32
}

const passkeyTestHost = "localhost:3000"

var b64 = base64.RawURLEncoding

func (d *fakeDevice) clientData(kind, challenge string) []byte {
	raw, _ := json.Marshal(map[string]string{"type": kind, "challenge": challenge, "origin": "http://" + passkeyTestHost})
	return raw
}

func (d *fakeDevice) create(t *testing.T, challenge string) json.RawMessage {
	t.Helper()
	pub := d.key.PublicKey
	cose, err := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: pub.X.FillBytes(make([]byte, 32)), -3: pub.Y.FillBytes(make([]byte, 32))})
	if err != nil {
		t.Fatal(err)
	}
	rp := sha256.Sum256([]byte("localhost"))
	auth := append([]byte{}, rp[:]...)
	auth = append(auth, 0x01|0x04|0x40, 0, 0, 0, 0) // UP, UV, AT; counter 0
	auth = append(auth, make([]byte, 16)...)        // AAGUID
	auth = binary.BigEndian.AppendUint16(auth, uint16(len(d.id)))
	auth = append(auth, d.id...)
	auth = append(auth, cose...)
	att, err := cbor.Marshal(map[string]any{"fmt": "none", "attStmt": map[string]any{}, "authData": auth})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"id": b64.EncodeToString(d.id), "rawId": b64.EncodeToString(d.id), "type": "public-key",
		"authenticatorAttachment": "platform",
		"response":                map[string]string{"clientDataJSON": b64.EncodeToString(d.clientData("webauthn.create", challenge)), "attestationObject": b64.EncodeToString(att)}})
	return raw
}

func (d *fakeDevice) get(t *testing.T, challenge string, user uuid.UUID) json.RawMessage {
	t.Helper()
	rp := sha256.Sum256([]byte("localhost"))
	auth := append([]byte{}, rp[:]...)
	auth = append(auth, 0x01|0x04)
	auth = binary.BigEndian.AppendUint32(auth, d.counter)
	cd := d.clientData("webauthn.get", challenge)
	h := sha256.Sum256(cd)
	digest := sha256.Sum256(append(append([]byte{}, auth...), h[:]...))
	sig, err := ecdsa.SignASN1(rand.Reader, d.key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"id": b64.EncodeToString(d.id), "rawId": b64.EncodeToString(d.id), "type": "public-key",
		"response": map[string]string{"clientDataJSON": b64.EncodeToString(cd), "authenticatorData": b64.EncodeToString(auth),
			"signature": b64.EncodeToString(sig), "userHandle": b64.EncodeToString(user[:])}})
	return raw
}

func TestPasskeyTurnOnSignInAndRemove(t *testing.T) {
	s, _, tenant := bootSignupServer(t)
	ctx := context.Background()
	if err := s.lite.ensureFixedRoles(ctx, tenant); err != nil {
		t.Fatal(err)
	}
	var rid string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT id FROM roles WHERE tenant_id = ? AND code = ?`, tenant.String(), "publisher").Scan(&rid)
	var tag [4]byte
	_, _ = rand.Read(tag[:])
	email := "passkey-" + hex.EncodeToString(tag[:]) + "@example.test"
	if _, err := s.createPublisherAccount(ctx, tenant, "Pass Key", email, "password-123", uuid.MustParse(rid), "", memberProfile{}); err != nil {
		t.Fatal(err)
	}
	user, err := s.q.GetUserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	call := func(h http.HandlerFunc, method string, body any, asUser bool, param string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "/", bytes.NewReader(raw))
		req.Host = passkeyTestHost
		req.Header.Set("Content-Type", "application/json")
		if asUser {
			req = req.WithContext(platformhttp.WithUser(req.Context(), user.ID))
		}
		if param != "" {
			rc := chi.NewRouteContext()
			rc.URLParams.Add("id", param)
			req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		return rec
	}
	type started struct {
		Ticket  string `json:"ticket"`
		Options struct {
			PublicKey struct {
				Challenge string `json:"challenge"`
			} `json:"publicKey"`
		} `json:"options"`
	}
	start := func(rec *httptest.ResponseRecorder) started {
		t.Helper()
		var out struct{ Data started }
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Data.Ticket == "" || out.Data.Options.PublicKey.Challenge == "" {
			t.Fatalf("start: %d %s", rec.Code, rec.Body)
		}
		return out.Data
	}

	if rec := call(s.passkeyRegisterStart, http.MethodPost, map[string]string{"password": "wrong"}, true, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("turning on with a wrong password: %d", rec.Code)
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	dev := &fakeDevice{key: key, id: []byte("device-credential-01")}
	reg := start(call(s.passkeyRegisterStart, http.MethodPost, map[string]string{"password": "password-123"}, true, ""))
	if rec := call(s.passkeyRegisterFinish, http.MethodPost, map[string]any{"ticket": reg.Ticket, "name": "MacBook · Touch ID", "credential": dev.create(t, reg.Options.PublicKey.Challenge)}, true, ""); rec.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", rec.Code, rec.Body)
	}
	list, _ := s.lite.passkeysOf(ctx, user.ID)
	if len(list) != 1 || list[0].Name != "MacBook · Touch ID" {
		t.Fatalf("saved passkeys: %+v", list)
	}

	known := func(id string) bool {
		var out struct{ Data struct{ Known bool } }
		_ = json.Unmarshal(call(s.passkeyKnown, http.MethodPost, map[string]string{"id": id}, false, "").Body.Bytes(), &out)
		return out.Data.Known
	}
	if !known(list[0].ID) || known("not-a-key") {
		t.Fatal("known answers wrong")
	}
	dev.counter = 1
	login := start(call(s.passkeyLoginStart, http.MethodPost, map[string]any{}, false, ""))
	cred := dev.get(t, login.Options.PublicKey.Challenge, user.ID)
	rec := call(s.passkeyLoginFinish, http.MethodPost, map[string]any{"ticket": login.Ticket, "credential": cred}, false, "")
	if rec.Code != http.StatusOK || len(rec.Result().Cookies()) == 0 {
		t.Fatalf("passkey sign-in: %d %s", rec.Code, rec.Body)
	}
	if rec := call(s.passkeyLoginFinish, http.MethodPost, map[string]any{"ticket": login.Ticket, "credential": cred}, false, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a spent ticket was accepted again: %d", rec.Code)
	}
	// Same counter again looks like a copied key: refused.
	login = start(call(s.passkeyLoginStart, http.MethodPost, map[string]any{}, false, ""))
	if rec := call(s.passkeyLoginFinish, http.MethodPost, map[string]any{"ticket": login.Ticket, "credential": dev.get(t, login.Options.PublicKey.Challenge, user.ID)}, false, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a repeated sign counter was accepted: %d", rec.Code)
	}
	// Someone else's key cannot sign in as this person.
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	stranger := &fakeDevice{key: other, id: dev.id, counter: 9}
	login = start(call(s.passkeyLoginStart, http.MethodPost, map[string]any{}, false, ""))
	if rec := call(s.passkeyLoginFinish, http.MethodPost, map[string]any{"ticket": login.Ticket, "credential": stranger.get(t, login.Options.PublicKey.Challenge, user.ID)}, false, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a forged signature was accepted: %d", rec.Code)
	}

	if rec := call(s.deletePasskey, http.MethodDelete, nil, true, list[0].ID); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if known(list[0].ID) {
		t.Fatal("a removed passkey is still known")
	}
	dev.counter = 20
	login = start(call(s.passkeyLoginStart, http.MethodPost, map[string]any{}, false, ""))
	if rec := call(s.passkeyLoginFinish, http.MethodPost, map[string]any{"ticket": login.Ticket, "credential": dev.get(t, login.Options.PublicKey.Challenge, user.ID)}, false, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a removed passkey still signs in: %d", rec.Code)
	}

	// Removed, then turned on again, on two devices at once (iPhone + MacBook): both stay.
	for i, name := range []string{"iPhone · Face ID", "MacBook · Touch ID"} {
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		d := &fakeDevice{key: key, id: []byte("device-credential-1" + string(rune('a'+i)))}
		reg := start(call(s.passkeyRegisterStart, http.MethodPost, map[string]string{"password": "password-123"}, true, ""))
		if rec := call(s.passkeyRegisterFinish, http.MethodPost, map[string]any{"ticket": reg.Ticket, "name": name, "credential": d.create(t, reg.Options.PublicKey.Challenge)}, true, ""); rec.Code != http.StatusCreated {
			t.Fatalf("turn on %s again: %d %s", name, rec.Code, rec.Body)
		}
	}
	if list, _ := s.lite.passkeysOf(ctx, user.ID); len(list) != 2 {
		t.Fatalf("two devices expected, got %d", len(list))
	}
}
