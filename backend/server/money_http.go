package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/3rdvn/affiliate-saas/backend/internal/click"
	"github.com/3rdvn/affiliate-saas/backend/internal/commission"
	"github.com/3rdvn/affiliate-saas/backend/internal/conversion"
	"github.com/3rdvn/affiliate-saas/backend/internal/integration"
	"github.com/3rdvn/affiliate-saas/backend/internal/ledger"
	"github.com/3rdvn/affiliate-saas/backend/internal/licensing"
	"github.com/3rdvn/affiliate-saas/backend/internal/payment"
	"github.com/3rdvn/affiliate-saas/backend/internal/usage"
	platformhttp "github.com/3rdvn/affiliate-saas/internal/platform/http"
	dbgen "github.com/3rdvn/affiliate-saas/sql/generated"
)

func (s *Server) createTrackingLink(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "tracking", "tracking.manage") {
		return
	}
	var body struct {
		CampaignID  uuid.UUID `json:"campaign_id"`
		PublisherID uuid.UUID `json:"publisher_id"`
		Sub1        string    `json:"sub1"`
		Sub2        string    `json:"sub2"`
		Sub3        string    `json:"sub3"`
		Sub4        string    `json:"sub4"`
		Sub5        string    `json:"sub5"`
		UTMSource   string    `json:"utm_source"`
		UTMMedium   string    `json:"utm_medium"`
		UTMCampaign string    `json:"utm_campaign"`
		UTMContent  string    `json:"utm_content"`
		UTMTerm     string    `json:"utm_term"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	camp, err := s.q.GetCampaign(r.Context(), dbgen.GetCampaignParams{ID: body.CampaignID, TenantID: tenantID})
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign not found")
		return
	}
	pub, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: body.PublisherID, TenantID: tenantID})
	if isNotFound(err) || pub.Status != "approved" {
		badRequest(w, r, "publisher is not approved in this tenant")
		return
	}
	if camp.Eligibility == "approval" {
		mem, err := s.q.GetMembershipPair(r.Context(), dbgen.GetMembershipPairParams{TenantID: tenantID, CampaignID: camp.ID, PublisherID: pub.ID})
		if isNotFound(err) || mem.Status != "approved" {
			platformhttp.WriteError(w, r, http.StatusForbidden, "forbidden", "publisher is not approved for this campaign")
			return
		}
	}
	code, err := newCode()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	row, err := s.q.CreateTrackingLink(r.Context(), dbgen.CreateTrackingLinkParams{
		TenantID: tenantID, ProjectID: camp.ProjectID, CampaignID: camp.ID, PublisherID: pub.ID,
		Code: code, DestinationUrl: camp.DestinationUrl, Sub1: body.Sub1, Sub2: body.Sub2, Sub3: body.Sub3,
		Sub4: body.Sub4, Sub5: body.Sub5, UtmSource: body.UTMSource, UtmMedium: body.UTMMedium,
		UtmCampaign: body.UTMCampaign, UtmContent: body.UTMContent, UtmTerm: body.UTMTerm, Status: "active",
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{
		"id": row.ID, "code": row.Code, "campaign_id": row.CampaignID, "publisher_id": row.PublisherID, "url": "/api/v1/track/" + row.Code,
	})
}

func (s *Server) listTrackingLinks(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "tracking", "tracking.manage") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListTrackingLinks(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "code": row.Code, "campaign_id": row.CampaignID, "publisher_id": row.PublisherID, "status": row.Status})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) trackClick(w http.ResponseWriter, r *http.Request) {
	link, err := s.q.GetTrackingLinkByCode(r.Context(), chi.URLParam(r, "code"))
	if isNotFound(err) || link.Status != "active" {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "tracking link not found")
		return
	}
	ok, err := s.moduleOn(r.Context(), link.TenantID, "tracking")
	if err != nil || !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "tracking is not licensed")
		return
	}
	camp, err := s.q.GetCampaign(r.Context(), dbgen.GetCampaignParams{ID: link.CampaignID, TenantID: link.TenantID})
	if err != nil || camp.Status != "active" {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "campaign is not active")
		return
	}
	publicID, err := click.NewPublicID()
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	sub := func(q, fallback string) string {
		if v := strings.TrimSpace(r.URL.Query().Get(q)); v != "" {
			return v
		}
		return fallback
	}
	values := map[string]string{
		"click_id": publicID, "publisher_id": link.PublisherID.String(), "campaign_id": link.CampaignID.String(),
		"sub1": sub("sub1", link.Sub1), "sub2": sub("sub2", link.Sub2), "sub3": sub("sub3", link.Sub3),
		"sub4": sub("sub4", link.Sub4), "sub5": sub("sub5", link.Sub5),
		"utm_source": link.UtmSource, "utm_medium": link.UtmMedium, "utm_campaign": link.UtmCampaign,
		"utm_content": link.UtmContent, "utm_term": link.UtmTerm,
	}
	dest := expandURL(link.DestinationUrl, values)
	row, err := s.q.InsertClick(r.Context(), dbgen.InsertClickParams{
		PublicID: publicID, TenantID: link.TenantID, TrackingLinkID: link.ID, PublisherID: link.PublisherID,
		CampaignID: link.CampaignID, ProjectID: link.ProjectID, Ip: platformhttp.ClientIP(r),
		UserAgent: trim(r.UserAgent(), 300), Referer: trim(r.Referer(), 500), Destination: dest,
		Sub1: values["sub1"], Sub2: values["sub2"], Sub3: values["sub3"], Sub4: values["sub4"], Sub5: values["sub5"],
		UtmSource: link.UtmSource, UtmMedium: link.UtmMedium, UtmCampaign: link.UtmCampaign, UtmContent: link.UtmContent, UtmTerm: link.UtmTerm,
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	_, _ = s.q.AddUsage(r.Context(), dbgen.AddUsageParams{TenantID: link.TenantID, Metric: "clicks", WindowStart: pgTime(usage.Day(time.Now())), Amount: 1})
	w.Header().Set("X-Click-Id", row.PublicID)
	http.Redirect(w, r, dest, http.StatusFound)
}

func (s *Server) receivePostback(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	sum := sha256.Sum256([]byte(token))
	camp, err := s.q.GetCampaignByTokenHash(r.Context(), sum[:])
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusUnauthorized, "unauthorized", "invalid postback token")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	ok, err := s.moduleOn(r.Context(), camp.TenantID, "postback")
	if err != nil || !ok {
		platformhttp.WriteError(w, r, http.StatusForbidden, "license_blocked", "postback is not licensed")
		return
	}
	payload, raw, err := readPayload(r)
	if err != nil {
		badRequest(w, r, "invalid payload")
		return
	}
	mapping := integration.DefaultMapping()
	if profile, err := s.q.GetIntegration(r.Context(), dbgen.GetIntegrationParams{ProjectID: camp.ProjectID, TenantID: camp.TenantID}); err == nil {
		fields := profile.FieldMap
		if strings.TrimSpace(fields) == "" {
			fields = "{}"
		}
		statusMap := profile.StatusMap
		if strings.TrimSpace(statusMap) == "" {
			statusMap = "{}"
		}
		if parsed, err := integration.ParseMapping(`{"fields":` + fields + `,"status":` + statusMap + `}`); err == nil {
			mapping = parsed
		}
	}
	norm, nerr := integration.Normalize(payload, mapping)
	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := s.q.WithTx(tx)
	if nerr != nil {
		_, _ = q.InsertPostbackEvent(r.Context(), dbgen.InsertPostbackEventParams{
			TenantID: camp.TenantID, CampaignID: camp.ID, RawBody: trim(raw, 8000), Result: "rejected", Error: nerr.Error(),
		})
		_ = tx.Commit(r.Context())
		badRequest(w, r, "invalid postback payload")
		return
	}
	if _, err := tx.Exec(r.Context(), "SAVEPOINT apply"); err != nil {
		writeInternal(w, r, err)
		return
	}
	result, aerr := s.applyOrder(r.Context(), q, camp, norm)
	if aerr != nil {
		if _, err := tx.Exec(r.Context(), "ROLLBACK TO SAVEPOINT apply"); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	eventResult := "accepted"
	eventErr := ""
	status := http.StatusOK
	code := ""
	msg := ""
	if aerr != nil {
		eventErr = aerr.Error()
		switch {
		case errors.Is(aerr, errOrderConflict):
			eventResult, status, code, msg = "conflict", http.StatusConflict, "conflict", "approved financials cannot change"
		case errors.Is(aerr, errCap):
			eventResult, status, code, msg = "rejected", http.StatusConflict, "cap_reached", "campaign conversion cap reached"
		default:
			eventResult, status, code, msg = "rejected", http.StatusUnprocessableEntity, "invalid_transition", aerr.Error()
		}
	}
	normJSON, _ := json.Marshal(norm)
	if _, err := q.InsertPostbackEvent(r.Context(), dbgen.InsertPostbackEventParams{
		TenantID: camp.TenantID, CampaignID: camp.ID, RawBody: trim(raw, 8000), Normalized: string(normJSON), Result: eventResult, Error: eventErr,
	}); err != nil {
		writeInternal(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	if aerr != nil {
		platformhttp.WriteError(w, r, status, code, msg)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, result)
}

type orderView struct {
	ID, TenantID, ProjectID         uuid.UUID
	Status, Commission, Eligibility string
	ConversionCap                   int64
	StartsAt, EndsAt                pgtype.Timestamptz
}

func (s *Server) applyOrder(ctx context.Context, q *dbgen.Queries, camp dbgen.GetCampaignByTokenHashRow, in integration.Normalized) (map[string]any, error) {
	view := orderView{ID: camp.ID, TenantID: camp.TenantID, ProjectID: camp.ProjectID, Status: camp.Status, Commission: camp.Commission, Eligibility: camp.Eligibility, ConversionCap: camp.ConversionCap, StartsAt: camp.StartsAt, EndsAt: camp.EndsAt}
	now := time.Now()
	if view.Status != "active" || (view.StartsAt.Valid && now.Before(view.StartsAt.Time)) || (view.EndsAt.Valid && !now.Before(view.EndsAt.Time)) {
		return nil, errors.New("campaign is not accepting conversions")
	}
	var publisherID uuid.UUID
	var clickID uuid.UUID
	if in.ClickID != "" {
		cl, err := q.GetClickByPublicID(ctx, in.ClickID)
		if err != nil || cl.TenantID != view.TenantID || cl.CampaignID != view.ID {
			return nil, errors.New("click does not belong to this campaign")
		}
		publisherID = cl.PublisherID
		clickID = cl.ID
	} else if in.PublisherID != "" {
		id, err := uuid.Parse(in.PublisherID)
		if err != nil {
			return nil, errors.New("invalid publisher")
		}
		publisherID = id
	}
	if publisherID != uuid.Nil {
		pub, err := q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: publisherID, TenantID: view.TenantID})
		if err != nil || pub.Status != "approved" {
			return nil, errors.New("publisher is not approved")
		}
		if view.Eligibility == "approval" {
			mem, err := q.GetMembershipPair(ctx, dbgen.GetMembershipPairParams{TenantID: view.TenantID, CampaignID: view.ID, PublisherID: publisherID})
			if err != nil || mem.Status != "approved" {
				return nil, errors.New("publisher is not approved for this campaign")
			}
		}
	}
	spec, err := commission.Parse(view.Commission)
	if err != nil {
		return nil, err
	}
	group := ""
	if publisherID != uuid.Nil {
		pub, _ := q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: publisherID, TenantID: view.TenantID})
		group = pub.GroupCode
	}
	calc, err := commission.Calculate(spec, in.SaleAmount, group, in.CustomerGroup)
	if err != nil {
		return nil, err
	}
	if in.AdvertiserPayout != nil {
		calc.AdvertiserPayout = *in.AdvertiserPayout
		calc.NetworkRevenue = calc.AdvertiserPayout - calc.PublisherCommission
	}
	existing, err := q.GetConversionByOrder(ctx, dbgen.GetConversionByOrderParams{TenantID: view.TenantID, CampaignID: view.ID, ExternalOrderID: in.ExternalOrderID})
	if err != nil && !isNotFound(err) {
		return nil, err
	}
	if isNotFound(err) {
		if in.Status == conversion.Approved && publisherID == uuid.Nil {
			return nil, errors.New("approved conversion requires a publisher")
		}
		if in.Status == conversion.Approved {
			if err := q.LockCampaign(ctx, dbgen.LockCampaignParams{ID: view.ID, TenantID: view.TenantID}); err != nil {
				return nil, err
			}
			if err := s.underCap(ctx, q, view); err != nil {
				return nil, err
			}
		}
		row, err := q.InsertConversion(ctx, dbgen.InsertConversionParams{
			TenantID: view.TenantID, CampaignID: view.ID, ProjectID: view.ProjectID,
			PublisherID: pgUUID(publisherID), ClickID: pgUUID(clickID), ExternalOrderID: in.ExternalOrderID,
			Status: in.Status, SaleAmount: in.SaleAmount, AdvertiserPayout: calc.AdvertiserPayout,
			PublisherCommission: calc.PublisherCommission, NetworkRevenue: calc.NetworkRevenue,
			CommissionSnapshot: snapshot(spec, calc, in.Status), CustomerGroup: in.CustomerGroup, Metadata: "{}",
			ApprovedAt: approvedAt(in.Status),
		})
		if err != nil {
			return nil, err
		}
		if in.Status == conversion.Approved {
			if err := s.postEarning(ctx, q, row, group); err != nil {
				return nil, err
			}
		}
		return map[string]any{"id": row.ID, "status": row.Status, "idempotent": false, "publisher_commission": row.PublisherCommission}, nil
	}
	if !conversion.CanTransition(existing.Status, in.Status) {
		return nil, errors.New("illegal status transition")
	}
	if existing.Status == conversion.Approved || existing.Status == conversion.Paid {
		if in.Status == existing.Status && existing.SaleAmount == in.SaleAmount {
			return map[string]any{"id": existing.ID, "status": existing.Status, "idempotent": true, "publisher_commission": existing.PublisherCommission}, nil
		}
		if in.Status == conversion.Cancelled && existing.Status == conversion.Approved {
			return s.reverseApproved(ctx, q, existing)
		}
		return nil, errOrderConflict
	}
	if in.Status == conversion.Approved {
		if publisherID == uuid.Nil && !existing.PublisherID.Valid {
			return nil, errors.New("approved conversion requires a publisher")
		}
		if publisherID == uuid.Nil {
			publisherID = uuid.UUID(existing.PublisherID.Bytes)
		}
		if err := q.LockCampaign(ctx, dbgen.LockCampaignParams{ID: view.ID, TenantID: view.TenantID}); err != nil {
			return nil, err
		}
		if err := s.underCap(ctx, q, view); err != nil {
			return nil, err
		}
		frozen, err := q.FreezeConversion(ctx, dbgen.FreezeConversionParams{
			ID: existing.ID, TenantID: view.TenantID, SaleAmount: in.SaleAmount, AdvertiserPayout: calc.AdvertiserPayout,
			PublisherCommission: calc.PublisherCommission, NetworkRevenue: calc.NetworkRevenue, CommissionSnapshot: snapshot(spec, calc, conversion.Approved),
			PublisherID: pgUUID(publisherID), ClickID: pgUUID(clickID), CustomerGroup: in.CustomerGroup, Metadata: existing.Metadata,
		})
		if err != nil {
			return nil, err
		}
		row := existing
		row.Status = frozen.Status
		row.PublisherCommission = frozen.PublisherCommission
		row.PublisherID = pgUUID(publisherID)
		row.AdvertiserPayout = calc.AdvertiserPayout
		row.NetworkRevenue = calc.NetworkRevenue
		if err := s.postEarning(ctx, q, row, group); err != nil {
			return nil, err
		}
		return map[string]any{"id": existing.ID, "status": frozen.Status, "idempotent": false, "publisher_commission": frozen.PublisherCommission}, nil
	}
	if _, err := q.UpdateOpenConversion(ctx, dbgen.UpdateOpenConversionParams{
		ID: existing.ID, TenantID: view.TenantID, Status: in.Status, SaleAmount: in.SaleAmount,
		AdvertiserPayout: calc.AdvertiserPayout, PublisherCommission: calc.PublisherCommission, NetworkRevenue: calc.NetworkRevenue,
		PublisherID: pgUUID(publisherID), ClickID: pgUUID(clickID), CustomerGroup: in.CustomerGroup, Metadata: existing.Metadata,
	}); err != nil {
		return nil, err
	}
	return map[string]any{"id": existing.ID, "status": in.Status, "idempotent": false, "publisher_commission": calc.PublisherCommission}, nil
}

func (s *Server) underCap(ctx context.Context, q *dbgen.Queries, camp orderView) error {
	if camp.ConversionCap == 0 {
		return nil
	}
	n, err := q.CountApprovedConversions(ctx, dbgen.CountApprovedConversionsParams{TenantID: camp.TenantID, CampaignID: camp.ID})
	if err != nil {
		return err
	}
	if n >= camp.ConversionCap {
		return errCap
	}
	return nil
}

func (s *Server) postEarning(ctx context.Context, q *dbgen.Queries, row dbgen.Conversion, _ string) error {
	if !row.PublisherID.Valid {
		return errors.New("missing publisher")
	}
	pub := uuid.UUID(row.PublisherID.Bytes)
	if _, err := q.InsertLedger(ctx, dbgen.InsertLedgerParams{
		TenantID: row.TenantID, PublisherID: row.PublisherID, ConversionID: pgUUID(row.ID), Kind: ledger.Earning,
		AdvertiserAmount: row.AdvertiserPayout, PublisherAmount: row.PublisherCommission, NetworkAmount: row.NetworkRevenue,
		IdempotencyKey: "earning:" + row.ID.String(),
	}); err != nil {
		if conflict(err) {
			return nil
		}
		return err
	}
	if _, err := q.InsertEarning(ctx, dbgen.InsertEarningParams{
		TenantID: row.TenantID, ConversionID: row.ID, PublisherID: pub, Amount: row.PublisherCommission,
	}); err != nil && !conflict(err) {
		return err
	}
	pubRow, err := q.GetPublisher(ctx, dbgen.GetPublisherParams{ID: pub, TenantID: row.TenantID})
	if err == nil && pubRow.PostbackUrl != "" {
		payload, _ := json.Marshal(map[string]any{
			"url": pubRow.PostbackUrl, "conversion_id": row.ID, "external_order_id": row.ExternalOrderID,
			"status": row.Status, "publisher_commission": row.PublisherCommission,
		})
		_ = q.InsertOutbox(ctx, dbgen.InsertOutboxParams{TenantID: row.TenantID, Kind: "publisher_postback", Payload: string(payload), IdempotencyKey: "publisher-postback:" + row.ID.String()})
	}
	_, _ = q.AddUsage(ctx, dbgen.AddUsageParams{TenantID: row.TenantID, Metric: "conversions", WindowStart: pgTime(usage.Day(time.Now())), Amount: 1})
	return nil
}

func (s *Server) reverseApproved(ctx context.Context, q *dbgen.Queries, row dbgen.Conversion) (map[string]any, error) {
	earn, err := q.GetEarningByConversion(ctx, dbgen.GetEarningByConversionParams{TenantID: row.TenantID, ConversionID: row.ID})
	if err != nil {
		return nil, err
	}
	if earn.Status == "settled" {
		return nil, errOrderConflict
	}
	n, err := q.SetConversionStatus(ctx, dbgen.SetConversionStatusParams{ID: row.ID, TenantID: row.TenantID, Status: conversion.Cancelled, Status_2: conversion.Approved})
	if err != nil || n != 1 {
		return nil, errors.New("could not cancel conversion")
	}
	if _, err := q.MarkEarning(ctx, dbgen.MarkEarningParams{ID: earn.ID, TenantID: row.TenantID, Status: "reversed", Status_2: "payable"}); err != nil {
		return nil, err
	}
	if _, err := q.InsertLedger(ctx, dbgen.InsertLedgerParams{
		TenantID: row.TenantID, PublisherID: row.PublisherID, ConversionID: pgUUID(row.ID), Kind: ledger.Clawback,
		AdvertiserAmount: -row.AdvertiserPayout, PublisherAmount: -row.PublisherCommission, NetworkAmount: -row.NetworkRevenue,
		IdempotencyKey: "clawback:" + row.ID.String(),
	}); err != nil && !conflict(err) {
		return nil, err
	}
	return map[string]any{"id": row.ID, "status": conversion.Cancelled, "idempotent": false}, nil
}

func (s *Server) listConversions(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "conversions", "conversions.read") {
		return
	}
	s.writeConversionList(w, r)
}

func (s *Server) listLeads(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "leads", "leads.read") {
		return
	}
	s.writeConversionList(w, r)
}

func (s *Server) writeConversionList(w http.ResponseWriter, r *http.Request) {
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListConversions(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"id": row.ID, "campaign_id": row.CampaignID, "project_id": row.ProjectID,
			"publisher_id": uuidText(row.PublisherID), "external_order_id": row.ExternalOrderID, "status": row.Status,
			"sale_amount": row.SaleAmount, "advertiser_payout": row.AdvertiserPayout,
			"publisher_commission": row.PublisherCommission, "network_revenue": row.NetworkRevenue,
			"created_at": row.CreatedAt.Time.UTC(),
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) listEarnings(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "finance.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListEarnings(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "conversion_id": row.ConversionID, "publisher_id": row.PublisherID, "amount": row.Amount, "status": row.Status, "created_at": row.CreatedAt.Time.UTC()})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) listLedgerHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "finance.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListLedger(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "kind": row.Kind, "publisher_amount": row.PublisherAmount, "advertiser_amount": row.AdvertiserAmount, "network_amount": row.NetworkAmount, "idempotency_key": row.IdempotencyKey})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) createPayout(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	var body struct {
		PublisherID uuid.UUID `json:"publisher_id"`
		Amount      *int64    `json:"amount"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.PublisherID == uuid.Nil {
		badRequest(w, r, "publisher_id is required")
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if len(key) < 8 || len(key) > 80 {
		badRequest(w, r, "Idempotency-Key is required")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: body.PublisherID, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	tx, err := s.pool.Begin(r.Context())
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtext($1))`, tenantID.String()+":"+key); err != nil {
		writeInternal(w, r, err)
		return
	}
	q := s.q.WithTx(tx)
	if existing, err := q.GetPayoutByKey(r.Context(), dbgen.GetPayoutByKeyParams{TenantID: tenantID, IdempotencyKey: key}); err == nil {
		if body.Amount != nil && *body.Amount != existing.Amount {
			platformhttp.WriteError(w, r, http.StatusConflict, "conflict", "idempotency key was used with a different total")
			_ = tx.Commit(r.Context())
			return
		}
		_ = tx.Commit(r.Context())
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": existing.ID, "amount": existing.Amount, "status": existing.Status, "idempotent": true})
		return
	}
	rows, err := q.LockPayableEarnings(r.Context(), dbgen.LockPayableEarningsParams{TenantID: tenantID, PublisherID: body.PublisherID})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	var sum int64
	for _, row := range rows {
		sum += row.Amount
	}
	if sum <= 0 || len(rows) == 0 {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "nothing_payable", "no payable earnings")
		return
	}
	if body.Amount != nil && *body.Amount != sum {
		platformhttp.WriteError(w, r, http.StatusUnprocessableEntity, "total_mismatch", "server total does not match the requested amount")
		return
	}
	payout, err := q.InsertPayout(r.Context(), dbgen.InsertPayoutParams{
		TenantID: tenantID, PublisherID: body.PublisherID, Status: payment.Processing, Amount: sum, IdempotencyKey: key,
	})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	for _, row := range rows {
		if _, err := q.MarkEarning(r.Context(), dbgen.MarkEarningParams{ID: row.ID, TenantID: tenantID, Status: "settled", Status_2: "payable"}); err != nil {
			writeInternal(w, r, err)
			return
		}
		if err := q.InsertPayoutLine(r.Context(), dbgen.InsertPayoutLineParams{TenantID: tenantID, PayoutID: payout.ID, EarningID: row.ID, Amount: row.Amount}); err != nil {
			writeInternal(w, r, err)
			return
		}
		n, err := q.SetConversionStatus(r.Context(), dbgen.SetConversionStatusParams{ID: row.ConversionID, TenantID: tenantID, Status: conversion.Paid, Status_2: conversion.Approved})
		if err != nil || n != 1 {
			writeInternal(w, r, errors.New("conversion was not approved"))
			return
		}
		if _, err := q.InsertLedger(r.Context(), dbgen.InsertLedgerParams{
			TenantID: tenantID, PublisherID: pgUUID(body.PublisherID), ConversionID: pgUUID(row.ConversionID), PayoutID: pgUUID(payout.ID),
			Kind: ledger.Payout, PublisherAmount: -row.Amount, IdempotencyKey: "payout:" + payout.ID.String() + ":" + row.ID.String(),
		}); err != nil {
			writeInternal(w, r, err)
			return
		}
	}
	if !payment.CanTransition(payment.Processing, payment.Paid) {
		writeInternal(w, r, errors.New("illegal payout transition"))
		return
	}
	n, err := q.SetPayoutStatus(r.Context(), dbgen.SetPayoutStatusParams{
		ID: payout.ID, TenantID: tenantID, Status: payment.Paid, Status_2: payment.Processing,
	})
	if err != nil || n != 1 {
		writeInternal(w, r, errors.New("could not mark payout paid"))
		return
	}
	payout.Status = payment.Paid
	actor, _ := platformhttp.UserID(r.Context())
	_ = q.InsertTenantAudit(r.Context(), dbgen.InsertTenantAuditParams{
		TenantID: tenantID, ActorUserID: pgUUID(actor), Action: "payout.create", Target: payout.ID.String(), Metadata: "{}", RequestID: platformhttp.RequestID(r.Context()),
	})
	if err := tx.Commit(r.Context()); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": payout.ID, "amount": payout.Amount, "status": payout.Status, "idempotent": false})
}

func (s *Server) listPayouts(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "payments", "payments.manage") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListPayouts(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "publisher_id": row.PublisherID, "amount": row.Amount, "status": row.Status})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) createAdjustment(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "finance.manage") {
		return
	}
	var body struct {
		PublisherID uuid.UUID `json:"publisher_id"`
		Amount      int64     `json:"amount"`
		Reason      string    `json:"reason"`
		Key         string    `json:"idempotency_key"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || body.PublisherID == uuid.Nil || strings.TrimSpace(body.Reason) == "" || len(body.Key) < 8 {
		badRequest(w, r, "publisher_id, amount, reason, and idempotency_key are required")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: body.PublisherID, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	row, err := s.q.InsertLedger(r.Context(), dbgen.InsertLedgerParams{
		TenantID: tenantID, PublisherID: pgUUID(body.PublisherID), Kind: ledger.Adjustment,
		PublisherAmount: body.Amount, IdempotencyKey: "adjustment:" + body.Key,
	})
	if conflict(err) {
		platformhttp.WriteData(w, http.StatusOK, map[string]any{"idempotent": true})
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusCreated, map[string]any{"id": row.ID, "publisher_amount": row.PublisherAmount})
}

func (s *Server) reportSummary(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "reports", "reports.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ConversionSummary(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"status": row.Status, "count": row.Count, "sale_amount": row.SaleAmount, "advertiser_payout": row.AdvertiserPayout, "publisher_commission": row.PublisherCommission, "network_revenue": row.NetworkRevenue})
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"conversions": out})
}

