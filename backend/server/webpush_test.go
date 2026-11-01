package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"math/big"
	"strings"
	"testing"
	"time"
)

// RFC 8291 Appendix A: the published example must come out byte for byte.
func TestEncryptPushRFC8291Example(t *testing.T) {
	d := func(s string) []byte {
		b, err := b64u.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	curve := ecdh.P256()
	as, err := curve.NewPrivateKey(d("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	if got := b64u.EncodeToString(as.PublicKey().Bytes()); got != "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8" {
		t.Fatalf("as_public %s", got)
	}
	ua, err := curve.NewPublicKey(d("BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := encryptPushWith([]byte("When I grow up, I want to be a watermelon"), ua, d("BTBZMqHH6r4Tts7J_aSIgg"), as, d("DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := b64u.EncodeToString(out); got != want {
		t.Fatalf("message\n got %s\nwant %s", got, want)
	}
}

// A phone (receiver side, written here independently) can read what encryptPush makes.
func TestEncryptPushRoundTrip(t *testing.T) {
	curve := ecdh.P256()
	uaPriv, _ := curve.GenerateKey(rand.Reader)
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	msg := []byte(`{"title":"Đơn được duyệt","body":"+450.000 đ"}`)
	out, err := encryptPush(msg, uaPriv.PublicKey().Bytes(), auth)
	if err != nil {
		t.Fatal(err)
	}
	salt, rs, idlen := out[:16], binary.BigEndian.Uint32(out[16:20]), int(out[20])
	if rs != 4096 || idlen != 65 {
		t.Fatalf("header rs=%d idlen=%d", rs, idlen)
	}
	asPub, err := curve.NewPublicKey(out[21 : 21+idlen])
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := uaPriv.ECDH(asPub)
	ikm := hmacSHA256(hmacSHA256(auth, secret), append(append(append([]byte("WebPush: info\x00"), uaPriv.PublicKey().Bytes()...), asPub.Bytes()...), 1))
	prk := hmacSHA256(salt, ikm)
	block, _ := aes.NewCipher(hmacSHA256(prk, append([]byte("Content-Encoding: aes128gcm\x00"), 1))[:16])
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, hmacSHA256(prk, append([]byte("Content-Encoding: nonce\x00"), 1))[:12], out[21+idlen:], nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain[:len(plain)-1]) != string(msg) || plain[len(plain)-1] != 2 {
		t.Fatalf("plain %q", plain)
	}
}

// The VAPID token verifies with the server's public key and names the push service.
func TestVapidJWT(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tok, err := vapidJWT(key, "https://web.push.apple.com", "https://app.3rdvn.io.vn", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatal(tok)
	}
	claims, _ := b64u.DecodeString(parts[1])
	if !strings.Contains(string(claims), `"aud":"https://web.push.apple.com"`) {
		t.Fatal(string(claims))
	}
	sig, _ := b64u.DecodeString(parts[2])
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if len(sig) != 64 || !ecdsa.Verify(&key.PublicKey, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("signature does not verify")
	}
}

func TestInboxLinks(t *testing.T) {
	if got := appPath("https://app.3rdvn.io.vn/campaigns/abc"); got != "/campaigns/abc" {
		t.Fatal(got)
	}
	if inboxLink("wallet_credited") != "/payment/wallet" || inboxLink("order_approved") != "/report/orders" || inboxLink("mgr_kyc_submitted") != "/setting/kyc" {
		t.Fatal("default links")
	}
	if plainNotify("📝 **A** đăng ký **B**") != "📝 A đăng ký B" {
		t.Fatal(plainNotify("📝 **A** đăng ký **B**"))
	}
}
