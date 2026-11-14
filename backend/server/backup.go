package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Nightly backup (owner, 2026-10-22): Postgres (pg_dump), the SQLite file and the files HUB keeps (eKYC photos,
// contracts, campaign art, branding, avatars, project configs) go to the bucket hub-backup on RustFS, each sealed
// with HUB's key (data/kyc/key — the same one that seals the eKYC photos; it is NOT in the backup, keep a copy of it
// somewhere safe or the backup cannot be opened). Kept: the last 30 days, and the 1st of each month for a year.
const (
	backupBucket = "hub-backup"
	backupKeep   = 30
	backupHour   = 2 // 02:30 Vietnam time
)

var backupDirs = []string{"data/kyc", "data/contracts", "data/campaign-art", "data/branding", "data/avatars", "config"}

type backupResult struct {
	Day   string            `json:"day"`
	At    time.Time         `json:"at"`
	Files map[string]int64  `json:"files"` // name → bytes (sealed)
	SHA   map[string]string `json:"sha256"`
	Error string            `json:"error,omitempty"`
}

// runBackup makes one backup under daily/<day>/ and prunes old ones.
func (s *Server) runBackup(ctx context.Context) (backupResult, error) {
	res := backupResult{Day: time.Now().In(vnLocation()).Format("2006-01-02"), At: time.Now().UTC(), Files: map[string]int64{}, SHA: map[string]string{}}
	c := loadS3()
	if c == nil {
		return res, fmt.Errorf("object storage is not configured (secrets/s3.env)")
	}
	prefix := "daily/" + res.Day + "/"
	put := func(name string, raw []byte) error {
		sealed, err := s.sealSecret(raw)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		if err := c.Put(ctx, backupBucket, prefix+name+".enc", sealed, "application/octet-stream"); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		res.Files[name] = int64(len(sealed))
		res.SHA[name] = hex.EncodeToString(sum[:])
		return nil
	}

	// 1. Postgres
	dump, err := pgDump(ctx)
	if err != nil {
		return res, fmt.Errorf("pg_dump: %w", err)
	}
	if err := put("postgres.dump", dump); err != nil {
		return res, err
	}
	dump = nil
	// 2. SQLite (a consistent copy while the app runs)
	tmp, err := os.MkdirTemp("", "hub-backup-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(tmp)
	copyPath := filepath.Join(tmp, "hub.sqlite")
	if _, err := s.lite.db.ExecContext(ctx, `VACUUM INTO ?`, copyPath); err != nil {
		return res, fmt.Errorf("sqlite: %w", err)
	}
	lite, err := os.ReadFile(copyPath)
	if err != nil {
		return res, err
	}
	if err := put("hub.sqlite", lite); err != nil {
		return res, err
	}
	lite = nil
	// 3. Files
	files, err := tarDirs(backupDirs, s.storedFilesForBackup(ctx))
	if err != nil {
		return res, fmt.Errorf("files: %w", err)
	}
	if err := put("files.tar.gz", files); err != nil {
		return res, err
	}
	files = nil
	manifest, _ := json.MarshalIndent(res, "", "  ")
	if err := c.Put(ctx, backupBucket, prefix+"manifest.json", manifest, "application/json"); err != nil {
		return res, err
	}
	if err := pruneBackups(ctx, c); err != nil {
		log.Printf("backup prune: %v", err)
	}
	return res, nil
}

func pgDump(ctx context.Context) ([]byte, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return nil, fmt.Errorf("DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	var out, errb bytes.Buffer
	cmd := exec.CommandContext(ctx, "pg_dump", "--format=custom", "--no-owner", "--no-privileges", "--dbname", dsn)
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%v: %s", err, trim(errb.String(), 300))
	}
	return out.Bytes(), nil
}

// tarDirs packs the directories (missing ones skipped) into a .tar.gz, leaving out HUB's own key; more adds files
// that are not on disk (RustFS only), under names the disk walk did not already use.
func tarDirs(dirs []string, more ...func(add func(name string, mod time.Time, data []byte) error) error) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	seen := map[string]bool{}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !d.Type().IsRegular() || path == filepath.Join("data", "kyc", "key") {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			hdr, err := tar.FileInfoHeader(info, "")
			if err != nil {
				return err
			}
			hdr.Name = filepath.ToSlash(path)
			seen[hdr.Name] = true
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			_, err = tw.Write(data)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	add := func(name string, mod time.Time, data []byte) error {
		if seen[name] {
			return nil
		}
		seen[name] = true
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), ModTime: mod, Typeflag: tar.TypeReg}); err != nil {
			return err
		}
		_, err := tw.Write(data)
		return err
	}
	for _, m := range more {
		if m == nil {
			continue
		}
		if err := m(add); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// storedFilesForBackup: in files-mode "only" the files live on RustFS alone, so the backup packs them from there
// (every area, as the local copy held them: data/<area folder>/<name>); nil otherwise.
func (s *Server) storedFilesForBackup(ctx context.Context) func(add func(string, time.Time, []byte) error) error {
	if !s.filesOnlyOnStore() {
		return nil
	}
	return func(add func(string, time.Time, []byte) error) error {
		for _, a := range fileAreas {
			list, err := s.listArea(ctx, a)
			if err != nil {
				return fmt.Errorf("%s: %w", a.key, err)
			}
			for _, f := range list {
				data, _, err := s.getFile(ctx, a, f.Name)
				if err != nil {
					return fmt.Errorf("%s/%s: %w", a.key, f.Name, err)
				}
				if err := add("data/"+filepath.Base(a.dir(s))+"/"+f.Name, f.Mod, data); err != nil {
					return err
				}
			}
		}
		return nil
	}
}

// pruneBackups keeps the newest backupKeep days, plus each month's first day for a year.
func pruneBackups(ctx context.Context, c *s3Client) error {
	keys, err := c.List(ctx, backupBucket, "daily/")
	if err != nil {
		return err
	}
	byDay := map[string][]string{}
	for _, k := range keys {
		parts := strings.SplitN(strings.TrimPrefix(k, "daily/"), "/", 2)
		if len(parts) == 2 {
			byDay[parts[0]] = append(byDay[parts[0]], k)
		}
	}
	days := make([]string, 0, len(byDay))
	for d := range byDay {
		days = append(days, d)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(days)))
	yearAgo := time.Now().In(vnLocation()).AddDate(-1, 0, 0).Format("2006-01-02")
	for i, d := range days {
		if i < backupKeep || (strings.HasSuffix(d, "-01") && d >= yearAgo) {
			continue
		}
		for _, k := range byDay[d] {
			if err := c.Delete(ctx, backupBucket, k); err != nil {
				return err
			}
		}
	}
	return nil
}