func (s *Server) listPostbacks(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "postback", "postback.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListPostbackEvents(r.Context(), dbgen.ListPostbackEventsParams{TenantID: tenantID, CampaignID: id})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "result": row.Result, "error": row.Error})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) putIntegration(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "projects", "projects.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Fields map[string]string `json:"fields"`
		Status map[string]string `json:"status"`
	}
	if err := platformhttp.Decode(r, &body); err != nil {
		badRequest(w, r, "invalid json")
		return
	}
	if body.Fields == nil {
		body.Fields = map[string]string{}
	}
	if body.Status == nil {
		body.Status = map[string]string{}
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetProject(r.Context(), dbgen.GetProjectParams{ID: id, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "project not found")
		return
	}
	fields, _ := json.Marshal(body.Fields)
	status, _ := json.Marshal(body.Status)
	if err := s.q.UpsertIntegration(r.Context(), dbgen.UpsertIntegrationParams{ProjectID: id, TenantID: tenantID, Adapter: "generic", FieldMap: string(fields), StatusMap: string(status)}); err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"project_id": id})
}

func (s *Server) moduleOn(ctx context.Context, tenantID uuid.UUID, module string) (bool, error) {
	lic, err := s.q.GetCurrentLicense(ctx, tenantID)
	if err != nil {
		return false, err
	}
	mods, err := s.q.ListPlanModules(ctx, lic.PlanID)
	if err != nil {
		return false, err
	}
	overrides, err := s.q.ListLicenseOverrides(ctx, lic.ID)
	if err != nil {
		return false, err
	}
	deps, err := s.q.ListModuleDeps(ctx)
	if err != nil {
		return false, err
	}
	ov := map[string]bool{}
	for _, o := range overrides {
		ov[o.ModuleKey] = o.Enabled
	}
	dep := map[string][]string{}
	for _, d := range deps {
		dep[d.ModuleKey] = append(dep[d.ModuleKey], d.DependsOn)
	}
	var exp *time.Time
	if lic.ExpiresAt.Valid {
		t := lic.ExpiresAt.Time
		exp = &t
	}
	res := licensing.Evaluate(licensing.Input{
		Status: lic.Status, StartsAt: lic.StartsAt.Time, ExpiresAt: exp,
		PlanModules: mods, Overrides: ov, Dependencies: dep,
	}, time.Now())
	return res.Allows(module), nil
}

