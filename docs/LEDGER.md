# Ledger

Ledger rows are append-only. The table has no update path in the API. Corrections are new rows.

| Kind | When |
|---|---|
| `earning` | Conversion becomes approved. Idempotency key `earning:{conversion_id}`. |
| `clawback` | Approved conversion is cancelled before the earning is settled. Key `clawback:{conversion_id}`. |
| `adjustment` | Operator posts a signed publisher amount with a reason. Key `adjustment:{client key}`. |
| `payout` | Each settled earning gets a negative publisher line. Key `payout:{payout_id}:{earning_id}`. |

Each line stores `advertiser_amount`, `publisher_amount`, and `network_amount` separately.

## Earnings

An earning is the payable view of one conversion.

| Status | Meaning |
|---|---|
| `payable` | Created on approval |
| `settled` | Locked into a payout |
| `reversed` | Clawed back before settlement |

One earning per conversion (`earnings.conversion_id` is unique). A second approval replay hits the ledger idempotency key and does not insert another earning.

Hold, pending, and rejected conversions do not create earnings.

Publisher balance for display is the sum of that publisher's ledger lines. Payout itself settles payable earnings, not a client-supplied balance.
