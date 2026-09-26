# API license

An API license belongs to one tenant. Fields: client id, HMAC-SHA256 secret hash, scopes, modules, per-minute rate limit, daily quota, expiry, status, IP allowlist. The raw secret is returned once at creation and is not stored.

Authorization order for `/api/v1/open/ping`:

1. credential
2. active and unexpired
3. IP allowlist (empty means any IP)
4. scope `api.ping` and module `api` on the credential
5. tenant license allows module `api`
6. rate window, then plan quota `api_requests` if configured, then the credential daily quota

Failed authentication does not increment counters. A capped counter does not increase once it reaches the limit.
