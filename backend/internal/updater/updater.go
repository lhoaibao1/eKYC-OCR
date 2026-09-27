package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/internal/artifact"
	"github.com/3rdvn/affiliate-saas/backend/internal/signing"
)

const (
	Succeeded      = "succeeded"
	Failed         = "failed"
	RolledBack     = "rolled_back"
	RollbackFailed = "rollback_failed"
)

type Input struct {
	ExpectedVersion  string
	ExpectedChecksum string
	Signature        []byte
	PublicKey        ed25519.PublicKey
	KeyID            string
	SignatureKeyID   string
	// HealthCommand, when set, restarts the install and probes the real process.
	// An empty command keeps the file marker used by the test harness.
	HealthCommand string
}

type Outcome struct {
	Result   string
	Previous string
	Target   string
	Failure  string
	Rollback string
}

func Apply(root string, raw []byte, in Input) Outcome {
	recoverInterrupted(root)
	previous := strings.TrimSpace(readText(filepath.Join(root, "VERSION")))
	out := Outcome{Result: Failed, Previous: previous, Target: in.ExpectedVersion}
	if err := os.MkdirAll(root, 0o700); err != nil {
		out.Failure = "install_root"
		return out
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != strings.ToLower(in.ExpectedChecksum) {
		out.Failure = "checksum_mismatch"
		return out
	}
	if err := signing.Verify(in.PublicKey, in.SignatureKeyID, in.KeyID, raw, in.Signature); err != nil {
		out.Failure = "signature_invalid"
		return out
	}
	if err := artifact.ValidateArchive(raw); err != nil {
		out.Failure = "archive_unsafe"
		return out
	}
	version, err := artifact.PackageVersion(raw)
	if err != nil || version != in.ExpectedVersion {
		out.Failure = "version_mismatch"
		return out
	}
	out.Target = version
	if previous != "" && previous == version {
		out.Failure = "already_current"
		return out
	}
	if blocked, reason := schemaGate(root, raw); blocked {
		out.Failure = reason
		return out
	}
	staging := filepath.Join(root, ".staging")
	os.RemoveAll(staging)
	if err := artifact.ExtractArchive(raw, staging); err != nil {
		os.RemoveAll(staging)
		out.Failure = "archive_unsafe"
		return out
	}
	backup := filepath.Join(root, "backup", previousOr(previous))
	if err := backupTree(root, backup); err != nil {
		os.RemoveAll(staging)
		out.Failure = "backup_failed"
		return out
	}
	if err := os.WriteFile(filepath.Join(root, ".updating"), []byte("1\n"), 0o600); err != nil {
		os.RemoveAll(staging)
		out.Failure = "backup_failed"
		return out
	}
	if err := swapIn(root, staging); err != nil {
		os.RemoveAll(staging)
		if rb := restore(root, backup); rb != nil {
			out.Result = RollbackFailed
			out.Rollback = "failed"
			out.Failure = "install_failed"
			return out
		}
		out.Result = RolledBack
		out.Rollback = "succeeded"
		out.Failure = "install_failed"
		os.Remove(filepath.Join(root, ".updating"))
		return out
	}
	os.RemoveAll(staging)
	if err := probeHealth(root, in.HealthCommand); err != nil {
		if rb := restore(root, backup); rb != nil {
			out.Result = RollbackFailed
			out.Rollback = "failed"
			out.Failure = "health_failed"
			return out
		}
		if strings.TrimSpace(in.HealthCommand) != "" {
			if err := runHealthCommand(in.HealthCommand, root); err != nil {
				out.Result = RollbackFailed
				out.Rollback = "failed"
				out.Failure = "health_failed"
				return out
			}
		}
		out.Result = RolledBack
		out.Rollback = "succeeded"
		out.Failure = "health_failed"
		os.Remove(filepath.Join(root, ".updating"))
		return out
	}
	os.Remove(filepath.Join(root, ".updating"))
	out.Result = Succeeded
	out.Failure = ""
	out.Rollback = ""
	return out
}

func previousOr(v string) string {
	if v == "" {
		return "none"
	}
	return v
}

func readText(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func schemaGate(root string, raw []byte) (bool, string) {
	installed := readText(filepath.Join(root, "data", "schema-version"))
	if installed == "" {
		return false, ""
	}
	pkg := schemaFromArchive(raw)
	if pkg == "" {
		return false, ""
	}
	have, err1 := strconv.Atoi(installed)
	want, err2 := strconv.Atoi(pkg)
	if err1 != nil || err2 != nil {
		return false, ""
	}
	if want < have {
		return true, "schema_downgrade"
	}
	if want > have {
		return true, "migration_required"
	}
	return false, ""
}

func schemaFromArchive(raw []byte) string {
	tmp, err := os.MkdirTemp("", "hub-schema-*")
	if err != nil {
		return ""
	}
	defer os.RemoveAll(tmp)
	if err := artifact.ExtractArchive(raw, tmp); err != nil {
		return ""
	}
	return readText(filepath.Join(tmp, "hub", "SCHEMA"))
}

func backupTree(root, backup string) error {
	if err := os.MkdirAll(backup, 0o700); err != nil {
		return err
	}
	if err := copyIfExists(filepath.Join(root, "VERSION"), filepath.Join(backup, "VERSION")); err != nil {
		return err
	}
	return copyDir(filepath.Join(root, "app"), filepath.Join(backup, "app"))
}

func swapIn(root, staging string) error {
	srcApp := filepath.Join(staging, "hub", "app")
	srcVer := filepath.Join(staging, "hub", "VERSION")
	if _, err := os.Stat(srcVer); err != nil {
		return err
	}
	nextApp := filepath.Join(root, ".next-app")
	nextVer := filepath.Join(root, ".next-VERSION")
	os.RemoveAll(nextApp)
	os.Remove(nextVer)
	if err := copyDir(srcApp, nextApp); err != nil {
		os.RemoveAll(nextApp)
		return err
	}
	if err := copyIfExists(srcVer, nextVer); err != nil {
		os.RemoveAll(nextApp)
		return err
	}
	prev := filepath.Join(root, ".prev-app")
	os.RemoveAll(prev)
	current := filepath.Join(root, "app")
	if _, err := os.Stat(current); err == nil {
		if err := os.Rename(current, prev); err != nil {
			return err
		}
	}
	if err := os.Rename(nextApp, current); err != nil {
		_ = os.Rename(prev, current)
		return err
	}
	if err := os.Rename(nextVer, filepath.Join(root, "VERSION")); err != nil {
		return err
	}
	os.RemoveAll(prev)
	return nil
}

func restore(root, backup string) error {
	if err := os.RemoveAll(filepath.Join(root, "app")); err != nil {
		return err
	}
	if err := copyDir(filepath.Join(backup, "app"), filepath.Join(root, "app")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return copyIfExists(filepath.Join(backup, "VERSION"), filepath.Join(root, "VERSION"))
}

func recoverInterrupted(root string) {
	marker := filepath.Join(root, ".updating")
	if _, err := os.Stat(marker); err != nil {
		return
	}
	entries, err := os.ReadDir(filepath.Join(root, "backup"))
	if err != nil || len(entries) == 0 {
		os.Remove(marker)
		return
	}
	best := ""
	var bestTime time.Time
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || !entry.IsDir() {
			continue
		}
		if best == "" || info.ModTime().After(bestTime) {
			best = entry.Name()
			bestTime = info.ModTime()
		}
	}
	if best != "" {
		_ = restore(root, filepath.Join(root, "backup", best))
	}
	os.Remove(marker)
}

func probeHealth(root, command string) error {
	if strings.TrimSpace(command) != "" {
		return runHealthCommand(command, root)
	}
	if healthFailed(root) {
		return errors.New("health_failed")
	}
	return nil
}

func runHealthCommand(command, root string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Env = append(os.Environ(), "HUB_INSTALL_ROOT="+root)
	_, err := cmd.CombinedOutput()
	return err
}

func healthFailed(root string) bool {
	_, err := os.Stat(filepath.Join(root, "app", "FAIL_HEALTH"))
	return err == nil
}

func copyIfExists(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func copyDir(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return copyIfExists(src, dst)
	}
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return artifact.ErrUnsafe
		}
		return copyIfExists(path, target)
	})
}
