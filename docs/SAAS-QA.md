# Staging QA

Public `https://app.3rdvn.io.vn` was **not** tested. DNS and TLS are blocked. Checks below are against the loopback production build on 127.0.0.1:3420, with the API behind the same origin.

Synthetic DEVELOPMENT tenants remain in the database. The shell shows STAGING. Tenants whose name contains DEVELOPMENT also show a DEVELOPMENT fixtures badge. Dashboard amounts come from the API (minor units), not from placeholder copy.

## Automated

| Gate | Result |
|---|---|
| `go test ./...` | PASS. Integration covers meta, nosniff, domain pending to verified, API license secret once, rotate, suspend to `tenant_suspended`, and control usage. |
| `go vet ./...` | PASS |
| Frontend typecheck | PASS. The known vue-router volar subpath warning is still printed and is not a type error. |
| Frontend production build | PASS |

## Browser, loopback production UI

| Check | Result |
|---|---|
| Login, control routes, STAGING badge, sign out | PASS |
| Tenant dashboard, reports, settings, notifications, campaigns, conversions, finance | PASS |
| No password and no loopback URL in the page text | PASS |
| API license list has no secret field | PASS |
| Deeplink disabled on the license | 403 `license_blocked`, nav shows a lock. Re-issued without the override and the probe returned 200. |
| Two DEVELOPMENT tenants | Advertiser ids do not overlap. |
| Widths 1440, 1920, 390, 430 | No horizontal overflow |
| Mobile drawer | PASS |
| Health, readiness, worker health | 200. Worker health is loopback only. |
| Unknown login and unknown postback | No stack trace |

## Not claimed

- Public hostname, HTTPS, nginx
- File export (the API has none)
- Advertiser filter on reports (conversion rows have `project_id`, not `advertiser_id`)
- A separate leads counter (the leads screen is the conversion list behind the leads module)
- Email delivery
- Payment invoices
