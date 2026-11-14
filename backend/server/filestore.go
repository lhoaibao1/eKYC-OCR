package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Files on RustFS (owner, 2026-10-22). Every file HUB keeps lives in one of these areas. Private areas (eKYC photos,
// contracts, lost-order evidence, avatars) go to hub-private and are always stored sealed — eKYC and lost-order files
// are sealed already on disk, contracts and avatars are sealed on the way up — and are only ever read through HUB's
// own permission-checked endpoints, never by a bucket URL. Public areas (campaign art, logos and brand images) go to
// hub-public as they are.
//
// Writing keeps the local copy as before (the rollback) and puts the same file on RustFS; a failed upload is only
// logged and the hourly sync puts it up later. Reading comes from RustFS once secrets/files-mode says on
// (after files-sync + files-verify), and falls back to the local copy whenever RustFS cannot answer.
//
// RustFS only (owner, 2026-11-14: "xài RustFS mà trong code vẫn còn 1 đống?"): files-mode "only" drops the local
// copy — putFile writes RustFS alone (a failed upload is an error, nothing is kept half-stored), and after
// `bin/api files-drop-local` the data folders hold only HUB's eKYC key. Avatars and the asset sweep then look files
// up on RustFS (fileStamp / listArea), the nightly backup packs them from RustFS, and scripts/uat-refresh copies them
// to UAT with `bin/api files-export`. Rollback: files-mode "on" + `bin/api files-export data` + restart.
type fileArea struct {
	key    string // folder in the bucket
	public bool
	seal   bool // seal before upload (not sealed on disk)
	dir    func(*Server) string
}

var (
	areaKYC       = fileArea{key: "kyc", dir: (*Server).kycDir}
	areaContracts = fileArea{key: "contracts", seal: true, dir: (*Server).contractDir}
	areaLost      = fileArea{key: "lost-orders", dir: (*Server).lostDir}
	areaAvatars   = fileArea{key: "avatars", seal: true, dir: (*Server).avatarDir}
	areaArt       = fileArea{key: "campaign-art", public: true, dir: (*Server).offerArtDir}
	areaBrand     = fileArea{key: "branding", public: true, dir: (*Server).brandDir}
	fileAreas     = []fileArea{areaKYC, areaContracts, areaLost, areaAvatars, areaArt, areaBrand, areaFinance}
)

func (a fileArea) bucket() string {
	if a.public {
		return "hub-public"
	}
	return "hub-private"
}

func (a fileArea) objectKey(name string) string { return a.key + "/" + filepath.Base(name) }

// skip: files that never leave the server — HUB's own key, temp files.
func (a fileArea) skip(name string) bool {
	return (a.key == "kyc" && name == "key") || strings.HasSuffix(name, ".tmp") || strings.HasPrefix(name, ".")
}

var (
	storeOnce sync.Once
	storeC    *s3Client
	storeRead bool
	storeOnly bool // files-mode "only": no local copy
)

// store: the RustFS client (nil when not configured) and whether reads come from it.
func (s *Server) store() (*s3Client, bool) {
	storeOnce.Do(func() {
		storeC = loadS3()
		// The read switch: S3_FILES=on, or the word "on" in secrets/files-mode (rollback: "off"); "only" also stops
		// keeping the local copy.
		raw, _ := os.ReadFile("secrets/files-mode")
		mode := strings.TrimSpace(string(raw))
		if v := s3Setting("S3_FILES"); v != "" {
			mode = v
		}
		storeRead = storeC != nil && (mode == "on" || mode == "only")
		storeOnly = storeC != nil && mode == "only"
	})
	return storeC, storeRead
}

// s3Setting reads one more key of secrets/s3.env (or the environment).
func s3Setting(k string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	raw, err := os.ReadFile("secrets/s3.env")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if key, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok && strings.TrimSpace(key) == k {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// filesOnlyOnStore: files-mode "only" — RustFS holds the files, the disk keeps no copy.
func (s *Server) filesOnlyOnStore() bool {
	c, _ := s.store()
	return c != nil && storeOnly
}

// putFile writes a file locally (as before) and to RustFS; with files-mode "only" to RustFS alone.
func (s *Server) putFile(ctx context.Context, a fileArea, name string, data []byte, perm os.FileMode) error {
	if s.filesOnlyOnStore() {
		if err := s.uploadFile(ctx, a, name, data); err != nil {
			return err
		}
		s.noteStamp(a, filepath.Base(name), time.Now(), true)
		return nil
	}
	dir := a.dir(s)
	mode := os.FileMode(0o750)
	if !a.public {
		mode = 0o700
	}
	if err := os.MkdirAll(dir, mode); err != nil {
		return err
	}
	path := filepath.Join(dir, filepath.Base(name))
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = s.uploadFile(ctx, a, name, data)
	return nil
}

func (s *Server) uploadFile(ctx context.Context, a fileArea, name string, data []byte) error {
	c, _ := s.store()
	if c == nil {
		return nil
	}
	body := data
	if a.seal {
		sealed, err := s.sealSecret(data)
		if err != nil {
			log.Printf("filestore seal %s/%s: %v", a.key, name, err)
			return err
		}
		body = sealed
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	if err := c.Put(ctx, a.bucket(), a.objectKey(name), body, "application/octet-stream"); err != nil {
		if storeOnly {
			s.storageAlert("upload", "File không lưu được lên RustFS", fmt.Sprintf("File %s/%s không lưu được lên RustFS (%v); người dùng được báo lỗi và phải tải lại. Kiểm tra RustFS (container 3rdvn-storage).", a.key, name, trim(err.Error(), 200)))
		} else {
			s.storageAlert("upload", "File chưa lên được RustFS", fmt.Sprintf("File %s/%s chưa lưu được lên RustFS (%v). File vẫn có trên đĩa và người dùng vẫn xem được; HUB tự thử lại mỗi giờ.", a.key, name, trim(err.Error(), 200)))
		}
		return err
	}
	return nil
}

var errFileNotFound = os.ErrNotExist

// getFile reads a file: from RustFS when switched on, otherwise (or when RustFS fails) from the local copy. The time
// is the local copy's, for caching headers; zero when only RustFS has it.
func (s *Server) getFile(ctx context.Context, a fileArea, name string) ([]byte, time.Time, error) {
	name = filepath.Base(name)
	var mod time.Time
	local := filepath.Join(a.dir(s), name)
	if st, err := os.Stat(local); err == nil {
		mod = st.ModTime()
	}
	if c, read := s.store(); read {
		body, err := c.Get(ctx, a.bucket(), a.objectKey(name))
		if err == nil && a.seal {
			body, err = s.openSecret(body)
		}
		if err == nil {
			return body, mod, nil
		}
		if !strings.Contains(err.Error(), "404") {
			log.Printf("filestore get %s/%s: %v (served from disk)", a.key, name, err)
		}
	}
	data, err := os.ReadFile(local)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, mod, errFileNotFound
		}
		return nil, mod, err
	}
	return data, mod, nil
}

// serveFile answers with a stored file. ServeContent handles ranges, If-Modified-Since and — with the ETag from the
// content — If-None-Match, so a URL that keeps its name is revalidated rather than served stale.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, a fileArea, name string) bool {
	data, mod, err := s.getFile(r.Context(), a, name)
	if err != nil {
		return false
	}
	serveBytes(w, r, filepath.Base(name), mod, data)
	return true
}

func serveBytes(w http.ResponseWriter, r *http.Request, name string, mod time.Time, data []byte) {
	sum := sha256.Sum256(data)
	w.Header().Set("ETag", fmt.Sprintf(`"%x"`, sum[:12]))
	http.ServeContent(w, r, name, mod, bytes.NewReader(data))
}

// deleteFile removes a file locally and on RustFS.
func (s *Server) deleteFile(ctx context.Context, a fileArea, name string) {
	_ = os.Remove(filepath.Join(a.dir(s), filepath.Base(name)))
	s.noteStamp(a, filepath.Base(name), time.Time{}, false)
	if c, _ := s.store(); c != nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if err := c.Delete(ctx, a.bucket(), a.objectKey(name)); err != nil {
			log.Printf("filestore delete %s/%s: %v", a.key, name, err)
		}
	}
}

