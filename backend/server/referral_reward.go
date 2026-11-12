package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/3rdvn/affiliate-saas/backend/internal/conversion"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	platformhttp "github.com/3rdvn/affiliate-saas/backend/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// Mời CTV (owner, 2026-11-07: "nó như 1 cái chiến dịch bth … vẫn lên đơn như bth"; first asked as "user được mời định
// danh này kia xong phát sinh đơn sẽ được 20k-100k tùy giá trị đơn … và chỉ hưởng 1 lần"). Any member (Publisher,
// DSA, TSA, TeamLead, AM, HOD) may invite. Once the person they invited has finished eKYC (kyc_request approved — an
// exemption does not count) and has a disbursed order (approved / paid, value > 0, approved after they signed up, not
// a MOI-CTV order) whose value is in a tier of the MOI-CTV campaign's Bảng hoa hồng, the HUB puts ONE order on the
// inviter in that campaign (config/projects/MOI-CTV.json "referral"): approved at once, or held when it looks like
// fraud (same CCCD, bank account or phone). From there it is an ordinary order: the commission is the tier
// (orderLevel → tableOwn, no Khoán / Chia), paid through Đối soát nhân sự with Thuế TNCN like any commission, cancelled
// or approved in Xử lý lead. A first order below every tier waits for a later one; an inviter who is locked or has no
// member record waits too. Only people who signed up after the campaign's start count. Release item moi_ctv_thuong;
// off = only TeamLead / AM codes are accepted (as before), no scan.
//
// Money safety: referral_rewards is UNIQUE per (tenant, invitee), per source order and per MOI-CTV order, written in
// the same transaction as the order, after the advisory lock referral:<tenant>:<invitee> — so two scans at once put
// one order. The MOI-CTV order's value is 0 (the invitee's order already counts in sales); the source value is kept
// in its params (_tier_value) and picks the tier.

const referralFeature = "moi_ctv_thuong"

var referralScanMu sync.Mutex

// referralRewardsSQL is migrations/0026_referral_rewards.sql, word for word (TestReferralMigrationMatches).
const referralRewardsSQL = `-- Mời CTV (owner, 2026-11-07: "nó như 1 cái chiến dịch bth … vẫn lên đơn như bth"): whoever a member invited, once
-- they have finished eKYC and have a disbursed order in a tier of the MOI-CTV campaign's table, gets the inviter one
-- order on that campaign, paid like any commission. Same statements run at startup (server.ensureReferralRewards),
-- since Prod is not migrated by a separate step. No foreign keys: the rows outlive a deleted member.

-- Who invited whom (kept apart from member_manager, which says who manages whom).
CREATE TABLE IF NOT EXISTS member_referrals (
  invitee_member_id uuid PRIMARY KEY,
  tenant_id uuid NOT NULL,
  referrer_member_id uuid NOT NULL,
  source text NOT NULL DEFAULT 'signup',
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (invitee_member_id <> referrer_member_id)
);
CREATE INDEX IF NOT EXISTS member_referrals_referrer_idx ON member_referrals (tenant_id, referrer_member_id, created_at DESC);

-- One MOI-CTV order per invited person, ever, and one per source order: the ledger that keeps the scan from putting
-- two orders on anyone. The money itself is the order (conversions) and what it earns; reward_amount and tier are the
-- table row when the order was made, for history only.
CREATE TABLE IF NOT EXISTS referral_rewards (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL,
  invitee_member_id uuid NOT NULL,
  referrer_member_id uuid NOT NULL,
  invitee_publisher_id uuid,
  referrer_publisher_id uuid,
  source_conversion_id uuid NOT NULL,
  conversion_id uuid,
  order_code text NOT NULL DEFAULT '',
  source_order_code text NOT NULL DEFAULT '',
  source_amount bigint NOT NULL DEFAULT 0,
  reward_amount bigint NOT NULL DEFAULT 0,
  tier jsonb NOT NULL DEFAULT '{}',
  flags text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, invitee_member_id),
  UNIQUE (source_conversion_id),
  UNIQUE (conversion_id)
);
CREATE INDEX IF NOT EXISTS referral_rewards_referrer_idx ON referral_rewards (tenant_id, referrer_member_id);
`

func (s *Server) ensureReferralRewards(ctx context.Context) {
	if _, err := s.pool.Exec(ctx, referralRewardsSQL); err != nil {
		slog.Error("referral reward tables", "err", err.Error())
	}
}

// ---- who may invite ----

