-- name: CreateAdvertiser :one
INSERT INTO advertisers (tenant_id, name, status, integration_status, connection)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, tenant_id, name, status, integration_status, connection, created_at, updated_at;

-- name: UpdateAdvertiser :one
UPDATE advertisers
SET name = $3, status = $4, integration_status = $5, connection = $6, updated_at = now()
WHERE id = $1 AND tenant_id = $2
RETURNING id, tenant_id, name, status, integration_status, connection, created_at, updated_at;

-- name: GetAdvertiser :one
SELECT id, tenant_id, name, status, integration_status, connection, created_at, updated_at
FROM advertisers WHERE id = $1 AND tenant_id = $2;

-- name: ListAdvertisers :many
SELECT id, tenant_id, name, status, integration_status, connection, created_at, updated_at
FROM advertisers WHERE tenant_id = $1 ORDER BY created_at DESC;

-- name: CreateProject :one
INSERT INTO projects (tenant_id, advertiser_id, name, status)
VALUES ($1, $2, $3, $4)
RETURNING id, tenant_id, advertiser_id, name, status, created_at, updated_at;

-- name: UpdateProject :one
UPDATE projects SET name = $3, status = $4, updated_at = now()
WHERE id = $1 AND tenant_id = $2
RETURNING id, tenant_id, advertiser_id, name, status, created_at, updated_at;

-- name: GetProject :one
SELECT id, tenant_id, advertiser_id, name, status, created_at, updated_at
FROM projects WHERE id = $1 AND tenant_id = $2;

-- name: ListProjects :many
SELECT id, tenant_id, advertiser_id, name, status, created_at, updated_at
FROM projects WHERE tenant_id = $1 ORDER BY created_at DESC;

