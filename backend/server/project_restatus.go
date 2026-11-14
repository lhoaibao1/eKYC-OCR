package server

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
	"github.com/google/uuid"
)

type statusApplication struct {
	Updated   int      `json:"updated"`
	Unchanged int      `json:"unchanged"`
	Blocked   int      `json:"blocked"`
	Failed    int      `json:"failed"`
	Details   []string `json:"details"`
}

func (a *statusApplication) detail(message string) {
	if len(a.Details) < 25 {
		a.Details = append(a.Details, message)
	}
}
func (a *statusApplication) add(b statusApplication) {
	a.Updated += b.Updated
	a.Unchanged += b.Unchanged
	a.Blocked += b.Blocked
	a.Failed += b.Failed
	for _, v := range b.Details {
		a.detail(v)
	}
}

// A new map applies to stored orders without depending on the availability of the partner API.
// Financial transitions go through applyOrder; finished amounts are never rewritten by a configuration change.
func (s *Server) RestatusProject(ctx context.Context, code string, apply bool) ([]string, error) {
	var tenant, project uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT tenant_id,project_id FROM campaigns WHERE upper(slug)=upper($1) LIMIT 1`, code).Scan(&tenant, &project); err != nil {
		return nil, fmt.Errorf("no campaign %s: %w", code, err)
	}
	return s.restatusProject(ctx, tenant, project, apply)
}
func (s *Server) restatusProject(ctx context.Context, tenant, project uuid.UUID, apply bool) ([]string, error) {
	result, err := s.applyStoredProjectStatuses(ctx, tenant, project, apply)
	verb := "sẽ đổi"
	if apply {
		verb = "đã đổi"
	}
	lines := append([]string{}, result.Details...)
	return append(lines, fmt.Sprintf("%s %d đơn; %d không đổi; %d cần kiểm tra; %d lỗi", verb, result.Updated, result.Unchanged, result.Blocked, result.Failed)), err
}

func storedStatusTarget(params map[string]string, m projectStatusMap, bases map[string]string) (base, biz string, ok bool) {
	key := strings.TrimSpace(params["status"])
	if key == "" {
		key = "(trống)"
	}
	tries := []string{}
	if confirmed := params["is_confirmed"]; confirmed != "" {
		tries = append(tries, key+"_"+confirmed)
	}
	if group := strings.TrimSpace(params[m.GroupField]); m.GroupField != "" && group != "" {
		tries = append(tries, group+" · "+key, group)
	}
	tries = append(tries, key)
	for _, try := range tries {
		if biz = lookupStatus(m.Map, try); biz != "" {
			break
		}
	}
	if biz == "" {
		biz = params["_biz_status"]
	}
	base, ok = bases[biz]
	if !ok {
		return "", "", false
	}
	if baseStatuses[biz] {
		biz = ""
	}
	return base, biz, true
}

func (s *Server) applyStoredProjectStatuses(ctx context.Context, tenant, project uuid.UUID, apply bool) (statusApplication, error) {
	result := statusApplication{Details: []string{}}
	// Share the importer's project lock so a network sync cannot race an offline replay.
	if apply {
		conn, err := s.pool.Acquire(ctx)
		if err != nil {
			return result, err
		}
		defer conn.Release()
		lock := "partner-sync:" + tenant.String() + ":" + project.String()
		if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1,0))`, lock); err != nil {
			return result, err
		}
		defer func() {
			unlock, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := conn.Exec(unlock, `SELECT pg_advisory_unlock(hashtextextended($1,0))`, lock); err != nil {
				_ = conn.Conn().Close(unlock)
			}
		}()
	}
	mapping, bases := s.projectStatuses(ctx, tenant, project), s.statusBases(ctx, tenant)
	rs, err := s.pool.Query(ctx, `SELECT id FROM conversions WHERE tenant_id=$1 AND project_id=$2 ORDER BY id`, tenant, project)
	if err != nil {
		return result, err
	}
	ids := []uuid.UUID{}
	for rs.Next() {
		var id uuid.UUID
		if err := rs.Scan(&id); err != nil {
			rs.Close()
			return result, err
		}
		ids = append(ids, id)
	}
	err = rs.Err()
	rs.Close()
	if err != nil {
		return result, err
	}
	for _, id := range ids {
		outcome, err := s.applyStoredStatus(ctx, tenant, id, mapping, bases, apply)
		if err != nil {
			result.Failed++
			result.detail(fmt.Sprintf("%s: %v", id, err))
			continue
		}
		switch outcome {
		case "updated":
			result.Updated++
		case "blocked":
			result.Blocked++
			result.detail(id.String() + ": đơn đã duyệt/đã thanh toán; cần kiểm tra trước khi đổi cách tính tiền")
		default:
			result.Unchanged++
		}
	}
	return result, nil
}