func (s *Server) listClicks(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "clicks", "clicks.read") {
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	rows, err := s.q.ListClicks(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{
			"id": row.ID, "click_id": row.PublicID, "campaign_id": row.CampaignID,
			"publisher_id": row.PublisherID, "destination": row.Destination, "occurred_at": row.OccurredAt.Time.UTC(),
		})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func (s *Server) setTrackingLinkStatus(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "tracking", "tracking.manage") {
		return
	}
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err := platformhttp.Decode(r, &body); err != nil || (body.Status != "active" && body.Status != "inactive") {
		badRequest(w, r, "status must be active or inactive")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	row, err := s.q.SetTrackingLinkStatus(r.Context(), dbgen.SetTrackingLinkStatusParams{ID: id, TenantID: tenantID, Status: body.Status})
	if isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "tracking link not found")
		return
	}
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"id": row.ID, "code": row.Code, "status": row.Status})
}

func (s *Server) publisherBalance(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "finance", "finance.read") {
		return
	}
	id, err := uuid.Parse(r.URL.Query().Get("publisher_id"))
	if err != nil {
		badRequest(w, r, "publisher_id is required")
		return
	}
	tenantID, _ := platformhttp.TenantID(r.Context())
	if _, err := s.q.GetPublisher(r.Context(), dbgen.GetPublisherParams{ID: id, TenantID: tenantID}); isNotFound(err) {
		platformhttp.WriteError(w, r, http.StatusNotFound, "not_found", "publisher not found")
		return
	}
	bal, err := s.q.PublisherBalance(r.Context(), dbgen.PublisherBalanceParams{TenantID: tenantID, PublisherID: pgUUID(id)})
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	platformhttp.WriteData(w, http.StatusOK, map[string]any{"publisher_id": id, "balance": bal})
}