// areaOfPath: the area a local path belongs to (for code that works with paths).
func (s *Server) areaOfPath(path string) (fileArea, bool) {
	dir := filepath.Clean(filepath.Dir(path))
	for _, a := range fileAreas {
		if filepath.Clean(a.dir(s)) == dir {
			return a, true
		}
	}
	return fileArea{}, false
}

// ---- copying and checking ----

type fileSyncReport struct {
	Area       string
	Local      int
	Uploaded   int
	Verified   int
	Mismatched []string
	Missing    []string
}

// SyncFiles puts every local file that RustFS does not have yet; with verify it also downloads every file, unseals
// it and compares it byte for byte with the local copy.
func (s *Server) SyncFiles(ctx context.Context, verify bool) ([]fileSyncReport, error) {
	c, _ := s.store()
	if c == nil {
		return nil, fmt.Errorf("object storage is not configured")
	}
	var out []fileSyncReport
	for _, a := range fileAreas {
		rep := fileSyncReport{Area: a.key}
		entries, err := os.ReadDir(a.dir(s))
		if err != nil && !os.IsNotExist(err) {
			return out, err
		}
		have := map[string]bool{}
		keys, err := c.List(ctx, a.bucket(), a.key+"/")
		if err != nil {
			return out, fmt.Errorf("%s: %w", a.key, err)
		}
		for _, k := range keys {
			have[k] = true
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !e.Type().IsRegular() || a.skip(name) {
				continue
			}
			rep.Local++
			data, err := os.ReadFile(filepath.Join(a.dir(s), name))
			if err != nil {
				return out, err
			}
			if !have[a.objectKey(name)] {
				s.uploadFile(ctx, a, name, data)
				rep.Uploaded++
			}
			if verify {
				body, err := c.Get(ctx, a.bucket(), a.objectKey(name))
				if err == nil && a.seal {
					body, err = s.openSecret(body)
				}
				switch {
				case err != nil:
					rep.Missing = append(rep.Missing, name)
				case sha256.Sum256(body) != sha256.Sum256(data):
					rep.Mismatched = append(rep.Mismatched, name)
				default:
					rep.Verified++
				}
			}
		}
		sort.Strings(rep.Missing)
		sort.Strings(rep.Mismatched)
		out = append(out, rep)
	}
	return out, nil
}

