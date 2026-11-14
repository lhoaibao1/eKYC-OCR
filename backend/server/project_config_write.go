package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Sync settings on the web (owner, 2026-11-13: "setting cài đặt api bắt sửa file thì ai rảnh"): the "sync" block of
// config/projects/<CODE>.json can be changed from the project's Cấu hình tab. The file stays the one source of truth
// (no SQLite copy). Only six keys are editable — enabled, merchant, since, until, member_sub, click_sub; only_* and
// member_defaults stay file-only (changing only_* makes the next pull remove unassigned orders of all time,
// dropOutsideRows), and api / rewrites / last_run / last_note are never written here.
//
// The writer changes the bytes of those values only: every other byte of the file stays as it was (an empty patch
// gives back the same file), a key that is missing is added after the block's last key with the same indent. The
// new bytes are parsed with parseProjectConfig before the file is replaced (temp file in the same folder, fsync,
// rename). A stamp (sha256 of the file read by the page) refuses a save over a file changed in between.

var errConfigStale = errors.New("File cấu hình vừa được sửa ở nơi khác — tải lại rồi sửa lại")

// syncEditKeys: the order keys are added in when the file does not have them yet.
var syncEditKeys = []string{"enabled", "merchant", "since", "until", "member_sub", "click_sub"}

type syncPatch struct {
	Enabled   *bool   `json:"enabled,omitempty"`
	Merchant  *string `json:"merchant,omitempty"`
	Since     *string `json:"since,omitempty"`
	Until     *string `json:"until,omitempty"`
	MemberSub *string `json:"member_sub,omitempty"`
	ClickSub  *string `json:"click_sub,omitempty"`
}

// syncWriteResult: what changed, key → [old, new].
type syncWriteResult struct {
	Changed map[string][2]any `json:"changed"`
	Stamp   string            `json:"stamp"`
}

var projectConfigWriteMu sync.Mutex

func configStamp(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// fileStamp: the stamp of a config file as it is on disk now ("" when it cannot be read).
func fileStamp(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return configStamp(raw)
}

// syncKeyValue: the current value of an editable key.
func syncKeyValue(c *partnerSyncConfig, key string) any {
	switch key {
	case "enabled":
		return c.Enabled
	case "merchant":
		return c.Merchant
	case "since":
		return c.Since
	case "until":
		return c.Until
	case "member_sub":
		return c.MemberSub
	case "click_sub":
		return c.ClickSub
	}
	return nil
}

func (p syncPatch) apply(c *partnerSyncConfig) {
	if p.Enabled != nil {
		c.Enabled = *p.Enabled
	}
	if p.Merchant != nil {
		c.Merchant = *p.Merchant
	}
	if p.Since != nil {
		c.Since = *p.Since
	}
	if p.Until != nil {
		c.Until = *p.Until
	}
	if p.MemberSub != nil {
		c.MemberSub = *p.MemberSub
	}
	if p.ClickSub != nil {
		c.ClickSub = *p.ClickSub
	}
}

type jsonMember struct {
	key        string
	start, end int // the value's bytes
}

// jsonObjectMembers: the keys of one JSON object (raw starts with '{') and where each value sits in raw.
func jsonObjectMembers(raw []byte) ([]jsonMember, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("không phải object JSON")
	}
	var out []jsonMember
	prev := 0
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, ok := tok.(string)
		if !ok {
			return nil, errors.New("khoá JSON lạ")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		end := int(dec.InputOffset())
		if end > len(raw) {
			end = len(raw)
		}
		start := bytes.LastIndex(raw[prev:end], v)
		if start < 0 {
			return nil, errors.New("không định vị được giá trị " + key)
		}
		start += prev
		out = append(out, jsonMember{key: key, start: start, end: start + len(v)})
		prev = start + len(v)
	}
	return out, nil
}

