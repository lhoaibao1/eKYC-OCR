# Commission

`backend/internal/commission` is the only money formula. Campaign JSON is parsed into a spec with two sides: advertiser and publisher.

Amounts are `int64` minor units. Rates are basis points (`rate_bps`), where 10000 is 100 percent. That is integer percentage math: `sale_amount * rate_bps / 10000`, which is `sale_amount * percentage / 100` without floats.

## Models

| Model | Rule |
|---|---|
| `fixed` | The side amount is `fixed_minor`, or `fixed_groups[publisher_group]` when that group is set. The sale amount is not multiplied. A stored `rate_bps` on a fixed side is ignored. |
| `percent` | `sale * rate_bps / 10000`. `groups[publisher_group]` replaces the base rate when present. |
| `tier` | The highest `min_sale` that the sale still meets selects `rate_bps`. A publisher group rate replaces that bps when present. |

`min_sale` and `customer_groups` are conditions. If the sale is below the minimum, or the customer group is not listed, that side is zero. A fixed fee is still a fee, not a percentage, but the condition can withhold it.

Zero sale:

- percent and tier return 0
- fixed still returns the fixed fee, unless a condition withholds it

Network revenue is advertiser payout minus publisher commission. It may be negative when the publisher side is larger. It is not silently clamped.

## Snapshot

On the transition into `approved`, the spec and the result are stored on `conversions.commission_snapshot`, and the three amounts are stored on the row. Replay of that order returns those amounts. Editing the campaign spec does not update old rows. Historical earnings are not recalculated from the current rule.
