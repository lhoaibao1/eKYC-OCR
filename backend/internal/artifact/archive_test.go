package artifact

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeFilename(t *testing.T) {
	if _, err := SafeFilename("notes.txt"); err == nil {
		t.Fatal("expected reject")
	}
	if _, err := SafeFilename("../../etc/passwd"); err == nil {
		t.Fatal("expected reject")
	}
	if _, err := SafeFilename("bad name.tar.gz"); err == nil {
		t.Fatal("expected reject")
	}
	name, err := SafeFilename(`..\3rdvn-hub-1.3.0.tar.gz`)
	if err != nil || name != "3rdvn-hub-1.3.0.tar.gz" {
		t.Fatalf("%s %v", name, err)
	}
}

func TestArchiveRejectsEscape(t *testing.T) {
	for _, name := range []string{"../evil", "/tmp/evil", "hub/app/link"} {
		raw := tarGz(t, map[string]entry{
			name: {body: "x", symlink: name == "hub/app/link"},
		})
		if err := ValidateArchive(raw); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	ok := tarGz(t, map[string]entry{
		"hub/VERSION":      {body: "1.3.0\n"},
		"hub/app/marker":   {body: "new"},
		"hub/data/secret":  {body: "nope"},
		"hub/config/token": {body: "nope"},
	})
	if err := ValidateArchive(ok); err != nil {
		t.Fatal(err)
	}
	ver, err := PackageVersion(ok)
	if err != nil || ver != "1.3.0" {
		t.Fatalf("%s %v", ver, err)
	}
	dest := t.TempDir()
	if err := ExtractArchive(ok, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "hub", "data", "secret")); !os.IsNotExist(err) {
		t.Fatal("data extracted")
	}
	if _, err := os.Stat(filepath.Join(dest, "hub", "config", "token")); !os.IsNotExist(err) {
		t.Fatal("config extracted")
	}
	got, err := os.ReadFile(filepath.Join(dest, "hub", "app", "marker"))
	if err != nil || string(got) != "new" {
		t.Fatalf("%q %v", got, err)
	}
	outside := filepath.Join(filepath.Dir(dest), "evil")
	if _, err := os.Stat(outside); !os.IsNotExist(err) {
		t.Fatal("wrote outside")
	}
}

func TestStoreRejectsBadKey(t *testing.T) {
	dir := t.TempDir()
	st, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := st.Put(strings.NewReader("hello"))
	if err != nil || blob.Checksum == "" || blob.Size != 5 {
		t.Fatal(err, blob)
	}
	if _, err := st.Path("../" + blob.Key); err == nil {
		t.Fatal("traversal")
	}
	if _, err := st.ReadAll("not-a-uuid"); err == nil {
		t.Fatal("bad key")
	}
}

type entry struct {
	body    string
	symlink bool
}

func tarGz(t *testing.T, files map[string]entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	for name, item := range files {
		hdr := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(item.body))}
		if item.symlink {
			hdr.Typeflag = tar.TypeSymlink
			hdr.Linkname = "/tmp/outside"
			hdr.Size = 0
		} else {
			hdr.Typeflag = tar.TypeReg
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if !item.symlink {
			if _, err := tw.Write([]byte(item.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
