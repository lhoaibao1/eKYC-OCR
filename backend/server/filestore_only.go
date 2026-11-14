package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// RustFS only (files-mode "only", owner 2026-11-14 — see filestore.go): looking files up without the local copy,
// dropping that copy once each file is checked against RustFS, and copying files back out (UAT, rollback).

type fileEntry struct {
	Name string
	Mod  time.Time
}

// listArea lists an area's files: from RustFS in "only" mode, otherwise from the local folder.
func (s *Server) listArea(ctx context.Context, a fileArea) ([]fileEntry, error) {
	var out []fileEntry
	if s.filesOnlyOnStore() {
		c, _ := s.store()
		objs, err := c.ListObjects(ctx, a.bucket(), a.key+"/")
		if err != nil {
			return nil, err
		}
		for _, o := range objs {
			name := strings.TrimPrefix(o.Key, a.key+"/")
			if name == "" || strings.Contains(name, "/") || a.skip(name) {
				continue
			}
			out = append(out, fileEntry{name, o.Modified})
		}
		return out, nil
	}
	entries, err := os.ReadDir(a.dir(s))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !e.Type().IsRegular() || a.skip(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil {
			out = append(out, fileEntry{e.Name(), info.ModTime()})
		}
	}
	return out, nil
}

// The "only"-mode stamp index: name → time per area, listed from RustFS at most every five minutes (the Đối soát API
// shares the buckets) and kept current by this process's own writes and deletes.
var stamps = struct {
	sync.Mutex
	at   map[string]time.Time
	byAr map[string]map[string]time.Time
}{at: map[string]time.Time{}, byAr: map[string]map[string]time.Time{}}

// fileStamp: when the file was stored, and whether it exists.
func (s *Server) fileStamp(a fileArea, name string) (time.Time, bool) {
	name = filepath.Base(name)
	if !s.filesOnlyOnStore() {
		st, err := os.Stat(filepath.Join(a.dir(s), name))
		if err != nil {
			return time.Time{}, false
		}
		return st.ModTime(), true
	}
	stamps.Lock()
	fresh := time.Since(stamps.at[a.key]) < 5*time.Minute
	stamps.Unlock()
	if !fresh {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		list, err := s.listArea(ctx, a)
		cancel()
		stamps.Lock()
		if err == nil {
			m := make(map[string]time.Time, len(list))
			for _, f := range list {
				m[f.Name] = f.Mod
			}
			stamps.byAr[a.key] = m
		}
		stamps.at[a.key] = time.Now() // also after a failure: no listing storm while RustFS is down
		stamps.Unlock()
	}
	stamps.Lock()
	defer stamps.Unlock()
	t, ok := stamps.byAr[a.key][name]
	return t, ok
}

func (s *Server) noteStamp(a fileArea, name string, t time.Time, present bool) {
	stamps.Lock()
	defer stamps.Unlock()
	m := stamps.byAr[a.key]
	if m == nil {
		if !present {
			return
		}
		m = map[string]time.Time{}
		stamps.byAr[a.key] = m
	}
	if present {
		m[name] = t
	} else {
		delete(m, name)
	}
}

type fileDropReport struct {
	Area    string
	Removed int
	Kept    []string // not on RustFS or different there: left on disk
}

// DropLocalFiles removes the local copies once RustFS has the same bytes (checked file by file); only in "only" mode,
// so the running API no longer writes or needs them. HUB's eKYC key stays.
func (s *Server) DropLocalFiles(ctx context.Context) ([]fileDropReport, error) {
	if !s.filesOnlyOnStore() {
		return nil, fmt.Errorf(`secrets/files-mode must say "only" (and the API restarted) first`)
	}
	c, _ := s.store()
	var out []fileDropReport
	for _, a := range fileAreas {
		rep := fileDropReport{Area: a.key}
		entries, err := os.ReadDir(a.dir(s))
		if err != nil && !os.IsNotExist(err) {
			return out, err
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !e.Type().IsRegular() || a.skip(name) {
				continue
			}
			path := filepath.Join(a.dir(s), name)
			data, err := os.ReadFile(path)
			if err != nil {
				return out, err
			}
			body, err := c.Get(ctx, a.bucket(), a.objectKey(name))
			if err == nil && a.seal {
				body, err = s.openSecret(body)
			}
			if err != nil || sha256.Sum256(body) != sha256.Sum256(data) {
				rep.Kept = append(rep.Kept, name)
				continue
			}
			if err := os.Remove(path); err != nil {
				return out, err
			}
			rep.Removed++
		}
		out = append(out, rep)
	}
	return out, nil
}

// ExportFiles writes every stored file (unsealed where HUB seals on upload — as the local copy was) into
// root/<area folder>/, skipping files already there with the same bytes. It returns how many it wrote.
func (s *Server) ExportFiles(ctx context.Context, root string) (int, error) {
	c, _ := s.store()
	if c == nil {
		return 0, fmt.Errorf("object storage is not configured")
	}
	n := 0
	for _, a := range fileAreas {
		dir := filepath.Join(root, filepath.Base(a.dir(s)))
		keys, err := c.List(ctx, a.bucket(), a.key+"/")
		if err != nil {
			return n, fmt.Errorf("%s: %w", a.key, err)
		}
		for _, k := range keys {
			name := strings.TrimPrefix(k, a.key+"/")
			if name == "" || strings.Contains(name, "/") || a.skip(name) {
				continue
			}
			body, err := c.Get(ctx, a.bucket(), k)
			if err == nil && a.seal {
				body, err = s.openSecret(body)
			}
			if err != nil {
				return n, fmt.Errorf("%s: %w", k, err)
			}
			path := filepath.Join(dir, name)
			if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, body) {
				continue
			}
			mode, fmode := os.FileMode(0o750), os.FileMode(0o640)
			if !a.public {
				mode, fmode = 0o700, 0o600
			}
			if err := os.MkdirAll(dir, mode); err != nil {
				return n, err
			}
			if err := os.WriteFile(path+".tmp", body, fmode); err != nil {
				return n, err
			}
			if err := os.Rename(path+".tmp", path); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}