func (s *Server) openConversions(w http.ResponseWriter, r *http.Request) {
	tenantID, ok := s.consumeAPI(w, r, "conversions.read", "conversions")
	if !ok {
		return
	}
	rows, err := s.q.ListConversions(r.Context(), tenantID)
	if err != nil {
		writeInternal(w, r, err)
		return
	}
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, map[string]any{"id": row.ID, "status": row.Status, "external_order_id": row.ExternalOrderID, "publisher_commission": row.PublisherCommission})
	}
	platformhttp.WriteData(w, http.StatusOK, out)
}

func snapshot(spec commission.Spec, calc commission.Result, status string) string {
	if status != conversion.Approved {
		return ""
	}
	raw, _ := json.Marshal(map[string]any{"spec": spec, "result": calc})
	return string(raw)
}

func approvedAt(status string) pgtype.Timestamptz {
	if status != conversion.Approved {
		return pgtype.Timestamptz{}
	}
	return pgTime(time.Now())
}

func sameMoney(row dbgen.Conversion, in integration.Normalized, calc commission.Result) bool {
	payout := calc.AdvertiserPayout
	if in.AdvertiserPayout != nil {
		payout = *in.AdvertiserPayout
	}
	return row.SaleAmount == in.SaleAmount && row.AdvertiserPayout == payout && row.PublisherCommission == calc.PublisherCommission
}

func expandURL(dest string, values map[string]string) string {
	for k, v := range values {
		dest = strings.ReplaceAll(dest, "{"+k+"}", url.QueryEscape(v))
	}
	return dest
}

func newCode() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func readPayload(r *http.Request) (map[string]string, string, error) {
	out := map[string]string{}
	for k, v := range r.URL.Query() {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, "", err
	}
	raw := string(body)
	if len(body) == 0 {
		return out, r.URL.RawQuery, nil
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil, raw, err
	}
	for k, v := range obj {
		switch n := v.(type) {
		case string:
			out[k] = n
		case json.Number:
			out[k] = n.String()
		case bool:
			out[k] = strconv.FormatBool(n)
		default:
			b, _ := json.Marshal(n)
			out[k] = string(b)
		}
	}
	return out, raw, nil
}

var (
	errOrderConflict = errors.New("financial conflict")
	errCap           = errors.New("cap")
)