// RunFileSyncLoop puts up, every hour, anything an upload missed.
func (s *Server) RunFileSyncLoop(ctx context.Context) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if c, _ := s.store(); c == nil {
			continue
		}
		s.checkDisk()
		if reps, err := s.SyncFiles(ctx, false); err != nil {
			s.storageAlert("sync", "Không đồng bộ được với RustFS", fmt.Sprintf("Lần đồng bộ file mỗi giờ lỗi: %v. Kiểm tra RustFS (container 3rdvn-storage) còn chạy không.", trim(err.Error(), 200)))
		} else {
			for _, r := range reps {
				if r.Uploaded > 0 {
					log.Printf("filestore sync %s: uploaded %d", r.Area, r.Uploaded)
				}
			}
		}
	}
}

// FilesSelfTest writes a small file into every area through the normal path, reads it straight back from RustFS
// (unsealed where sealed), checks it, checks a private object is not stored in the clear, and deletes it again.
func (s *Server) FilesSelfTest(ctx context.Context) ([]string, error) {
	c, _ := s.store()
	if c == nil {
		return nil, fmt.Errorf("object storage is not configured")
	}
	var out []string
	for _, a := range fileAreas {
		name := fmt.Sprintf("selftest-%d.bin", time.Now().UnixNano())
		want := []byte("%PDF-selftest " + a.key + " " + name)
		if err := s.putFile(ctx, a, name, want, 0o600); err != nil {
			return out, fmt.Errorf("%s put: %w", a.key, err)
		}
		raw, err := c.Get(ctx, a.bucket(), a.objectKey(name))
		if err != nil {
			s.deleteFile(ctx, a, name)
			return out, fmt.Errorf("%s get: %w", a.key, err)
		}
		got := raw
		if a.seal {
			if bytes.Contains(raw, []byte("%PDF")) {
				s.deleteFile(ctx, a, name)
				return out, fmt.Errorf("%s: stored in the clear", a.key)
			}
			if got, err = s.openSecret(raw); err != nil {
				s.deleteFile(ctx, a, name)
				return out, fmt.Errorf("%s unseal: %w", a.key, err)
			}
		}
		if !bytes.Equal(got, want) {
			s.deleteFile(ctx, a, name)
			return out, fmt.Errorf("%s: content differs", a.key)
		}
		s.deleteFile(ctx, a, name)
		if _, err := c.Get(ctx, a.bucket(), a.objectKey(name)); err == nil {
			return out, fmt.Errorf("%s: delete did not remove the object", a.key)
		}
		if _, err := os.Stat(filepath.Join(a.dir(s), name)); err == nil {
			return out, fmt.Errorf("%s: delete left the local copy", a.key)
		}
		out = append(out, fmt.Sprintf("%-13s %s ok (sealed=%v)", a.key, a.bucket(), a.seal))
	}
	return out, nil
}
