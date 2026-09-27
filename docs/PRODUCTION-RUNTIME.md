# Staging runtime

This is **not production**. `APP_ENV=staging`. The UI shows **STAGING** whenever the environment is not `production`. The database is `3rdvn_affiliate_saas_dev` with synthetic DEVELOPMENT fixtures. Do not treat those rows as customer data.

## Processes

| Process | Bind | Public |
|---|---|---|
| Go API `bin/api` | 127.0.0.1:3410 | No. The binary refuses a non-loopback address. |
| Nuxt production `frontend/.output` | 127.0.0.1:3420 | No. Dev preview 3412 is not used for this runtime. |
| Worker `bin/worker` | 127.0.0.1:3411 health only | No. The binary refuses a non-loopback address. |

The browser talks to the Nuxt origin. Nitro proxies `/api/**` to `127.0.0.1:3410`, so the UI does not embed loopback API URLs.

systemd unit files exist under `deploy/systemd/` and are **not installed**. This host has no systemd. Legacy PM2 is not used. Nothing listens on port 3160 for this product.

## Environment

Runtime configuration is the gitignored `.env` (also covered by `.gitignore` `.env.*`). Secrets are not committed. Bootstrap email and password are empty, so migrate does not create a new owner.

Cookie `saas_session` is HttpOnly and SameSite=Lax. `Secure` is set only when `APP_ENV=production`. Staging stays on HTTP loopback, so `Secure` is off. Do not flip `APP_ENV` to `production` just to set `Secure` while the data is synthetic. When TLS exists, add an explicit cookie flag rather than relabeling staging as production.

## Security headers

API middleware and the Nuxt document set:

- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: DENY`
- `Referrer-Policy: strict-origin-when-cross-origin`
- `Permissions-Policy: camera=(), microphone=(), geolocation=()`

HSTS is not set. There is no CORS middleware and no wildcard origin. Internal errors return `internal error` without a stack trace.

## Worker

Separate process. Outbox delivery uses a per-job timeout, linear backoff, a max attempt count, and the tenant id on the job context. There is no API timer inside the HTTP server. Shutdown cancels the scheduler and then stops the health listener.

## What is blocked

nginx, TLS, and the public hostname. See [DOMAIN-MAPPING.md](DOMAIN-MAPPING.md).
