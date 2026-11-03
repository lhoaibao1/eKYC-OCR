# releases/

Các bản HUB đang chạy, nằm trong cây này (git bỏ qua `releases/*`; chỉ README này được theo dõi).
Đường cũ trong /opt là symlink về đây nên unit systemd và script không đổi.

| Thư mục | Là gì | Cổng | Đường cũ |
|---|---|---|---|
| UAT-Desktop/ | UAT: `web/` (bản web), `bin/` (API), `data/`, `.env`, `config/`, `console/`, `rollback/`, `old-builds/` (build cũ, xoá được) | web 3421, api 3411 | /opt/3rdvn-uat |
| UAT-PWA | symlink → UAT-Desktop (UAT chỉ có một bản web) | 3421 | |
| PROD-Desktop | symlink → ../frontend/.output | 3420 | |
| PROD-PWA/ | `web/` của PWA Prod | 3422 | /opt/3rdvn-prod-mobile |

API Prod HUB: `bin/api` ở gốc repo (cổng 3410).
Đối soát nằm trong `commission/` (xem README gốc). Máy mới: `scripts/releases-links`.
