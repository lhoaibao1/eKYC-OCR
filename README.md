# 3RDVN HUB ("3RDHub Vietnam")

Affiliate network tự host (một đơn vị), đang chạy thật. Quy tắc, cách phát hành và lệnh: đọc `AGENTS.md` (mục "QUY TẮC BẮT BUỘC")
rồi `CLAUDE.md`. Bàn giao mới nhất ở cuối `AGENTS.md` và `docs/HANDOFF.md`.

## Cây thư mục

```
backend/            Go (module github.com/3rdvn/affiliate-saas)
  cmd/api, cmd/migrate   chương trình chạy
  server/                gần như toàn bộ nghiệp vụ + bảng route (server.go)
  internal/              gói nhỏ: rbac, commission, conversion, signing … và platform/ (config, db, http, logger)
frontend/           HUB: Nuxt 4 SPA (Desktop + giao diện điện thoại/PWA)
commission/         App Đối soát (tách riêng khỏi HUB)
  frontend/              mã nguồn
  uat/  prod/            bản build đang chạy (api 3451/3450, web 3461/3460)
  release.json, promote.log, rollback/   trạng thái phát hành (không vào git)
sql/, sqlc.yaml     truy vấn Postgres → sql/generated (sqlc generate)
migrations/         schema Postgres (kèm hàm ensure… lúc khởi động)
config/             cấu hình theo dự án, hạng mục phát hành, hợp đồng mẫu
scripts/            deploy / promote / heavy / check … (UAT trước, Prod sau)
deploy/             systemd + nginx mẫu
docs/               tài liệu, báo cáo rà soát, bàn giao
tools/services/     dịch vụ phụ (ember-*)
releases/           các bản HUB đang chạy: UAT-Desktop (web+api+data), UAT-PWA, PROD-Desktop, PROD-PWA
                    (/opt/3rdvn-uat, /opt/3rdvn-prod-mobile, /opt/3rdvn-doisoat là symlink về đây)
```

Không vào git (dữ liệu / bí mật / build): `.env`, `secrets/`, `data/`, `bin/`, `Techcombank/`, `releases/*`, `commission/{uat,prod,release.json,promote.log,rollback}`.
Tạo lại các symlink trên máy mới: `scripts/releases-links`.

## Môi trường

| | Prod | UAT |
|---|---|---|
| HUB | api :3410, web :3420 (Desktop) / :3422 (PWA) | api :3411, web :3421 |
| Đối soát | api :3450, web :3460 | api :3451, web :3461 |

Mọi thay đổi lên UAT trước (`scripts/deploy-uat`, `scripts/deploy-doisoat-uat`); Prod chỉ khi chủ sản phẩm bấm "Áp dụng cho Prod".
Build, test, typecheck luôn chạy qua `scripts/heavy`; kiểm tra nhanh: `scripts/check`.
