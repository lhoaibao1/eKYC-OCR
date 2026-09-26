# Finance ledger

Status: PLANNED.

Rules already fixed, not coded:

- Money is an integer. For VND, 1 means 1 đồng. No floats.
- One commission function. A fixed amount is never a percent.
- Advertiser payout, publisher commission, and network margin stay separate.
- Approval freezes the split and appends an earning.
- Hold and pending do not pay.
- Reversal appends a clawback. It does not edit history.
- A payment is a transaction: lock unsettled rows, reject a client total that differs, pay each conversion at most once, write lines.

`approved_waiting_disbursement` in the legacy product was visible and not payable. The new status name is not chosen yet. Do not collapse it into approved.
