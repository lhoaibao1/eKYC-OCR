package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

const MaxBytes int64 = 128 << 20

var ErrTooLarge = errors.New("artifact is too large")
var ErrKey = errors.New("invalid storage key")

type Blob struct {
	Key      string
	Size     int64
	Checksum string
}

type Local struct {
	dir string
}

func Open(dir string) (*Local, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errors.New("artifact directory is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Local{dir: dir}, nil
}

func (s *Local) Put(r io.Reader) (Blob, error) {
	key := uuid.NewString()
	tmp, err := os.CreateTemp(s.dir, ".up-*")
	if err != nil {
		return Blob{}, err
	}
	tmpName := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(tmpName)
		}
	}()
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, hash), io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return Blob{}, err
	}
	if n > MaxBytes {
		return Blob{}, ErrTooLarge
	}
	if n == 0 {
		return Blob{}, errors.New("artifact is empty")
	}
	if err := tmp.Chmod(0o600); err != nil {
		return Blob{}, err
	}
	if err := tmp.Close(); err != nil {
		return Blob{}, err
	}
	final := filepath.Join(s.dir, key)
	if err := os.Rename(tmpName, final); err != nil {
		return Blob{}, err
	}
	ok = true
	return Blob{Key: key, Size: n, Checksum: hex.EncodeToString(hash.Sum(nil))}, nil
}

func (s *Local) Path(key string) (string, error) {
	if _, err := uuid.Parse(key); err != nil || strings.Contains(key, "..") {
		return "", ErrKey
	}
	path := filepath.Join(s.dir, key)
	if filepath.Dir(path) != s.dir {
		return "", ErrKey
	}
	return path, nil
}

func (s *Local) Open(key string) (*os.File, error) {
	path, err := s.Path(key)
	if err != nil {
		return nil, err
	}
	return os.Open(path)
}

func (s *Local) Delete(key string) error {
	path, err := s.Path(key)
	if err != nil {
		return err
	}
	err = os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (s *Local) ReadAll(key string) ([]byte, error) {
	f, err := s.Open(key)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, MaxBytes+1))
}
