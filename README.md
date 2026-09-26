# 3rdvn Affiliate SaaS

New multi-tenant affiliate network. This tree is not the legacy hub.

| Process | Address |
|---|---|
| API | http://127.0.0.1:3410 |
| Worker | http://127.0.0.1:3411 |
| Nuxt | http://127.0.0.1:3412 |

Databases: `3rdvn_affiliate_saas_dev` and `3rdvn_affiliate_saas_test`. Do not point either URL at `affhub_demo`.

```
cp .env.example .env
go run ./backend/cmd/migrate
go run ./backend/cmd/api
go run ./worker/cmd/worker
cd frontend && npm install && npm run dev
```

Set `BOOTSTRAP_PLATFORM_EMAIL` and `BOOTSTRAP_PLATFORM_PASSWORD` before the first migrate if you want the first control-plane owner. The command does nothing once a platform user exists, and it does not reset passwords.

Tests: `go test ./...`
