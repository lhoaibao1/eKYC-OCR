# Affiliate engine

Status: PLANNED.

The intended flow is advertiser → project → campaign → publisher → tracking link → click → conversion → postback → normalize → idempotency on campaign plus external order id → commission → ledger → payment → report.

Packages exist for each of those domains. No tables, adapters, or formulas are implemented. Partner-specific routes from the legacy hub will not be copied. External systems will use adapters.