func encodeJSONValue(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// patchSyncBytes returns raw with the sync block's keys set to values (key → new value); other bytes untouched.
func patchSyncBytes(raw []byte, values map[string]any) ([]byte, error) {
	top, err := jsonObjectMembers(raw)
	if err != nil {
		return nil, err
	}
	var block *jsonMember
	for i := range top {
		if top[i].key == "sync" {
			block = &top[i]
		}
	}
	if block == nil {
		return nil, errors.New("file không có phần sync")
	}
	inner, err := jsonObjectMembers(raw[block.start:block.end])
	if err != nil || len(inner) == 0 {
		return nil, errors.New("phần sync của file không đọc được")
	}
	type edit struct {
		at, to int
		with   []byte
	}
	var edits []edit
	found := map[string]bool{}
	for _, m := range inner {
		v, ok := values[m.key]
		if !ok || found[m.key] {
			continue
		}
		found[m.key] = true
		b, err := encodeJSONValue(v)
		if err != nil {
			return nil, err
		}
		edits = append(edits, edit{block.start + m.start, block.start + m.end, b})
	}
	// Keys the file lacks go after the block's last value, on their own line with that line's indent.
	last := inner[len(inner)-1]
	lastStart, lastEnd := block.start+last.start, block.start+last.end
	lineStart := bytes.LastIndexByte(raw[:lastStart], '\n') + 1
	indent := lineStart
	for indent < lastStart && (raw[indent] == ' ' || raw[indent] == '\t') {
		indent++
	}
	var add bytes.Buffer
	for _, k := range syncEditKeys {
		v, ok := values[k]
		if !ok || found[k] {
			continue
		}
		b, err := encodeJSONValue(v)
		if err != nil {
			return nil, err
		}
		add.WriteString(",\n")
		add.Write(raw[lineStart:indent])
		fmt.Fprintf(&add, "%q: ", k)
		add.Write(b)
	}
	if add.Len() > 0 {
		edits = append(edits, edit{lastEnd, lastEnd, add.Bytes()})
	}
	// edits are in file order (inner members in order, the addition after the last one); apply from the end so
	// earlier offsets stay right.
	out := append([]byte(nil), raw...)
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		out = append(out[:e.at], append(append([]byte(nil), e.with...), out[e.to:]...)...)
	}
	return out, nil
}

// writeProjectSync applies a patch to the sync block of the config file at path. stamp must match the file now.
// Validation errors come back as surfaceError (400 / 409); nothing is written when anything fails.
func writeProjectSync(path, stamp string, p syncPatch) (syncWriteResult, error) {
	projectConfigWriteMu.Lock()
	defer projectConfigWriteMu.Unlock()
	res := syncWriteResult{Changed: map[string][2]any{}}
	raw, err := os.ReadFile(path)
	if err != nil {
		return res, err
	}
	res.Stamp = configStamp(raw)
	if stamp == "" || stamp != res.Stamp {
		return res, errConfigStale
	}
	old := parseProjectConfig(path, raw)
	if old.err != nil {
		return res, errConflict("File cấu hình đang lỗi, sửa file trước: " + old.err.Error())
	}
	if old.Sync == nil {
		return res, errConflict("File cấu hình không có phần đồng bộ API (sync)")
	}
	next := *old.Sync
	p.apply(&next)
	if err := cleanSyncFields(&next); err != nil {
		return res, errValidation(err.Error())
	}
	values := map[string]any{}
	for _, k := range syncEditKeys {
		before, after := syncKeyValue(old.Sync, k), syncKeyValue(&next, k)
		if before != after {
			res.Changed[k] = [2]any{before, after}
			values[k] = after
		}
	}
	if len(values) == 0 {
		return res, nil
	}
	out, err := patchSyncBytes(raw, values)
	if err != nil {
		return res, errConflict("Không sửa được file: " + err.Error())
	}
	check := parseProjectConfig(path, out)
	if check.err != nil {
		return res, errValidation(check.err.Error())
	}
	if check.Sync == nil {
		return res, errConflict("Không sửa được file: mất phần sync")
	}
	for _, k := range syncEditKeys {
		if syncKeyValue(check.Sync, k) != syncKeyValue(&next, k) {
			return res, errConflict("Không sửa được file: " + k + " không khớp sau khi ghi")
		}
	}
	if err := replaceFileAtomic(path, out); err != nil {
		return res, err
	}
	res.Stamp = configStamp(out)
	// Drop the cache outright: a same-size file written within one mtime tick would look unchanged to the loader.
	projectConfigs.Lock()
	projectConfigs.byCode, projectConfigs.stamp, projectConfigs.checked = nil, "", time.Time{}
	projectConfigs.Unlock()
	return res, nil
}

// replaceFileAtomic writes data next to path (".<CODE>.tmp…" — no .json suffix, so the loader never reads it),
// fsyncs, keeps the old mode / owner, renames over path and fsyncs the folder.
func replaceFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	code := strings.TrimSuffix(filepath.Base(path), ".json")
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	cleanConfigTemps(dir)
	tmp, err := os.CreateTemp(dir, "."+code+".tmp*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(name)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Chmod(st.Mode().Perm()); err != nil {
		return err
	}
	if sys, isUnix := st.Sys().(*syscall.Stat_t); isUnix {
		_ = tmp.Chown(int(sys.Uid), int(sys.Gid))
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	ok = true
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
	return nil
}

// cleanConfigTemps removes temp files a crashed write left behind (older than 10 minutes).
func cleanConfigTemps(dir string) {
	old, _ := filepath.Glob(filepath.Join(dir, ".*.tmp*"))
	for _, f := range old {
		if st, err := os.Stat(f); err == nil && time.Since(st.ModTime()) > 10*time.Minute {
			_ = os.Remove(f)
		}
	}
}