-- name: CreateCampaign :one
INSERT INTO campaigns (
    tenant_id, project_id, name, slug, status, destination_url, postback_token_hash,
    eligibility, commission, starts_at, ends_at, conversion_cap
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING id, tenant_id, project_id, name, slug, status, destination_url, attribution, eligibility, commission, starts_at, ends_at, conversion_cap, created_at, updated_at;

-- name: UpdateCampaign :one
UPDATE campaigns
SET name = $3, status = $4, destination_url = $5, eligibility = $6, commission = $7,
    starts_at = $8, ends_at = $9, conversion_cap = $10, updated_at = now()
WHERE id = $1 AND tenant_id = $2
RETURNING id, tenant_id, project_id, name, slug, status, destination_url, attribution, eligibility, commission, starts_at, ends_at, conversion_cap, created_at, updated_at;

-- name: GetCampaign :one
SELECT id, tenant_id, project_id, name, slug, status, destination_url, attribution, eligibility, commission, starts_at, ends_at, conversion_cap, created_at, updated_at
FROM campaigns WHERE id = $1 AND tenant_id = $2;

-- name: GetCampaignByTokenHash :one
SELECT id, tenant_id, project_id, name, slug, status, destination_url, attribution, eligibility, commission, starts_at, ends_at, conversion_cap, created_at, updated_at
FROM campaigns WHERE postback_token_hash = $1;

-- name: RotateCampaignToken :exec
UPDATE campaigns SET postback_token_hash = $3, updated_at = now()
WHERE id = $1 AND tenant_id = $2;

-- name: ListCampaigns :many
SELECT id, tenant_id, project_id, name, slug, status, destination_url, attribution, eligibility, commission, starts_at, ends_at, conversion_cap, created_at, updated_at
FROM campaigns WHERE tenant_id = $1 ORDER BY created_at DESC;

-- name: CountApprovedConversions :one
SELECT count(*)::bigint AS count FROM conversions
WHERE tenant_id = $1 AND campaign_id = $2 AND status IN ('approved', 'paid');

-- name: CreatePublisher :one
INSERT INTO publishers (tenant_id, name, email, status, group_code, postback_url)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, tenant_id, name, email, status, group_code, postback_url, created_at, updated_at;

-- name: UpdatePublisher :one
UPDATE publishers
SET name = $3, status = $4, group_code = $5, postback_url = $6, updated_at = now()
WHERE id = $1 AND tenant_id = $2
RETURNING id, tenant_id, name, email, status, group_code, postback_url, created_at, updated_at;

-- name: GetPublisher :one
SELECT id, tenant_id, name, email, status, group_code, postback_url, created_at, updated_at
FROM publishers WHERE id = $1 AND tenant_id = $2;

-- name: ListPublishers :many
SELECT id, tenant_id, name, email, status, group_code, postback_url, created_at, updated_at
FROM publishers WHERE tenant_id = $1 ORDER BY created_at DESC;

-- name: UpsertMembership :one
INSERT INTO campaign_memberships (tenant_id, campaign_id, publisher_id, status)
VALUES ($1, $2, $3, $4)
ON CONFLICT (campaign_id, publisher_id) DO UPDATE
SET status = EXCLUDED.status, updated_at = now()
RETURNING id, tenant_id, campaign_id, publisher_id, status, created_at, updated_at;

-- name: GetMembershipPair :one
SELECT id, tenant_id, campaign_id, publisher_id, status, created_at, updated_at
FROM campaign_memberships
WHERE tenant_id = $1 AND campaign_id = $2 AND publisher_id = $3;

-- name: ListMemberships :many
SELECT id, tenant_id, campaign_id, publisher_id, status, created_at, updated_at
FROM campaign_memberships WHERE tenant_id = $1 AND campaign_id = $2 ORDER BY created_at DESC;

-- name: CreateTrackingLink :one
INSERT INTO tracking_links (
    tenant_id, project_id, campaign_id, publisher_id, code, destination_url,
    sub1, sub2, sub3, sub4, sub5, utm_source, utm_medium, utm_campaign, utm_content, utm_term, status
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
RETURNING id, tenant_id, project_id, campaign_id, publisher_id, code, destination_url, status, created_at;

-- name: GetTrackingLinkByCode :one
SELECT id, tenant_id, project_id, campaign_id, publisher_id, code, destination_url,
       sub1, sub2, sub3, sub4, sub5, utm_source, utm_medium, utm_campaign, utm_content, utm_term, status, created_at
FROM tracking_links WHERE code = $1;

-- name: ListTrackingLinks :many
SELECT id, tenant_id, project_id, campaign_id, publisher_id, code, destination_url, status, created_at
FROM tracking_links WHERE tenant_id = $1 ORDER BY created_at DESC;

-- name: InsertClick :one
INSERT INTO clicks (
    public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id,
    ip, user_agent, referer, destination, sub1, sub2, sub3, sub4, sub5,
    utm_source, utm_medium, utm_campaign, utm_content, utm_term, raw_query
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
RETURNING id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, occurred_at, destination;

-- name: GetClickByPublicID :one
SELECT id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, occurred_at, destination
FROM clicks WHERE public_id = $1;

-- name: InsertPostbackEvent :one
INSERT INTO postback_events (tenant_id, campaign_id, raw_body, normalized, result, error)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, tenant_id, campaign_id, raw_body, normalized, result, error, created_at;

-- name: ListPostbackEvents :many
SELECT id, tenant_id, campaign_id, raw_body, normalized, result, error, created_at
FROM postback_events WHERE tenant_id = $1 AND campaign_id = $2 ORDER BY created_at DESC LIMIT 50;

-- name: GetConversionByOrder :one
SELECT id, tenant_id, campaign_id, project_id, publisher_id, click_id, external_order_id, status,
       sale_amount, advertiser_payout, publisher_commission, network_revenue, commission_snapshot,
       customer_group, metadata, approved_at, created_at, updated_at
FROM conversions WHERE tenant_id = $1 AND campaign_id = $2 AND external_order_id = $3;

-- name: GetConversion :one
SELECT id, tenant_id, campaign_id, project_id, publisher_id, click_id, external_order_id, status,
       sale_amount, advertiser_payout, publisher_commission, network_revenue, commission_snapshot,
       customer_group, metadata, approved_at, created_at, updated_at
FROM conversions WHERE id = $1 AND tenant_id = $2;

-- name: InsertConversion :one
INSERT INTO conversions (
    tenant_id, campaign_id, project_id, publisher_id, click_id, external_order_id, status,
    sale_amount, advertiser_payout, publisher_commission, network_revenue, commission_snapshot,
    customer_group, metadata, approved_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
RETURNING id, tenant_id, campaign_id, project_id, publisher_id, click_id, external_order_id, status,
          sale_amount, advertiser_payout, publisher_commission, network_revenue, commission_snapshot,
          customer_group, metadata, approved_at, created_at, updated_at;

-- name: UpdateOpenConversion :one
UPDATE conversions
SET status = $3, sale_amount = $4, advertiser_payout = $5, publisher_commission = $6, network_revenue = $7,
    publisher_id = $8, click_id = $9, customer_group = $10, metadata = $11, updated_at = now()
WHERE id = $1 AND tenant_id = $2 AND status IN ('pending', 'hold')
RETURNING id, status, sale_amount, advertiser_payout, publisher_commission, network_revenue;

-- name: FreezeConversion :one
UPDATE conversions
SET status = 'approved', sale_amount = $3, advertiser_payout = $4, publisher_commission = $5, network_revenue = $6,
    commission_snapshot = $7, publisher_id = $8, click_id = $9, customer_group = $10, metadata = $11,
    approved_at = now(), updated_at = now()
WHERE id = $1 AND tenant_id = $2 AND status IN ('pending', 'hold')
RETURNING id, status, publisher_commission, approved_at;

-- name: SetConversionStatus :execrows
UPDATE conversions SET status = $3, updated_at = now(),
    advertiser_payout = CASE WHEN $3 IN ('rejected', 'cancelled') THEN 0 ELSE advertiser_payout END,
    publisher_commission = CASE WHEN $3 IN ('rejected', 'cancelled') THEN 0 ELSE publisher_commission END,
    network_revenue = CASE WHEN $3 IN ('rejected', 'cancelled') THEN 0 ELSE network_revenue END
WHERE id = $1 AND tenant_id = $2 AND status = $4;

-- name: ListConversions :many
SELECT id, tenant_id, campaign_id, project_id, publisher_id, external_order_id, status,
       sale_amount, advertiser_payout, publisher_commission, network_revenue, customer_group, created_at
FROM conversions WHERE tenant_id = $1 ORDER BY created_at DESC, id DESC;

-- name: InsertLedger :one
INSERT INTO ledger_entries (
    tenant_id, publisher_id, conversion_id, payout_id, kind,
    advertiser_amount, publisher_amount, network_amount, idempotency_key
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, tenant_id, kind, publisher_amount, idempotency_key, created_at;

-- name: ListLedger :many
SELECT id, tenant_id, publisher_id, conversion_id, payout_id, kind, advertiser_amount, publisher_amount, network_amount, idempotency_key, created_at
FROM ledger_entries WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 20000;

-- name: InsertEarning :one
INSERT INTO earnings (tenant_id, conversion_id, publisher_id, amount, status)
VALUES ($1, $2, $3, $4, 'payable')
RETURNING id, tenant_id, conversion_id, publisher_id, amount, status, created_at;

-- name: GetEarningByConversion :one
SELECT id, tenant_id, conversion_id, publisher_id, amount, status, created_at
FROM earnings WHERE tenant_id = $1 AND conversion_id = $2;

-- name: LockPayableEarnings :many
SELECT id, tenant_id, conversion_id, publisher_id, amount, status, created_at
FROM earnings
WHERE tenant_id = $1 AND publisher_id = $2 AND status = 'payable'
ORDER BY created_at
FOR UPDATE;

-- name: MarkEarning :execrows
UPDATE earnings SET status = $3 WHERE id = $1 AND tenant_id = $2 AND status = $4;

-- name: ListEarnings :many
SELECT id, tenant_id, conversion_id, publisher_id, amount, status, created_at
FROM earnings WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 20000;

-- name: InsertPayout :one
INSERT INTO payouts (tenant_id, publisher_id, status, amount, idempotency_key)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, tenant_id, publisher_id, status, amount, idempotency_key, created_at;

-- name: GetPayoutByKey :one
SELECT id, tenant_id, publisher_id, status, amount, idempotency_key, created_at
FROM payouts WHERE tenant_id = $1 AND idempotency_key = $2;

-- name: ListPayouts :many
SELECT id, tenant_id, publisher_id, status, amount, idempotency_key, created_at
FROM payouts WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 20000;

-- name: InsertPayoutLine :exec
INSERT INTO payout_lines (tenant_id, payout_id, earning_id, amount)
VALUES ($1, $2, $3, $4);

-- name: InsertOutbox :exec
INSERT INTO outbox (tenant_id, kind, payload, idempotency_key, status)
VALUES ($1, $2, $3, $4, 'pending')
ON CONFLICT (tenant_id, idempotency_key) DO NOTHING;

-- name: ClaimOutbox :many
UPDATE outbox SET status = 'processing', attempts = attempts + 1
WHERE id IN (
    SELECT id FROM outbox
    WHERE status = 'pending' AND next_attempt_at <= now()
    ORDER BY next_attempt_at
    LIMIT $1
    FOR UPDATE SKIP LOCKED
)
RETURNING id, tenant_id, kind, payload, idempotency_key, status, attempts, next_attempt_at, last_error;

-- name: FinishOutbox :exec
UPDATE outbox
SET status = $2, next_attempt_at = $3, last_error = $4
WHERE id = $1;

-- name: UpsertIntegration :exec
INSERT INTO integration_profiles (project_id, tenant_id, adapter, field_map, status_map)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (project_id) DO UPDATE
SET adapter = EXCLUDED.adapter, field_map = EXCLUDED.field_map, status_map = EXCLUDED.status_map;

-- name: GetIntegration :one
SELECT project_id, tenant_id, adapter, field_map, status_map
FROM integration_profiles WHERE project_id = $1 AND tenant_id = $2;

-- name: ConversionSummary :many
SELECT status, count(*)::bigint AS count, coalesce(sum(sale_amount), 0)::bigint AS sale_amount,
       coalesce(sum(advertiser_payout), 0)::bigint AS advertiser_payout,
       coalesce(sum(publisher_commission), 0)::bigint AS publisher_commission,
       coalesce(sum(network_revenue), 0)::bigint AS network_revenue
FROM conversions WHERE tenant_id = $1 GROUP BY status ORDER BY status;

-- name: PublisherBalance :one
SELECT coalesce(sum(publisher_amount), 0)::bigint AS balance
FROM ledger_entries WHERE tenant_id = $1 AND publisher_id = $2;

-- name: ListClicks :many
SELECT id, public_id, tenant_id, tracking_link_id, publisher_id, campaign_id, project_id, occurred_at, destination
FROM clicks WHERE tenant_id = $1 ORDER BY occurred_at DESC LIMIT 20000;

-- name: SetTrackingLinkStatus :one
UPDATE tracking_links SET status = $3
WHERE id = $1 AND tenant_id = $2
RETURNING id, code, status;

-- name: LockCampaign :exec
SELECT id FROM campaigns WHERE id = $1 AND tenant_id = $2 FOR UPDATE;

-- name: SetPayoutStatus :execrows
UPDATE payouts SET status = $3
WHERE id = $1 AND tenant_id = $2 AND status = $4;

