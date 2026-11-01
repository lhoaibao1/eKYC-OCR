package server

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Uploaded images nobody uses any more (owner, 2026-10-10: "nhiều hình ảnh trùng lặp"). Every upload is stored
// under a new random name, and replacing a logo, a banner or the app icon left the old file behind; the same picture
// uploaded twice was kept twice. Once a day the files under data/branding and data/campaign-art that no setting,
// offer, page text or appearance names any more are removed — only files with the random upload name, and only once
// they are a day old, so a picture uploaded a moment ago and not saved yet is never taken.

var uploadName = regexp.MustCompile(`^[0-9a-f]{32}\.[a-z0-9]{2,5}$`)

// assetReferences: everything stored that may name an uploaded file, as one text.
func (s *Server) assetReferences(ctx context.Context) (string, error) {
	var b strings.Builder
	// SQLite: settings, campaign content and offers, catalog banners, advertisers, mail design… every text column.
	tables, err := s.lite.db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return "", err
	}
	var names []string
	for tables.Next() {
		var n string
		if tables.Scan(&n) == nil {
			names = append(names, n)
		}
	}
	tables.Close()
	for _, t := range names {
		rows, err := s.lite.db.QueryContext(ctx, `SELECT * FROM "`+strings.ReplaceAll(t, `"`, `""`)+`"`)
		if err != nil {
			return "", err
		}
		cols, _ := rows.Columns()
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		for rows.Next() {
			if rows.Scan(ptrs...) != nil {
				continue
			}
			for _, v := range vals {
				switch x := v.(type) {
				case string:
					b.WriteString(x)
				case []byte:
					b.Write(x)
				}
				b.WriteByte('\n')
			}
		}
		rows.Close()
	}
	// Postgres: the tables that keep picture addresses.
	for _, q := range []string{
		`SELECT coalesce(string_agg(t::text, E'\n'), '') FROM install_appearance t`,
		`SELECT coalesce(string_agg(t::text, E'\n'), '') FROM advertisers t`,
		`SELECT coalesce(string_agg(t::text, E'\n'), '') FROM tenants t`,
	} {
		var text string
		if err := s.pool.QueryRow(ctx, q).Scan(&text); err != nil {
			return "", err
		}
		b.WriteString(text)
	}
	return b.String(), nil
}

// unusedAssets lists the uploaded files no stored data names, older than a day.
func (s *Server) unusedAssets(ctx context.Context) ([]string, error) {
	refs, err := s.assetReferences(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, dir := range []string{s.brandDir(), s.offerArtDir()} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !uploadName.MatchString(name) || strings.Contains(refs, strings.TrimSuffix(name, filepath.Ext(name))) {
				continue
			}
			info, err := e.Info()
			if err != nil || time.Since(info.ModTime()) < 24*time.Hour {
				continue
			}
			out = append(out, filepath.Join(dir, name))
		}
	}
	return out, nil
}

// SweepAssets removes the unused uploads (or only lists them when dry); it returns the files concerned.
func (s *Server) SweepAssets(ctx context.Context, dry bool) ([]string, error) {
	files, err := s.unusedAssets(ctx)
	if err != nil || dry {
		return files, err
	}
	for _, f := range files {
		if a, ok := s.areaOfPath(f); ok { // also from RustFS
			s.deleteFile(ctx, a, filepath.Base(f))
			continue
		}
		if err := os.Remove(f); err != nil {
			slog.Warn("asset sweep", "file", f, "err", err.Error())
		}
	}
	return files, nil
}

// RunAssetSweep cleans once an hour after start, then every day.
func (s *Server) RunAssetSweep(ctx context.Context) {
	wait := time.Hour
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = 24 * time.Hour
		jctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		files, err := s.SweepAssets(jctx, false)
		cancel()
		if err != nil {
			slog.Warn("asset sweep", "err", err.Error())
		} else if len(files) > 0 {
			slog.Info("asset sweep", "removed", len(files))
		}
	}
}
