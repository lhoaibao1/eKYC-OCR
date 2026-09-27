# Domain mapping — app.3rdvn.io.vn

Status: **ORIGIN_NGINX_BLOCKED**. DNS was not changed. Cloudflare was not edited. Legacy Hub was not touched.

Checked 2026-09-26.

| Check | Result |
|---|---|
| Authoritative A | `104.21.75.96`, `172.67.219.98` (Cloudflare proxy). TTL 300. |
| Authoritative AAAA | `2606:4700:3034::6815:4b60`, `2606:4700:3037::ac43:db62` (Cloudflare proxy). |
| `https://app.3rdvn.io.vn/cdn-cgi/trace` | `h=app.3rdvn.io.vn`, `visit_scheme=https`, colo `IAD`. |
| Origin reached on port 80 | `180.93.32.170`. `Host: app.3rdvn.io.vn` returns `nginx/1.24.0 (Ubuntu)` **404**, the same body Cloudflare returns for `http://app.3rdvn.io.vn/`. No `server_name` for this host. |
| Origin TLS | Certificate `CN=apps2.3rdvn.io.vn`, SAN `apps2.3rdvn.io.vn`, `uat-apps2.3rdvn.io.vn`, `ungtuyen.3rdvn.io.vn`. Not this hostname. |
| `https://app.3rdvn.io.vn/` | Cloudflare **526** (origin certificate does not match the name). |
| This machine | `172.16.0.2`, egress `34.21.3.112`. Not the origin. Cannot bind port 80 or 443. No SSH key. `root@180.93.32.170` rejects public-key and has no agent. |
| App ports here | `127.0.0.1:3410`, `127.0.0.1:3411`, `127.0.0.1:3420` only. |
| Legacy `https://apps2.3rdvn.io.vn/` | **302** to `/authen/login`. Unchanged. |

Do not edit Cloudflare DNS. The hostname is already proxied at the documented origin.

The nginx file [deploy/nginx/app.3rdvn.io.vn.conf](../deploy/nginx/app.3rdvn.io.vn.conf) is still **not installed**. It is a new `server_name` only. nginx on this sandbox was not installed and no origin server block was edited.
