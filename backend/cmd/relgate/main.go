package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/3rdvn/affiliate-saas/backend/internal/artifact"
	"github.com/3rdvn/affiliate-saas/backend/internal/signing"
	"github.com/3rdvn/affiliate-saas/backend/internal/updater"
	"github.com/3rdvn/affiliate-saas/backend/server"
)

func main() {
	if len(os.Args) < 2 {
		os.Exit(2)
	}
	switch os.Args[1] {
	case "mkuser":
		mkuser()
	case "inspect":
		inspect()
	case "apply":
		apply()
	case "signbad":
		signbad()
	default:
		os.Exit(2)
	}
}

func mkuser() {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		fail(err)
	}
	defer pool.Close()
	id, err := server.CreateActiveUser(ctx, pool, os.Getenv("RELGATE_EMAIL"), os.Getenv("RELGATE_PASSWORD"), "Release validation")
	if err != nil {
		fail(err)
	}
	if err := server.GrantPlatform(ctx, pool, id, "owner"); err != nil {
		fail(err)
	}
	fmt.Println(id.String())
}

func inspect() {
	raw := read(os.Args[2])
	if err := artifact.ValidateArchive(raw); err != nil {
		fail(err)
	}
	ver, err := artifact.PackageVersion(raw)
	if err != nil {
		fail(err)
	}
	sum := sha256.Sum256(raw)
	fmt.Printf("%s %s %d\n", ver, hex.EncodeToString(sum[:]), len(raw))
}

func apply() {
	raw := read(os.Args[2])
	pub, err := base64.StdEncoding.DecodeString(os.Args[7])
	if err != nil {
		fail(err)
	}
	sig, err := base64.StdEncoding.DecodeString(os.Args[6])
	if err != nil {
		fail(err)
	}
	out := updater.Apply(os.Args[3], raw, updater.Input{
		ExpectedVersion:  os.Args[4],
		ExpectedChecksum: os.Args[5],
		Signature:        sig,
		PublicKey:        ed25519.PublicKey(pub),
		KeyID:            os.Args[8],
		SignatureKeyID:   os.Args[8],
		HealthCommand:    os.Args[9],
	})
	enc := json.NewEncoder(os.Stdout)
	_ = enc.Encode(out)
	if out.Result != os.Getenv("RELGATE_EXPECT") {
		os.Exit(1)
	}
}

func signbad() {
	signer, err := signing.Load(os.Getenv("SIGNING_KEY_SOURCE"), os.Getenv("SIGNING_KEY_ID"), os.Getenv("SIGNING_PRIVATE_KEY"), os.Getenv("SIGNING_PRIVATE_KEY_FILE"))
	if err != nil || signer == nil {
		fail(err)
	}
	raw := badPackage()
	sig := signer.Sign(raw)
	if err := os.WriteFile(os.Args[2], raw, 0o600); err != nil {
		fail(err)
	}
	fmt.Println(base64.StdEncoding.EncodeToString(sig))
}

func badPackage() []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	files := map[string]string{
		"hub/VERSION":           "1.0.2\n",
		"hub/SCHEMA":            "1\n",
		"hub/app/BUILD_VERSION": "1.0.2\n",
		"hub/app/FAIL_HEALTH":   "x\n",
		"hub/app/marker":        "rollback-drill\n",
	}
	for name, body := range files {
		hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			fail(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			fail(err)
		}
	}
	if err := tw.Close(); err != nil {
		fail(err)
	}
	if err := zw.Close(); err != nil {
		fail(err)
	}
	return buf.Bytes()
}

func read(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		fail(err)
	}
	return b
}

func fail(err error) {
	msg := "relgate failed"
	if err != nil {
		s := err.Error()
		if !strings.Contains(s, "postgres://") && !strings.Contains(strings.ToLower(s), "password") && !strings.Contains(s, "SECRET") {
			msg = s
		}
	}
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}