var (
	referralRolesWide   = []string{"publisher", "dsa", "tsa", "team_lead", "am", "hod"}
	referralRolesNarrow = []string{"team_lead", "am"}
)

// referralRoles: the roles whose code a newcomer may enter — every member role once Mời CTV is on (owner,
// 2026-11-07); TeamLead and AM only while it is off (as before).
func (s *Server) referralRoles(ctx context.Context) []string {
	if s.referralOn(ctx) {
		return referralRolesWide
	}
	return referralRolesNarrow
}

// referralOn: Mời CTV is on here. Never in the Đối soát app (QA 2026-11-07): it serves Prod data with every switch
// on, so its API must not widen invite codes or put orders on anyone while HUB Prod still has the item off.
func (s *Server) referralOn(ctx context.Context) bool {
	return !DoisoatApp && s.featureOn(ctx, referralFeature)
}

// referralGate: 404 for a switched-off Mời CTV (and always in the Đối soát app).
func (s *Server) referralGate(w http.ResponseWriter, r *http.Request) bool {
	if DoisoatApp {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_released", "tính năng chưa mở trên bản này")
		return false
	}
	return s.featureGate(w, r, referralFeature)
}

// ---- the MOI-CTV campaign ----

// referralProjects: the unit's projects whose config file says "referral" (always a list, maybe empty). Their orders
// are the HUB's own — left out of partner reconciliation (finance.go listStatements, rebuildStatement, idCases) but
// paid to members like any order (member statements read every approved order).
func (s *Server) referralProjects(ctx context.Context, tenant uuid.UUID) []uuid.UUID {
	out := []uuid.UUID{}
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT project_id FROM campaigns WHERE tenant_id = $1`, tenant)
	if err != nil {
		return out
	}
	var projects []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if rows.Scan(&id) == nil {
			projects = append(projects, id)
		}
	}
	rows.Close()
	for _, id := range projects {
		if f := s.projectConfigOK(ctx, tenant, id); f != nil && f.Referral != nil {
			out = append(out, id)
		}
	}
	return out
}

// referralCampaignID: the unit's one Mời CTV campaign; uuid.Nil when there is none or more than one (then Mời CTV
// puts no order on anyone).
func (s *Server) referralCampaignID(ctx context.Context, tenant uuid.UUID) uuid.UUID {
	projects := s.referralProjects(ctx, tenant)
	if len(projects) != 1 {
		return uuid.Nil
	}
	var id uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM campaigns WHERE tenant_id = $1 AND project_id = $2`, tenant, projects[0]).Scan(&id); err != nil {
		return uuid.Nil
	}
	return id
}

func (s *Server) isReferralCampaign(ctx context.Context, tenant, campaign uuid.UUID) bool {
	id := s.referralCampaignID(ctx, tenant)
	return id != uuid.Nil && id == campaign
}

// referralProgram: the MOI-CTV campaign with its tier table. Only people who signed up from Start on count (no back
// pay): the campaign's start date, else the day it was made.
type referralProgram struct {
	Camp  dbgen.GetCampaignByTokenHashRow
	Tiers []offerRate
	Start time.Time
}

func (s *Server) referralProgramOf(ctx context.Context, tenant uuid.UUID) (referralProgram, bool, error) {
	id := s.referralCampaignID(ctx, tenant)
	if id == uuid.Nil {
		return referralProgram{}, false, nil
	}
	camp, err := s.campaignRow(ctx, tenant, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return referralProgram{}, false, nil
	}
	if err != nil {
		return referralProgram{}, false, err
	}
	p := referralProgram{Camp: camp, Start: camp.CreatedAt.Time}
	if camp.StartsAt.Valid {
		p.Start = camp.StartsAt.Time
	}
	if table := s.offerTable(ctx, id); tieredTable(table) {
		p.Tiers = table
	}
	return p, true, nil
}

// running: the campaign takes new orders now (active, inside its dates) and has a tier table.
func (p referralProgram) running(now time.Time) bool {
	c := p.Camp
	return c.Status == "active" && len(p.Tiers) > 0 && !(c.StartsAt.Valid && now.Before(c.StartsAt.Time)) && !(c.EndsAt.Valid && !now.Before(c.EndsAt.Time))
}

type referralTierView struct {
	Label  string `json:"label"`
	From   int64  `json:"from_minor"`
	To     int64  `json:"to_minor"` // 0 = no upper bound
	Amount int64  `json:"amount_minor"`
}

