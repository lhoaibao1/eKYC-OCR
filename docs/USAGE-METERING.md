# Usage metering

`usage_counters` is the source of truth. The key is tenant, metric, and UTC window start.

Windows:

- minute, for `api_rate:{client_id}`
- UTC day, for `api_requests` and `api_quota:{client_id}`

The control plane reads them with `GET /api/v1/control/usage?tenant_id&from&to`. `from` is inclusive. A date-only `to` is exclusive at the next UTC midnight. Redis is not used. A race of a few counts is possible without a row lock beyond the single upsert. The upsert itself is atomic per counter.