func (s *Server) applyStoredStatus(ctx context.Context, tenant, id uuid.UUID, mapping projectStatusMap, bases map[string]string, apply bool) (string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	var locked uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM conversions WHERE id=$1 AND tenant_id=$2 FOR UPDATE`, id, tenant).Scan(&locked); err != nil {
		return "", err
	}
	q := s.q.WithTx(tx)
	row, err := q.GetConversion(ctx, dbgen.GetConversionParams{ID: id, TenantID: tenant})
	if err != nil {
		return "", err
	}
	params := metadataParams(row.Metadata)
	base, biz, ok := storedStatusTarget(params, mapping, bases)
	if !ok {
		return "unchanged", nil
	}
	desired := base
	if row.Status == "paid" && base == "approved" {
		desired = "paid"
	}
	if row.Status == desired && params["_biz_status"] == biz {
		return "unchanged", nil
	}
	if row.Status == "paid" && row.Status != desired {
		return "blocked", nil
	}
	if !apply {
		return "updated", nil
	}
	patch := map[string]string{"_biz_status": biz}
	if row.Status != desired {
		if row.Status == "approved" {
			// Approved → another status (owner, 2026-11-13: a map set right must take effect, "đổi xong đéo ăn"):
			// only while nothing was booked on the order; otherwise it stays and is listed as blocked.
			_, err = s.unapproveUnbooked(ctx, q, row, desired, "")
		} else {
			var camp dbgen.GetCampaignByTokenHashRow
			if camp, err = s.campaignRow(ctx, tenant, row.CampaignID); err != nil {
				return "", err
			}
			payout := row.AdvertiserPayout
			in := integration.Normalized{ExternalOrderID: row.ExternalOrderID, Status: desired, SaleAmount: row.SaleAmount, AdvertiserPayout: &payout, CustomerGroup: row.CustomerGroup, Params: patch}
			_, err = s.applyOrder(ctx, q, camp, in)
		}
		if errors.Is(err, errOrderConflict) {
			return "blocked", nil
		}
		if err != nil {
			return "", err
		}
	}
	// Even an idempotent money-state transition must apply the business label, using the latest locked metadata.
	var metadata string
	if err := tx.QueryRow(ctx, `SELECT metadata FROM conversions WHERE id=$1 AND tenant_id=$2`, id, tenant).Scan(&metadata); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `UPDATE conversions SET metadata=$3,updated_at=now() WHERE id=$1 AND tenant_id=$2`, id, tenant, mergeLeadParams(metadata, patch)); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return "updated", nil
}

func (s *Server) applyStoredTenantStatuses(ctx context.Context, tenant uuid.UUID) (statusApplication, error) {
	result := statusApplication{Details: []string{}}
	rs, err := s.pool.Query(ctx, `SELECT id FROM projects WHERE tenant_id=$1 ORDER BY id`, tenant)
	if err != nil {
		return result, err
	}
	ids := []uuid.UUID{}
	for rs.Next() {
		var id uuid.UUID
		if err := rs.Scan(&id); err != nil {
			rs.Close()
			return result, err
		}
		ids = append(ids, id)
	}
	err = rs.Err()
	rs.Close()
	if err != nil {
		return result, err
	}
	for _, id := range ids {
		part, err := s.applyStoredProjectStatuses(ctx, tenant, id, true)
		result.add(part)
		if err != nil {
			result.Failed++
			result.detail(fmt.Sprintf("%s: %v", id, err))
		}
	}
	return result, nil
}