// referralProgramView: what the Mời CTV page shows of the campaign (read only; the table is edited on the campaign).
func (s *Server) referralProgramView(ctx context.Context, tenant uuid.UUID) (map[string]any, error) {
	p, ok, err := s.referralProgramOf(ctx, tenant)
	if err != nil {
		return nil, err
	}
	tiers := []referralTierView{}
	if !ok {
		return map[string]any{"active": false, "campaign": nil, "tiers": tiers, "start": nil}, nil
	}
	for _, t := range p.Tiers {
		tiers = append(tiers, referralTierView{Label: t.Label, From: t.FromMinor, To: t.ToMinor, Amount: t.AmountMinor})
	}
	return map[string]any{
		"active":   p.running(time.Now()),
		"campaign": map[string]any{"id": p.Camp.ID, "code": strings.ToUpper(p.Camp.Slug), "name": p.Camp.Name, "status": p.Camp.Status},
		"tiers":    tiers,
		"start":    p.Start,
	}, nil
}

// cleanReferralTiers checks the Mời CTV table (offer cleanedFor): fixed amounts only, every row a tier with a label
// of its own, sorted by "from", from ≤ to, only the top row open-ended, no overlap (review 2026-11-07).
func cleanReferralTiers(in []offerRate) ([]offerRate, error) {
	rows := append([]offerRate{}, in...)
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].FromMinor < rows[j].FromMinor })
	seen := map[string]bool{}
	for i, t := range rows {
		label := strings.ToLower(strings.TrimSpace(t.Label))
		switch {
		case t.Kind != "fixed":
			return nil, errString("Mời CTV: mỗi mức là số tiền cố định (đ)")
		case seen[label]:
			return nil, errString("Mời CTV: tên mức \"" + t.Label + "\" bị trùng")
		case t.FromMinor <= 0:
			return nil, errString("Mời CTV: mức \"" + t.Label + "\" cần \"Đơn từ\" lớn hơn 0")
		case t.ToMinor < 0 || (t.ToMinor != 0 && t.ToMinor < t.FromMinor):
			return nil, errString("Mời CTV: mức \"" + t.Label + "\": \"Đơn đến\" phải lớn hơn hoặc bằng \"Đơn từ\"")
		case t.ToMinor == 0 && i != len(rows)-1:
			return nil, errString("Mời CTV: chỉ mức cao nhất được để trống \"Đơn đến\" (không giới hạn)")
		case i > 0 && t.FromMinor <= rows[i-1].ToMinor:
			return nil, errString("Mời CTV: các mức bị chồng nhau quanh " + vnd(t.FromMinor))
		}
		seen[label] = true
	}
	return rows, nil
}

// ---- scan: find invited people who now qualify ----

type referralCandidate struct {
	Invitee     uuid.UUID // tenant_users.id
	Referrer    uuid.UUID
	JoinedAt    time.Time
	InviteePub  uuid.UUID
	InviteeUser uuid.UUID
	InviteeName string
}

type referralOrder struct {
	ID     uuid.UUID
	Code   string
	Amount int64
}

type referralScanResult struct {
	Checked  int `json:"checked"`
	Approved int `json:"approved"` // orders put on inviters, approved
	Held     int `json:"held"`     // orders put on inviters, held for a look (suspected fraud)
}

// kycApproved reads the identity check itself (an admin may have reset it since): approved only, no exemption.
func (s *Server) kycApproved(ctx context.Context, user uuid.UUID) (bool, error) {
	k, found, err := s.lite.KYC(ctx, user)
	if err != nil {
		return false, err
	}
	return found && k.Status == "approved", nil
}

