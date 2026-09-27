# Adapters

External advertisers do not share field names or status words. Mapping stays in `backend/internal/integration`. Conversion code consumes only the normalized struct.

Default internal names:

| Internal | Also accepted by default |
|---|---|
| `external_order_id` | `transaction_id`, `order_id` |
| `status` | |
| `sale_amount` | `amount` |
| `click_id` | |
| `publisher_id` | |
| `customer_group` | |
| `advertiser_payout` | optional override of the calculated advertiser side |

Default status map:

| External | Internal |
|---|---|
| pending | pending |
| approved, success | approved |
| rejected, failed | rejected |
| hold | hold |
| cancelled | cancelled |

A project may replace field names and add status aliases:

`PUT /api/v1/projects/{id}/integration`

```json
{
  "fields": {"external_order_id": "transaction_id", "sale_amount": "amount"},
  "status": {"SUCCESS": "approved"}
}
```

The stored maps are merged onto the defaults. Unknown statuses and non-integer money return 400 and still leave an audit row.

An explicit `advertiser_payout` on the payload replaces the calculated advertiser side for that order. Publisher commission still comes from the commission engine. Network revenue is recomputed as advertiser payout minus publisher commission.