// backupStatusFile: the last run, for the admin to check (and for the loop to know today is done).
const backupStatusFile = "data/backup-status.json"

func (s *Server) backupOnce(ctx context.Context) backupResult {
	res, err := s.runBackup(ctx)
	if err != nil {
		res.Error = err.Error()
		s.storageAlert("backup", "Sao lưu đêm "+res.Day+" bị lỗi", fmt.Sprintf("%v\nHUB sẽ thử lại sau 30 phút. Bản sao lưu gần nhất vẫn còn trên RustFS (hub-backup).", trim(err.Error(), 300)))
	} else {
		log.Printf("backup %s done: %v", res.Day, res.Files)
	}
	raw, _ := json.MarshalIndent(res, "", "  ")
	_ = os.WriteFile(backupStatusFile, raw, 0o600)
	return res
}

// RunBackupLoop backs up once a day after 02:30 Vietnam time; a failed day is tried again every 30 minutes.
func (s *Server) RunBackupLoop(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	lastTry := time.Time{}
	for {
		now := time.Now().In(vnLocation())
		today := now.Format("2006-01-02")
		var last backupResult
		if raw, err := os.ReadFile(backupStatusFile); err == nil {
			_ = json.Unmarshal(raw, &last)
		}
		due := (now.Hour() > backupHour || (now.Hour() == backupHour && now.Minute() >= 30)) && !(last.Day == today && last.Error == "")
		if due && time.Since(lastTry) >= 30*time.Minute && loadS3() != nil {
			lastTry = time.Now()
			s.backupOnce(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// BackupNow runs one backup (bin/api backup-now).
func (s *Server) BackupNow(ctx context.Context) error {
	if res := s.backupOnce(ctx); res.Error != "" {
		return fmt.Errorf("%s", res.Error)
	}
	return nil
}

// BackupVerify opens the newest backup the way a restore would: downloads every part, unseals it, checks its
// checksum, lists the Postgres dump with pg_restore and reads the SQLite copy (bin/api backup-verify).
func (s *Server) BackupVerify(ctx context.Context) (string, error) {
	c := loadS3()
	if c == nil {
		return "", fmt.Errorf("object storage is not configured")
	}
	keys, err := c.List(ctx, backupBucket, "daily/")
	if err != nil {
		return "", err
	}
	latest := ""
	for _, k := range keys {
		if strings.HasSuffix(k, "/manifest.json") && k > latest {
			latest = k
		}
	}
	if latest == "" {
		return "", fmt.Errorf("no backup yet")
	}
	raw, err := c.Get(ctx, backupBucket, latest)
	if err != nil {
		return "", err
	}
	var m backupResult
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", err
	}
	prefix := strings.TrimSuffix(latest, "manifest.json")
	tmp, err := os.MkdirTemp("", "hub-verify-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	report := []string{"backup " + m.Day}
	for name, want := range m.SHA {
		sealed, err := c.Get(ctx, backupBucket, prefix+name+".enc")
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		plain, err := s.openSecret(sealed)
		if err != nil {
			return "", fmt.Errorf("%s: cannot unseal: %w", name, err)
		}
		sum := sha256.Sum256(plain)
		if hex.EncodeToString(sum[:]) != want {
			return "", fmt.Errorf("%s: checksum mismatch", name)
		}
		path := filepath.Join(tmp, name)
		if err := os.WriteFile(path, plain, 0o600); err != nil {
			return "", err
		}
		switch name {
		case "postgres.dump":
			out, err := exec.CommandContext(ctx, "pg_restore", "--list", path).Output()
			if err != nil {
				return "", fmt.Errorf("pg_restore --list: %w", err)
			}
			report = append(report, fmt.Sprintf("postgres.dump ok (%d MB, %d entries)", len(plain)>>20, strings.Count(string(out), "\n")))
		case "hub.sqlite":
			report = append(report, fmt.Sprintf("hub.sqlite ok (%d KB, header %v)", len(plain)>>10, bytes.HasPrefix(plain, []byte("SQLite format 3"))))
		default:
			report = append(report, fmt.Sprintf("%s ok (%d MB)", name, len(plain)>>20))
		}
	}
	sort.Strings(report[1:])
	return strings.Join(report, "\n"), nil
}

// BackupFetch unseals one file (postgres.dump, hub.sqlite, files.tar.gz) of the daily backup of day to out.
func (s *Server) BackupFetch(ctx context.Context, day, name, out string) error {
	c := loadS3()
	if c == nil {
		return fmt.Errorf("object storage is not configured")
	}
	sealed, err := c.Get(ctx, backupBucket, "daily/"+day+"/"+name+".enc")
	if err != nil {
		return err
	}
	plain, err := s.openSecret(sealed)
	if err != nil {
		return fmt.Errorf("cannot unseal: %w", err)
	}
	return os.WriteFile(out, plain, 0o600)
}