// scanReferralRewards puts a MOI-CTV order on the inviter of whoever qualifies now in one unit (only = one invitee,
// uuid.Nil = all). Nothing while the item is off, the campaign is missing, paused, out of its dates or has no table.
//
// One scan at a time in this process (referralScanMu): a transaction holding an invitee's lock still needs a second
// pool connection inside applyOrder, so many scans each holding a connection while waiting on one lock would starve
// the pool (found in TestReferralOrderFlow, 2026-11-07).
func (s *Server) scanReferralRewards(ctx context.Context, tenant, only uuid.UUID) (referralScanResult, error) {
	var res referralScanResult
	if !s.referralOn(ctx) {
		return res, nil
	}
	referralScanMu.Lock()
	defer referralScanMu.Unlock()
	prog, ok, err := s.referralProgramOf(ctx, tenant)
	if err != nil || !ok || !prog.running(time.Now()) {
		return res, err
	}
	var onlyArg any
	if only != uuid.Nil {
		onlyArg = only
	}
	rows, err := s.pool.Query(ctx, `
SELECT mr.invitee_member_id, mr.referrer_member_id, mr.created_at, p.id, u.id, coalesce(nullif(u.display_name, ''), p.name)
FROM member_referrals mr
JOIN tenant_users tu ON tu.id = mr.invitee_member_id AND tu.tenant_id = mr.tenant_id
JOIN users u ON u.id = tu.user_id
JOIN publishers p ON p.tenant_id = mr.tenant_id AND lower(p.email) = lower(u.email)
WHERE mr.tenant_id = $1 AND mr.created_at >= $2 AND ($3::uuid IS NULL OR mr.invitee_member_id = $3)
  AND NOT EXISTS (SELECT 1 FROM referral_rewards rr WHERE rr.tenant_id = mr.tenant_id AND rr.invitee_member_id = mr.invitee_member_id)
ORDER BY mr.created_at`, tenant, prog.Start, onlyArg)
	if err != nil {
		return res, err
	}
	var list []referralCandidate
	for rows.Next() {
		var c referralCandidate
		if err := rows.Scan(&c.Invitee, &c.Referrer, &c.JoinedAt, &c.InviteePub, &c.InviteeUser, &c.InviteeName); err != nil {
			rows.Close()
			return res, err
		}
		list = append(list, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	var errs []error
	for _, c := range list {
		res.Checked++
		if ok, err := s.kycApproved(ctx, c.InviteeUser); err != nil {
			errs = append(errs, err)
			continue
		} else if !ok {
			continue
		}
		order, found, err := s.firstReferralOrder(ctx, tenant, c, prog)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !found {
			continue
		}
		out, err := s.creditReferral(ctx, tenant, c, order)
		if err != nil {
			slog.Error("referral_order", "tenant", tenant, "invitee", c.Invitee, "source", order.ID, "err", err.Error())
			errs = append(errs, err)
			continue
		}
		switch out {
		case "approved":
			res.Approved++
		case "hold":
			res.Held++
		}
	}
	return res, errors.Join(errs...)
}

// referralOrderWhere: an order of the invitee's that counts — disbursed, with a value, not a MOI-CTV order itself
// ($1 tenant, $2 invitee's member record, $3 the MOI-CTV campaign).
const referralOrderWhere = `c.tenant_id = $1 AND c.publisher_id = $2 AND c.status IN ('approved', 'paid') AND c.sale_amount > 0 AND c.campaign_id <> $3`

// firstReferralOrder: the invitee's earliest qualifying order (approved after they joined) whose value is in a tier;
// lower ones are passed over — the order waits for one that reaches a tier.
func (s *Server) firstReferralOrder(ctx context.Context, tenant uuid.UUID, c referralCandidate, prog referralProgram) (referralOrder, bool, error) {
	rows, err := s.pool.Query(ctx, `SELECT c.id, c.external_order_id, c.sale_amount FROM conversions c
WHERE `+referralOrderWhere+` AND `+approvalMomentSQL+` >= $4
  AND NOT EXISTS (SELECT 1 FROM referral_rewards rr WHERE rr.source_conversion_id = c.id)
ORDER BY `+approvalMomentSQL+`, c.created_at, c.id LIMIT 1000`, tenant, c.InviteePub, prog.Camp.ID, c.JoinedAt)
	if err != nil {
		return referralOrder{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var o referralOrder
		if err := rows.Scan(&o.ID, &o.Code, &o.Amount); err != nil {
			return referralOrder{}, false, err
		}
		if _, ok := pickTier(prog.Tiers, o.Amount); ok {
			return o, true, nil
		}
	}
	return referralOrder{}, false, rows.Err()
}

func referralLockKey(tenant, invitee uuid.UUID) string {
	return "referral:" + tenant.String() + ":" + invitee.String()
}

// referrerInfo: the inviter's member record and whether they are locked.
type referrerInfo struct {
	Pub    *uuid.UUID
	User   uuid.UUID
	Name   string
	Locked bool
}

func referrerOf(ctx context.Context, tx pgx.Tx, tenant, member uuid.UUID) (referrerInfo, bool, error) {
	var ri referrerInfo
	var pub *uuid.UUID
	var pubStatus *string
	var userStatus, memberStatus string
	err := tx.QueryRow(ctx, `SELECT u.id, coalesce(nullif(u.display_name, ''), u.email), u.status, tu.status, p.id, p.status
FROM tenant_users tu JOIN users u ON u.id = tu.user_id
LEFT JOIN publishers p ON p.tenant_id = tu.tenant_id AND lower(p.email) = lower(u.email)
WHERE tu.id = $1 AND tu.tenant_id = $2`, member, tenant).Scan(&ri.User, &ri.Name, &userStatus, &memberStatus, &pub, &pubStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return ri, false, nil
	}
	if err != nil {
		return ri, false, err
	}
	ri.Pub = pub
	ri.Locked = userStatus != "active" || memberStatus != "active" || (pubStatus != nil && *pubStatus == "disabled")
	return ri, true, nil
}

func digitsOnly(v string) string {
	var b strings.Builder
	for _, c := range v {
		if c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// referralFraud: why the order should be held for a look (none = approve it): the same identity card as the inviter
// or as another identified account, the same bank account or phone as the inviter.
func (s *Server) referralFraud(ctx context.Context, tx pgx.Tx, invitee referralCandidate, ref referrerInfo) ([]string, error) {
	var reasons []string
	ik, _, err := s.lite.KYC(ctx, invitee.InviteeUser)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, v := range []string{ik.IDNumber, ik.OldIDNumber} {
		if v = strings.ToUpper(strings.TrimSpace(v)); v != "" {
			ids = append(ids, v)
		}
	}
	if len(ids) > 0 {
		rk, found, err := s.lite.KYC(ctx, ref.User)
		if err != nil {
			return nil, err
		}
		sameAsRef := false
		if found {
			for _, v := range []string{rk.IDNumber, rk.OldIDNumber} {
				v = strings.ToUpper(strings.TrimSpace(v))
				for _, id := range ids {
					if v != "" && v == id {
						sameAsRef = true
					}
				}
			}
		}
		if sameAsRef {
			reasons = append(reasons, "CCCD người được mời trùng với người mời")
		} else {
			a, b := ids[0], ids[len(ids)-1]
			var n int
			if err := s.lite.db.QueryRowContext(ctx, `SELECT count(*) FROM kyc_request WHERE status = 'approved' AND user_id <> ?
AND (upper(trim(id_number)) IN (?, ?) OR (trim(old_id_number) <> '' AND upper(trim(old_id_number)) IN (?, ?)))`, invitee.InviteeUser.String(), a, b, a, b).Scan(&n); err != nil {
				return nil, err
			}
			if n > 0 {
				reasons = append(reasons, "CCCD người được mời trùng với một tài khoản đã định danh khác")
			}
		}
	}
	if ref.Pub != nil {
		var ip, ib, rp, rb string
		if err := tx.QueryRow(ctx, `SELECT
  coalesce((SELECT phone FROM member_profiles WHERE publisher_id = $1), ''), coalesce((SELECT bank_account_number FROM member_profiles WHERE publisher_id = $1), ''),
  coalesce((SELECT phone FROM member_profiles WHERE publisher_id = $2), ''), coalesce((SELECT bank_account_number FROM member_profiles WHERE publisher_id = $2), '')`,
			invitee.InviteePub, *ref.Pub).Scan(&ip, &ib, &rp, &rb); err != nil {
			return nil, err
		}
		if b := digitsOnly(ib); b != "" && b == digitsOnly(rb) {
			reasons = append(reasons, "trùng số tài khoản ngân hàng với người mời")
		}
		if p, ok := normalizePhone(ip); ok {
			if q, ok := normalizePhone(rp); ok && p == q {
				reasons = append(reasons, "trùng số điện thoại với người mời")
			}
		}
	}
	return reasons, nil
}

// referralOrderID: the MOI-CTV order code — MOICTV-<invitee's RD code>, or MOICTV-<8 characters of their member id>
// without one; a code already taken (an RD reused after a member was deleted) gets that suffix too.
func (s *Server) referralOrderID(ctx context.Context, tx pgx.Tx, tenant, campaign, invitee uuid.UUID) (string, error) {
	var rd string
	_ = s.lite.db.QueryRowContext(ctx, `SELECT rd FROM member_number WHERE tenant_user_id = ?`, invitee.String()).Scan(&rd)
	rd = strings.ToUpper(strings.TrimSpace(rd))
	short := strings.ToUpper(strings.ReplaceAll(invitee.String(), "-", "")[:8])
	candidates := []string{"MOICTV-" + short}
	if rd != "" {
		candidates = []string{"MOICTV-" + rd, "MOICTV-" + rd + "-" + short}
	}
	for _, code := range candidates {
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM conversions WHERE tenant_id = $1 AND campaign_id = $2 AND external_order_id = $3)`, tenant, campaign, code).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return code, nil
		}
	}
	return "", fmt.Errorf("mã đơn Mời CTV của %s đã có (%s)", invitee, strings.Join(candidates, ", "))
}

// creditReferral puts the one MOI-CTV order for this invitee on the inviter, in one transaction with its dedup row:
// "approved", "hold" (suspected fraud, for an admin to decide in Xử lý lead), or "" when nothing was written (already
// done, the invitation or the order changed, the inviter is locked / has no member record — that waits, silently).
// Locks, in order: the invitee's advisory lock (tried, not waited for) → member_referrals FOR SHARE → the source order FOR SHARE → the
// MOI-CTV campaign (applyOrder). An error rolls everything back; the next scan tries again.
func (s *Server) creditReferral(ctx context.Context, tenant uuid.UUID, c referralCandidate, order referralOrder) (string, error) {
	// The campaign and its table, read again now (before the transaction, so it holds one connection less).
	prog, ok, err := s.referralProgramOf(ctx, tenant)
	if err != nil || !ok || !prog.running(time.Now()) {
		return "", err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	// Try, never wait: whoever holds the lock (another process) is writing this very invitee; the dedup row decides.
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1, 0))`, referralLockKey(tenant, c.Invitee)).Scan(&locked); err != nil {
		return "", err
	}
	if !locked {
		return "", nil
	}
	var done bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM referral_rewards WHERE tenant_id = $1 AND invitee_member_id = $2)`, tenant, c.Invitee).Scan(&done); err != nil {
		return "", err
	}
	if done {
		return "", nil
	}
	// Read again under the lock: the invitation, the order.
	var referrer uuid.UUID
	var joined time.Time
	err = tx.QueryRow(ctx, `SELECT referrer_member_id, created_at FROM member_referrals WHERE tenant_id = $1 AND invitee_member_id = $2 FOR SHARE`, tenant, c.Invitee).Scan(&referrer, &joined)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if joined.Before(prog.Start) {
		return "", nil
	}
	c.Referrer, c.JoinedAt = referrer, joined
	var code string
	var amount int64
	err = tx.QueryRow(ctx, `SELECT c.external_order_id, c.sale_amount FROM conversions c WHERE c.id = $4 AND `+referralOrderWhere+` FOR SHARE`,
		tenant, c.InviteePub, prog.Camp.ID, order.ID).Scan(&code, &amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil // reassigned, cancelled, or a MOI-CTV order
	}
	if err != nil {
		return "", err
	}
	var after bool
	if err := tx.QueryRow(ctx, `SELECT `+approvalMomentSQL+` >= $2 FROM conversions c WHERE c.id = $1`, order.ID, joined).Scan(&after); err != nil {
		return "", err
	}
	tier, inTier := pickTier(prog.Tiers, amount)
	if !after || !inTier {
		return "", nil
	}
	if ok, err := s.kycApproved(ctx, c.InviteeUser); err != nil || !ok {
		return "", err
	}
	ref, found, err := referrerOf(ctx, tx, tenant, referrer)
	if err != nil {
		return "", err
	}
	if !found || ref.Pub == nil || ref.Locked { // gone, no member record, or locked: no order, nothing written — waits
		return "", nil
	}
	reasons, err := s.referralFraud(ctx, tx, c, ref)
	if err != nil {
		return "", err
	}
	status := conversion.Approved
	if len(reasons) > 0 {
		status = conversion.Hold
	}
	ext, err := s.referralOrderID(ctx, tx, tenant, prog.Camp.ID, c.Invitee)
	if err != nil {
		return "", err
	}
	tierRaw, _ := json.Marshal(map[string]any{"label": tier.Label, "from_minor": tier.FromMinor, "to_minor": tier.ToMinor, "amount_minor": tier.AmountMinor})
	var rewardID uuid.UUID
	err = tx.QueryRow(ctx, `INSERT INTO referral_rewards (tenant_id, invitee_member_id, referrer_member_id, invitee_publisher_id, referrer_publisher_id,
  source_conversion_id, order_code, source_order_code, source_amount, reward_amount, tier, flags)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) ON CONFLICT DO NOTHING RETURNING id`,
		tenant, c.Invitee, referrer, c.InviteePub, *ref.Pub, order.ID, ext, code, amount, tier.AmountMinor, string(tierRaw), strings.Join(reasons, "; ")).Scan(&rewardID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil // another scan did it
	}
	if err != nil {
		return "", err
	}
	zero := int64(0)
	params := map[string]string{
		"_biz_status":                status, // the base key itself: "approved" / "hold"
		"_tier_value":                strconv.FormatInt(amount, 10),
		"referral_invitee":           c.InviteeName,
		"referral_invitee_member":    c.Invitee.String(),
		"referral_source_order":      code,
		"referral_source_conversion": order.ID.String(),
	}
	if len(reasons) > 0 {
		params["referral_flags"] = strings.Join(reasons, "; ")
	}
	// The order value stays 0 (the invitee's order already counts in sales); its value sits in _tier_value.
	out, err := s.applyOrder(ctx, s.q.WithTx(tx), prog.Camp, integration.Normalized{
		ExternalOrderID: ext, Status: status, SaleAmount: 0, AdvertiserPayout: &zero, PublisherID: ref.Pub.String(), Params: params,
	})
	if err != nil {
		return "", err
	}
	if idem, _ := out["idempotent"].(bool); idem {
		return "", fmt.Errorf("mã đơn %s đã có", ext)
	}
	conv, ok := out["id"].(uuid.UUID)
	if !ok {
		return "", fmt.Errorf("đơn Mời CTV %s: không có mã đơn", ext)
	}
	if tag, err := tx.Exec(ctx, `UPDATE referral_rewards SET conversion_id = $2 WHERE id = $1 AND conversion_id IS NULL`, rewardID, conv); err != nil {
		return "", err
	} else if tag.RowsAffected() != 1 {
		return "", errors.New("referral reward row not updated")
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return status, nil
}

// RunReferralRewardLoop: every 5 minutes, put MOI-CTV orders on whoever qualifies (UAT and Prod; not the Đối soát app).
func (s *Server) RunReferralRewardLoop(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		s.scanReferralAll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) scanReferralAll(ctx context.Context) {
	if !s.referralOn(ctx) {
		return
	}
	rows, err := s.pool.Query(ctx, `SELECT id FROM tenants WHERE status = 'active'`)
	if err != nil {
		slog.Error("referral_scan", "err", err.Error())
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
	for _, tenant := range tenants {
		if _, err := s.scanReferralRewards(ctx, tenant, uuid.Nil); err != nil {
			slog.Error("referral_scan", "tenant", tenant, "err", err.Error())
		}
	}
}

// scanReferralUserSoon: after an identity is approved, look at that person at once (in the background).
func (s *Server) scanReferralUserSoon(tenant, user uuid.UUID) {
	if !s.referralOn(context.Background()) {
		return
	}
	goSafe("referral_scan", func() {
		ctx := context.Background()
		var member uuid.UUID
		if err := s.pool.QueryRow(ctx, `SELECT id FROM tenant_users WHERE tenant_id = $1 AND user_id = $2`, tenant, user).Scan(&member); err != nil {
			return
		}
		if _, err := s.scanReferralRewards(ctx, tenant, member); err != nil {
			slog.Error("referral_scan", "tenant", tenant, "member", member, "err", err.Error())
		}
	})
}

// ---- the people someone invited, with where each one stands ----

type referralPerson struct {
	MemberID uuid.UUID `json:"member_id"`
	Name     string    `json:"name"`
	Email    string    `json:"email"`
	Code     string    `json:"code"` // RD code
	JoinedAt time.Time `json:"joined_at"`
	// not_eligible (signed up before the campaign start, or no campaign) | kyc_none | kyc_pending | waiting_order |
	// ordered (a MOI-CTV order is on the inviter; see order_*)
	Status string `json:"status"`
	// The MOI-CTV order, read from conversions: order_state approved (approved / paid) | pending (pending / hold) |
	// cancelled (rejected / cancelled); commission = its member commission while approved, else 0.
	OrderID         *uuid.UUID `json:"order_id"`
	OrderCode       string     `json:"order_code"`
	OrderStatus     string     `json:"order_status"`
	OrderState      string     `json:"order_state"`
	Commission      int64      `json:"commission"`
	SourceOrderCode string     `json:"source_order_code"`
	SourceAmount    int64      `json:"source_amount"`
	OrderedAt       *time.Time `json:"ordered_at"`
}

func referralOrderState(status string) string {
	switch status {
	case "approved", "paid":
		return "approved"
	case "pending", "hold":
		return "pending"
	case "rejected", "cancelled":
		return "cancelled"
	}
	return ""
}

func referralPage(r *http.Request) (page, size int) {
	page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	size, _ = strconv.Atoi(r.URL.Query().Get("page_size"))
	if size < 1 {
		size = 20
	}
	return max(page, 1), min(size, 200)
}

// referralPeople: one page of the people referrer invited, newest first.
func (s *Server) referralPeople(ctx context.Context, tenant, referrer uuid.UUID, page, size int) ([]referralPerson, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM member_referrals WHERE tenant_id = $1 AND referrer_member_id = $2`, tenant, referrer).Scan(&total); err != nil {
		return nil, 0, err
	}
	pages := max(1, (total+size-1)/size)
	page = min(page, pages)
	rows, err := s.pool.Query(ctx, `SELECT mr.invitee_member_id, coalesce(u.id, '00000000-0000-0000-0000-000000000000'::uuid), coalesce(nullif(u.display_name, ''), u.email, ''), coalesce(u.email, ''), mr.created_at,
  rr.id IS NOT NULL, rr.conversion_id, coalesce(c.external_order_id, rr.order_code, ''), coalesce(c.status, ''), coalesce(c.publisher_commission, 0)::bigint,
  coalesce(rr.source_order_code, ''), coalesce(rr.source_amount, 0)::bigint, rr.created_at
FROM member_referrals mr
LEFT JOIN tenant_users tu ON tu.id = mr.invitee_member_id
LEFT JOIN users u ON u.id = tu.user_id
LEFT JOIN referral_rewards rr ON rr.tenant_id = mr.tenant_id AND rr.invitee_member_id = mr.invitee_member_id
LEFT JOIN conversions c ON c.id = rr.conversion_id
WHERE mr.tenant_id = $1 AND mr.referrer_member_id = $2
ORDER BY mr.created_at DESC, mr.invitee_member_id LIMIT $3 OFFSET $4`, tenant, referrer, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	type raw struct {
		p       referralPerson
		user    uuid.UUID
		ordered bool
	}
	var list []raw
	for rows.Next() {
		var x raw
		if err := rows.Scan(&x.p.MemberID, &x.user, &x.p.Name, &x.p.Email, &x.p.JoinedAt, &x.ordered, &x.p.OrderID, &x.p.OrderCode, &x.p.OrderStatus, &x.p.Commission,
			&x.p.SourceOrderCode, &x.p.SourceAmount, &x.p.OrderedAt); err != nil {
			rows.Close()
			return nil, 0, err
		}
		list = append(list, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	prog, started, err := s.referralProgramOf(ctx, tenant)
	if err != nil {
		return nil, 0, err
	}
	kyc := s.lite.KYCStatuses(ctx, tenant)
	codes := s.memberCodes(ctx, tenant)
	out := []referralPerson{}
	for _, x := range list {
		p := x.p
		p.Code = codes[p.MemberID]
		switch {
		case x.ordered:
			p.Status = "ordered"
			p.OrderState = referralOrderState(p.OrderStatus)
		case !started || p.JoinedAt.Before(prog.Start):
			p.Status = "not_eligible"
		case kyc[x.user] == "approved":
			p.Status = "waiting_order"
		case kyc[x.user] == "pending":
			p.Status = "kyc_pending"
		default:
			p.Status = "kyc_none"
		}
		if p.OrderState != "approved" {
			p.Commission = 0
		}
		out = append(out, p)
	}
	return out, total, nil
}

// GET /account/referral/people?page=&page_size= — the people I invited, newest first, with the campaign's tier
// table (read only) and what my MOI-CTV orders earned so far (approved / paid).
func (s *Server) myReferralPeople(w http.ResponseWriter, r *http.Request) {
	if !s.referralGate(w, r) {
		return
	}
	ctx := r.Context()
	tenant := s.tenantOf(r)
	member, ok := platformhttp.TenantUserID(ctx)
	if !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "không có tài khoản thành viên")
		return
	}
	if !s.lite.canRefer(ctx, member, s.referralRoles(ctx)) {
		platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "vai trò này không mời CTV được")
		return
	}
	page, size := referralPage(r)
	items, total, err := s.referralPeople(ctx, tenant, member, page, size)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	program, err := s.referralProgramView(ctx, tenant)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var earned int64
	if err := s.pool.QueryRow(ctx, `SELECT coalesce(sum(c.publisher_commission), 0)::bigint FROM referral_rewards rr JOIN conversions c ON c.id = rr.conversion_id
WHERE rr.tenant_id = $1 AND rr.referrer_member_id = $2 AND c.status IN ('approved', 'paid')`, tenant, member).Scan(&earned); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{
		"items": items, "total": total, "page": min(page, max(1, (total+size-1)/size)), "page_size": size,
		"program": program, "earned": earned,
	})
}
