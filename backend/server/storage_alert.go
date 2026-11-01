package server

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
)

// Storage alerts (owner, 2026-10-22): a failed nightly backup, files that could not go up to RustFS, or a disk
// filling up reach the admins (inbox, Web Push, Zalo — event mgr_storage_alert), not only the log. Each kind is sent
// at most once per quiet period; the next alert says how many times it happened meanwhile.
var alertState = struct {
	sync.Mutex
	last  map[string]time.Time
	count map[string]int
}{last: map[string]time.Time{}, count: map[string]int{}}

var alertQuiet = map[string]time.Duration{"upload": time.Hour, "sync": time.Hour, "backup": 6 * time.Hour, "disk": 6 * time.Hour}

func (s *Server) storageAlert(kind, title, detail string) {
	log.Printf("storage alert %s: %s", kind, detail)
	alertState.Lock()
	alertState.count[kind]++
	n := alertState.count[kind]
	if time.Since(alertState.last[kind]) < alertQuiet[kind] {
		alertState.Unlock()
		return
	}
	alertState.last[kind], alertState.count[kind] = time.Now(), 0
	alertState.Unlock()
	if n > 1 {
		detail += fmt.Sprintf("\n(%d lần từ thông báo trước)", n)
	}
	if s.pool == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rows, err := s.pool.Query(ctx, `SELECT id FROM tenants`)
	if err != nil {
		return
	}
	var tenants []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			tenants = append(tenants, id)
		}
	}
	rows.Close()
	for _, t := range tenants {
		s.notifyManagers(t, "mgr_storage_alert", map[string]string{"loai": title, "noi_dung": detail, "link": s.publicBase(ctx) + "/notifications"})
	}
}

// diskUse: used share of the filesystem holding HUB's data, 0–1.
func diskUse(path string) (float64, uint64) {
	var st syscall.Statfs_t
	if syscall.Statfs(path, &st) != nil || st.Blocks == 0 {
		return 0, 0
	}
	return 1 - float64(st.Bavail)/float64(st.Blocks), st.Bavail * uint64(st.Bsize)
}

// diskAlertAt: warn from this share used.
const diskAlertAt = 0.85

func (s *Server) checkDisk() {
	used, free := diskUse("data")
	if used >= diskAlertAt {
		s.storageAlert("disk", "Ổ đĩa sắp đầy", fmt.Sprintf("Ổ đĩa máy chủ đã dùng %.0f%%, còn trống %.1f GB. Cần dọn bớt hoặc tăng dung lượng trước khi upload và sao lưu bị lỗi.", used*100, float64(free)/(1<<30)))
	}
}

// StorageReport: sizes of HUB's files on disk, on RustFS (per area) and of the backups, and the disk (bin/api
// storage-report).
func (s *Server) StorageReport(ctx context.Context) ([]string, error) {
	mb := func(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/(1<<20)) }
	var out []string
	var localTotal, s3Total int64
	c, _ := s.store()
	for _, a := range fileAreas {
		var n, size int64
		entries, _ := os.ReadDir(a.dir(s))
		for _, e := range entries {
			if info, err := e.Info(); err == nil && info.Mode().IsRegular() && !a.skip(e.Name()) {
				n++
				size += info.Size()
			}
		}
		line := fmt.Sprintf("%-13s disk %4d files %9s", a.key, n, mb(size))
		if c != nil {
			objs, err := c.ListObjects(ctx, a.bucket(), a.key+"/")
			if err != nil {
				return out, err
			}
			var sz int64
			for _, o := range objs {
				sz += o.Size
			}
			line += fmt.Sprintf("   RustFS %-11s %4d objects %9s", a.bucket(), len(objs), mb(sz))
			s3Total += sz
		}
		localTotal += size
		out = append(out, line)
	}
	var backup int64
	days := map[string]bool{}
	if c != nil {
		objs, err := c.ListObjects(ctx, backupBucket, "daily/")
		if err != nil {
			return out, err
		}
		for _, o := range objs {
			backup += o.Size
			if parts := strings.SplitN(strings.TrimPrefix(o.Key, "daily/"), "/", 2); len(parts) == 2 {
				days[parts[0]] = true
			}
		}
	}
	used, free := diskUse("data")
	out = append(out,
		fmt.Sprintf("files total   disk %s   RustFS %s", mb(localTotal), mb(s3Total)),
		fmt.Sprintf("backups       %d days, %s", len(days), mb(backup)),
		fmt.Sprintf("disk          %.0f%% used, %.1f GB free (alert at %.0f%%)", used*100, float64(free)/(1<<30), diskAlertAt*100))
	return out, nil
}

// StorageAlertTest sends one alert so the admins can see where it lands (bin/api storage-alert-test).
func (s *Server) StorageAlertTest() {
	s.storageAlert("test", "Thử thông báo", "Đây là thông báo thử: khi sao lưu hoặc lưu file lên RustFS bị lỗi, hoặc ổ đĩa sắp đầy, admin nhận tin như thế này.")
}
