package artifact

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var ErrUnsafe = errors.New("archive is unsafe")

func SafeFilename(raw string) (string, error) {
	name := path.Base(strings.ReplaceAll(raw, "\\", "/"))
	if name == "." || name == "/" || name == "" || strings.Contains(name, "..") {
		return "", ErrUnsafe
	}
	if !strings.HasSuffix(name, ".tar.gz") {
		return "", ErrUnsafe
	}
	for _, c := range name {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '-', c == '_':
		default:
			return "", ErrUnsafe
		}
	}
	return name, nil
}

func ValidateArchive(raw []byte) error {
	_, err := walkArchive(raw, "")
	return err
}

func ExtractArchive(raw []byte, dest string) error {
	if err := os.MkdirAll(dest, 0o700); err != nil {
		return err
	}
	_, err := walkArchive(raw, dest)
	return err
}

func PackageVersion(raw []byte) (string, error) {
	tr, err := tarReader(raw)
	if err != nil {
		return "", err
	}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return "", errors.New("package has no version")
		}
		if err != nil {
			return "", err
		}
		name, err := cleanEntry(hdr.Name)
		if err != nil {
			return "", err
		}
		if name == "hub/VERSION" && hdr.Typeflag == tar.TypeReg {
			buf := make([]byte, 128)
			n, err := io.ReadFull(tr, buf)
			if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
				return "", err
			}
			version := strings.TrimSpace(string(buf[:n]))
			if version == "" || strings.ContainsAny(version, "\r\n") {
				return "", errors.New("package version is empty")
			}
			return version, nil
		}
	}
}

func walkArchive(raw []byte, dest string) (int, error) {
	tr, err := tarReader(raw)
	if err != nil {
		return 0, err
	}
	files := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			if files == 0 {
				return 0, ErrUnsafe
			}
			return files, nil
		}
		if err != nil {
			return 0, err
		}
		files++
		if files > 200 {
			return 0, ErrUnsafe
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeDir {
			return 0, ErrUnsafe
		}
		name, err := cleanEntry(hdr.Name)
		if err != nil {
			return 0, err
		}
		if strings.HasPrefix(name, "hub/data/") || name == "hub/data" || strings.HasPrefix(name, "hub/config/") || name == "hub/config" {
			if _, err := io.Copy(io.Discard, tr); err != nil {
				return 0, err
			}
			continue
		}
		if dest == "" {
			if _, err := io.Copy(io.Discard, io.LimitReader(tr, MaxBytes)); err != nil {
				return 0, err
			}
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		if !inside(dest, target) {
			return 0, ErrUnsafe
		}
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o700); err != nil {
				return 0, err
			}
			continue
		}
		if hdr.Size < 0 || hdr.Size > MaxBytes {
			return 0, ErrUnsafe
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return 0, err
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return 0, err
		}
		if _, err := io.Copy(f, io.LimitReader(tr, hdr.Size)); err != nil {
			f.Close()
			return 0, err
		}
		if err := f.Close(); err != nil {
			return 0, err
		}
	}
}

func tarReader(raw []byte) (*tar.Reader, error) {
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, ErrUnsafe
	}
	return tar.NewReader(zr), nil
}

func cleanEntry(name string) (string, error) {
	name = strings.ReplaceAll(name, "\\", "/")
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\x00") {
		return "", ErrUnsafe
	}
	clean := path.Clean(name)
	if clean == "." || strings.HasPrefix(clean, "../") || clean == ".." {
		return "", ErrUnsafe
	}
	return clean, nil
}

func inside(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
