# Billing roadmap

**No payment gateway. No invoice math.**

Already stored, and already used for entitlements:

- Plan, plan modules, plan quotas
- License and per-license module overrides
- Subscription row written when a license is issued
- Usage counters (UTC day for API requests, clicks, conversions; UTC minute for per-license rate)

Not implemented, because the amounts are a business decision:

- Invoice line items, tax, currency rounding beyond the existing integer minor units
- Who is billed (tenant vs advertiser vs publisher)
- Dunning, proration, credits, refunds
- Any payment provider

The control billing screen stays empty on purpose. Do not invent prices or tax rates in a later patch without an approved rule.

Usage percent in the control UI is display math: `current / plan limit` when the limit is a positive integer. It is not an invoice.
