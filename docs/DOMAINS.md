# Domains

States stored on `domains.status`:

| State | Meaning |
|---|---|
| `pending` | Insert always starts here. DNS has not been confirmed. |
| `verified` | An operator recorded that the customer record was checked. The product does not query DNS to decide this. |
| `active` | Hostname may supply login branding when the request Host matches. |
| `disabled` | Kept, not used for branding. |

Kind is `subdomain` or `custom`. Hostname must be a bare DNS name. Duplicates conflict.

The product does not create, update, or delete DNS records. The domains screen tells the operator that no target address is published while `app.3rdvn.io.vn` is DNS-blocked. Do not tell a customer to point a hostname at 180.93.32.170 until that address is actually serving this staging stack.

`0004_surface.sql` widens the original check constraint so `verified` is allowed. Apply it with `backend/cmd/migrate` only. The API does not auto-migrate.
