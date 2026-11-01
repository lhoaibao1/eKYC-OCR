package server

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"

	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

// CampaignInput: bin/api campaign-create — the owner's "thêm camp" done by the operator through the same checks as
// the setup dialog (Tạo chiến dịch): a new project under an advertiser, its campaign, its postback token.
type CampaignInput struct {
	Tenant      string // unit slug
	Advertiser  string // advertiser name, e.g. ACCESSTRADE
	Name        string
	Code        string
	Link        string // the partner link with its macros
	Status      string // active | paused
	Eligibility string // open | approval
	Category    string // the catalog industry
}

func (s *Server) CreateCampaign(ctx context.Context, in CampaignInput) (uuid.UUID, error) {
	var tenant uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM tenants WHERE slug = $1`, in.Tenant).Scan(&tenant); err != nil {
		return uuid.Nil, errors.New("unit not found: " + in.Tenant)
	}
	var adv uuid.UUID
	if err := s.pool.QueryRow(ctx, `SELECT id FROM advertisers WHERE tenant_id = $1 AND upper(name) = upper($2) AND status = 'active'`, tenant, in.Advertiser).Scan(&adv); err != nil {
		return uuid.Nil, errors.New("advertiser not found: " + in.Advertiser)
	}
	// The partner's fee and the members' rate are set by the owner afterwards (Cài đặt chiến dịch / Khoán hoa hồng).
	zero := json.RawMessage(`{"advertiser":{"model":"fixed","fixed_minor":0},"publisher":{"model":"fixed","fixed_minor":0}}`)
	body := campaignBody{Name: in.Name, Slug: in.Code, Status: in.Status, DestinationURL: in.Link, Eligibility: in.Eligibility, Commission: zero}
	spec, dest, starts, ends, err := body.validated()
	if err != nil {
		return uuid.Nil, err
	}
	code := campaignCode(in.Code)
	if s.campaignCodeTaken(ctx, tenant, code, uuid.Nil) {
		return uuid.Nil, errors.New("campaign code already used: " + code)
	}
	project, err := s.q.CreateProject(ctx, dbgen.CreateProjectParams{TenantID: tenant, AdvertiserID: adv, Name: strings.TrimSpace(in.Name), Status: "active"})
	if err != nil {
		return uuid.Nil, err
	}
	token, hash, err := newPostbackToken()
	if err != nil {
		return uuid.Nil, err
	}
	raw, _ := json.Marshal(spec)
	row, err := s.q.CreateCampaign(ctx, dbgen.CreateCampaignParams{
		TenantID: tenant, ProjectID: project.ID, Name: strings.TrimSpace(in.Name), Slug: code,
		Status: body.Status, DestinationUrl: dest, PostbackTokenHash: hash, Eligibility: body.Eligibility,
		Commission: string(raw), StartsAt: pgTimePtr(starts), EndsAt: pgTimePtr(ends),
	})
	if err != nil {
		return uuid.Nil, err
	}
	if err := s.lite.SaveContent(ctx, row.ID, tenant, row.Name, row.DestinationUrl, row.Eligibility, ""); err != nil {
		return row.ID, err
	}
	s.keepPostbackToken(ctx, tenant, row.ID, token)
	if in.Category != "" {
		offer := emptyOffer()
		offer.Category = in.Category
		if err := s.lite.SaveOffer(ctx, row.ID, tenant, offer); err != nil {
			return row.ID, err
		}
	}
	return row.ID, nil
}
