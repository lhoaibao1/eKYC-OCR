package server

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// CloneCampaign (bin/api clone-campaign): a new campaign in its own new project with the settings of an existing one
// (owner, 2026-11-20: "Thêm cho t 1 camp Tinvay ko có api chỉ có up thủ công … Tinvay CPS 2", settings copied from
// TinVay). Copied: commission, eligibility, the offer (Bảng hoa hồng, content), each person's Khoán price and Chia
// rate, the project's Lịch chi, billing and status map. Not copied: the partner API sync (the new project has none,
// orders come in by hand or by file in Đối soát), the postback token (a new one), members' tracking links, comments
// and ratings. The new campaign starts paused; it is switched on in Chiến dịch once its link is right.
func (s *Server) CloneCampaign(ctx context.Context, tenantSlug, fromCode, newCode, newName, destination string) (string, error) {
	var tenant, srcCamp, srcProject uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT t.id, c.id, c.project_id FROM campaigns c JOIN tenants t ON t.id = c.tenant_id WHERE t.slug = $1 AND upper(c.slug) = upper($2)`,
		tenantSlug, fromCode).Scan(&tenant, &srcCamp, &srcProject); err != nil {
		return "", fmt.Errorf("không thấy chiến dịch %s: %w", fromCode, err)
	}
	newCode = campaignCode(newCode)
	newName = strings.TrimSpace(newName)
	if newCode == "" || newName == "" {
		return "", errors.New("cần mã và tên chiến dịch mới")
	}
	if s.campaignCodeTaken(ctx, tenant, newCode, uuid.Nil) {
		return "", fmt.Errorf("mã chiến dịch %s đã có", newCode)
	}
	src, err := s.q.GetCampaign(ctx, dbgen.GetCampaignParams{ID: srcCamp, TenantID: tenant})
	if err != nil {
		return "", err
	}
	proj, err := s.q.GetProject(ctx, dbgen.GetProjectParams{ID: srcProject, TenantID: tenant})
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(destination) == "" {
		destination = src.DestinationUrl
	}
	newProject, err := s.q.CreateProject(ctx, dbgen.CreateProjectParams{TenantID: tenant, AdvertiserID: proj.AdvertiserID, Name: newName, Status: "active"})
	if err != nil {
		return "", err
	}
	token, hash, err := newPostbackToken()
	if err != nil {
		return "", err
	}
	row, err := s.q.CreateCampaign(ctx, dbgen.CreateCampaignParams{
		TenantID: tenant, ProjectID: newProject.ID, Name: newName, Slug: newCode, Status: "paused", DestinationUrl: destination,
		PostbackTokenHash: hash, Eligibility: src.Eligibility, Commission: src.Commission, ConversionCap: src.ConversionCap,
	})
	if err != nil {
		return "", err
	}
	s.keepPostbackToken(ctx, tenant, row.ID, token)
	content := ""
	if c, err := s.lite.Content(ctx, srcCamp); err == nil {
		content = c.Body
	}
	if err := s.lite.SaveContent(ctx, row.ID, tenant, newName, destination, row.Eligibility, content); err != nil {
		return "", err
	}
	copied := map[string]int64{}
	// SQLite rows keyed by the campaign: copy each with the new campaign id, whatever their other columns are.
	for _, table := range []string{"campaign_offer", "member_price", "member_rate"} {
		n, err := s.lite.copyRows(ctx, table, "campaign_id", srcCamp.String(), row.ID.String())
		if err != nil {
			return "", fmt.Errorf("%s: %w", table, err)
		}
		copied[table] = n
	}
	for _, prefix := range []string{"payout_plan:", "project_billing:", "project_status_map:"} {
		if raw, _ := s.lite.TenantSetting(ctx, tenant, prefix+srcProject.String()); raw != "" {
			if err := s.lite.SaveTenantSetting(ctx, tenant, prefix+newProject.ID.String(), raw); err != nil {
				return "", err
			}
			copied[strings.TrimSuffix(prefix, ":")]++
		}
	}
	return fmt.Sprintf("campaign %s (%s) id=%s project=%s status=paused copied=%v\n", newCode, newName, row.ID, newProject.ID, copied), nil
}

// copyRows: every row of table whose key column is from, inserted again with to (SQLite, same columns).
func (l *liteDB) copyRows(ctx context.Context, table, key, from, to string) (int64, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return 0, err
	}
	var cols, sel []string
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil {
			cols = append(cols, `"`+c+`"`)
			if c == key {
				sel = append(sel, "?")
			} else {
				sel = append(sel, `"`+c+`"`)
			}
		}
	}
	rows.Close()
	if len(cols) == 0 {
		return 0, nil // the table does not exist on this copy
	}
	res, err := l.db.ExecContext(ctx, `INSERT INTO `+table+` (`+strings.Join(cols, ",")+`) SELECT `+strings.Join(sel, ",")+` FROM `+table+` WHERE "`+key+`" = ?`, to, from)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
