# Conversions

A conversion belongs to a tenant, campaign, and project. Publisher and click are set when attribution exists.

Identity for replay is `(tenant_id, campaign_id, external_order_id)`. The unique index is the idempotency rule. The same external order cannot create a second earning.

## Status

| Status | Meaning |
|---|---|
| `pending` | Accepted, not payable |
| `hold` | Accepted, not payable |
| `approved` | Commission snapshot frozen, earning posted |
| `rejected` | Closed, no earning |
| `cancelled` | Approved conversion reversed before payout |
| `paid` | Included in a payout |

## Transitions

| From | To |
|---|---|
| pending | approved, rejected, hold, cancelled |
| hold | approved, rejected, cancelled, pending |
| approved | paid, cancelled |
| rejected, cancelled, paid | no further transition |

Same-status delivery is allowed. For `approved` and `paid`, a repeat with the same sale amount returns the stored row and does not recalculate commission. A different sale amount on a frozen row is a conflict. Changing the campaign rule later does not rewrite the stored publisher commission.

Open rows (`pending`, `hold`) may update amount, publisher, click, and status.

Approval requires an approved publisher. Campaigns with eligibility `approval` also require an approved membership. A conversion cap, when set above zero, counts approved and paid rows and is checked inside a campaign row lock.

Cancellation of an approved, not-yet-settled earning appends a clawback. A settled earning cannot be cancelled through postback.
