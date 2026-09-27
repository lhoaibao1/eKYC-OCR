# Payout

`POST /api/v1/payouts` settles a publisher inside one database transaction. It does not call a bank.

## Rules

- `Idempotency-Key` is required (8 to 80 characters).
- The handler takes an advisory transaction lock on `tenant + key` before reading payable rows.
- Payable earnings for that tenant and publisher are locked with `SELECT … FOR UPDATE`.
- The total is the sum of those rows. If the body includes `amount` and it differs, the response is 422 and nothing is marked settled.
- A missing or omitted amount is fine. The server sum is what gets stored.
- Each earning id can appear on only one payout line.
- The conversion moves `approved` → `paid`.
- A negative payout ledger line is appended per earning.

Repeating the same idempotency key returns the original payout and does not pay again. Two concurrent requests with different keys cannot both settle the same earnings because of the row lock. Two concurrent requests with the same key serialize on the advisory lock; the second sees the committed payout.

## Status

The payout row is inserted as `processing` and, in the same transaction, moved to `paid`. If the transaction rolls back, no payout remains.

| From | To |
|---|---|
| draft | processing, cancelled |
| processing | paid, failed, cancelled |

`draft`, `failed`, and `cancelled` are reserved for a later external rail. This phase only persists a completed internal settlement, so callers observe `paid`.

There is no double payment of an earning: settlement requires the earning to still be `payable`, and `payout_lines.earning_id` is unique.
