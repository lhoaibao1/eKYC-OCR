# Báo cáo rà soát mã nguồn — 3RDVN HUB

Ngày rà soát: 2026-11-02 · Nhánh `lifecycle/v1.0.1-real-vps` · Phạm vi: toàn bộ repo, **chỉ đọc** (không sửa code, không chạy test/build).

Phương pháp: 6 nhóm rà soát song song (kiến trúc, bảo mật, lỗi logic, hiệu năng, test/chất lượng, phụ thuộc/vận hành). Các phát hiện Nghiêm trọng/Cao được mở lại file gốc để xác nhận; mục nào chưa tự kiểm chứng thì ghi "cần xác minh". Chưa chạy `govulncheck` / `npm audit`, nên chưa kết luận gì về CVE của thư viện.

---

## 1. Tóm tắt điều hành

Codebase là một monolith Go (~65k dòng trong một package `backend/server`) cộng SPA Nuxt, đang chạy thật và xử lý tiền thật. Nền tảng bảo mật tốt hơn mức trung bình: không có secret trong git (kể cả lịch sử), SQL luôn dùng placeholder, upload và đường dẫn file an toàn, 2FA và token được xử lý cẩn thận, phân quyền đã được rà ~428 handler mà không thấy IDOR rõ ràng. Điểm yếu tập trung ở **tính toàn vẹn của luồng tiền** (chi tiền không nguyên tử, ghi chéo hai store không có cơ chế bù, nhiều lỗi bị nuốt), **thiếu chống brute-force đăng nhập**, **hiệu năng của các vòng nền và đường đọc** (quét toàn bảng, lọc bằng Go), và **vận hành** (không CI, service chạy root, backup chưa được kiểm chứng restore). Rủi ro lớn nhất không nằm ở lỗ hổng bị tấn công từ ngoài mà ở các trạng thái tiền lệch âm thầm khi có lỗi giữa chừng.

---

## 2. Top 10 vấn đề cần xử lý trước

| # | Mức | Vấn đề | Vị trí |
|---|---|---|---|
| 1 | Nghiêm trọng | Chi lệnh chi không nguyên tử: lệnh thành `paid` rồi mới duyệt từng khoản rút; lỗi giữa chừng để khoản rút `pending` vĩnh viễn, không chạy lại được | `payment_orders.go:525-556` |
| 2 | Nghiêm trọng | Ghi chéo Postgres → SQLite: commit PG xong mới ghi SQLite, mọi lỗi bị `_ =` nuốt, sinh dữ liệu mồ côi (thành viên không có role, link tracking của dự án đã xoá…) | `signup_http.go:681-705`, `campaign_remove.go`, `member_delete.go` |
| 3 | Cao | Có thể chi hai lần cho một yêu cầu rút (cổng payOS tự động vs lệnh chi/chi tay): kiểm tra "không nằm bên kia" bằng subquery không khoá dòng | `payout_gateway.go:310-312`, `payment_orders.go:368-372` |
| 4 | Cao | Cổng payOS: `gateway_reference` ghi ở UPDATE riêng (lỗi bị nuốt); `Status` không từ chối reference rỗng và lấy `page.Data[0]` không đối chiếu → có thể đánh dấu "đã chi" nhầm. "Không thấy lệnh" sau 30 phút bị coi là `failed` rồi gửi lại với key mới → nguy cơ chi hai lần | `payout_gateway.go:195-204, 310-317, 384` |
| 5 | Cao | Đăng nhập mật khẩu không có rate limit, không khoá tài khoản (chỉ 2FA có) | `auth_http.go:20-63` |
| 6 | Cao | Không có CI / kiểm thử trước deploy; `go vet`, test, typecheck chỉ chạy tay | `scripts/deploy-uat`, `promote-uat` |
| 7 | Cao | Goroutine nền không có `recover`: một panic ở vòng đồng bộ/postback làm sập cả API (kể cả đường chi tiền) | `cmd/api/main.go:331-347`, `partner_sync.go:1017`… |
| 8 | Cao | Hiệu năng: vòng "live" 3 giây quét `count/max/string_agg/sum` toàn bộ nhiều bảng cho mỗi tenant; dashboard người dùng thường tải toàn bộ conversions/clicks/earnings rồi lọc bằng Go | `live.go:104-128`, `surface_http.go:463-500` |
| 9 | Cao | Thiếu index cho các truy vấn nóng (`conversions(tenant_id, updated_at)`, `ledger_entries(conversion_id)`, `clicks(tenant_id, publisher_id,…)`); sync import quét lại toàn bộ đơn của campaign cho từng dòng | `migrations/`, `partner_sync.go:775` |
| 10 | Cao | Service API/Nuxt chạy bằng root, không hardening systemd; nginx không có HSTS/CSP/rate-limit; backup chỉ `--list`, chưa từng restore thử, khoá `data/kyc/key` không nằm trong backup | `deploy/systemd`, `deploy/nginx`, `backup.go` |

Thứ tự gợi ý: 1 → 3/4 → 2 → 5 → 7 → 9 → 8 → 6 → 10.

---

## 3. Chi tiết theo nhóm

### 3.1 Kiến trúc & cấu trúc

- **[Nghiêm trọng] Giao dịch xuyên hai store.** Thứ tự luôn là `tx.Commit` (Postgres) rồi các lệnh SQLite gán `_ =`, không outbox/retry/đối soát. Đã xác nhận ở `signup_http.go:681-705`:
  ```go
  if err := tx.Commit(ctx); err != nil { ... }
  _, _ = s.lite.ReferralCode(ctx, m.Tenant, member.ID)
  _ = s.lite.SetManager(...)
  _ = s.lite.AssignRole(ctx, member.ID, m.RoleID)
  ```
  Cũng gặp ở `campaign_remove.go:96-125`, `member_delete.go:130-210`, `password_reset.go:205-223`, `email_change.go:81-109`. Đề xuất: bọc mỗi nghiệp vụ trong một hàm service trả lỗi thật; dài hạn dùng bảng outbox trong PG hoặc dời dữ liệu nhỏ (roles, manager, referral) sang PG; thêm job đối soát định kỳ (thành viên PG không có role, role mồ côi).
- **[Nghiêm trọng] DDL chạy trong request, lệch giữa `migrations/` và các hàm `ensure…`.** Chỉ có 24 file migration nhưng ~40 file Go chứa `CREATE TABLE IF NOT EXISTS`; ~142 lời gọi `ensure…` trong code nghiệp vụ, chạy trên SQLite một connection (`lite.go:59 SetMaxOpenConns(1)`). `financeOnce` là biến toàn cục package. Lỗi DDL chỉ `Warn`. Đề xuất: một runner migration có bảng `schema_migrations` chạy lúc boot; DDL SQLite thành `migrations/lite/*.sql`; bật WAL cho SQLite.
- **[Cao] Package `server` ôm quá nhiều**: 260 file, ~65k dòng, ~1065 method trên một `*Server`; `internal/*` chỉ chứa thuật toán thuần, nghiệp vụ tiền nằm hết trong `server`. Tách dần theo miền (wallet/payout/ledger → partner → finance/đối soát → kyc/contract → ops).
- **[Cao] Ghi tiền rải rác ~15 file** (`INSERT/UPDATE earnings|payouts|wallet_credits`, `UPDATE conversions`). Bất biến (idempotency, advisory lock `wallet:<pub>`) phải nhớ ở từng chỗ; `internal/ledger` chỉ có 4 hằng số. Đề xuất package `ledger` độc quyền ghi bảng tiền, kèm test bất biến "tổng ledger = số dư".
- **[Cao] Lớp SQLite bị rò**: 212 chỗ dùng `s.lite.db` với SQL thô ngoài `lite.go`; không có repository, khó test.
- **[Cao] Phân quyền inline từng handler**, ≥5 cơ chế (`allow`, `can`, `isUnitAdmin`, `gatewayAdmin`, `canRecordPartnerPay`, `requireAction`); `advertiserGuard` phân tích URL bằng `strings.Split` (`advertiser_role.go:109-150`) — mong manh. Đề xuất: guard khai báo theo route và một test duyệt cây router, fail nếu route chưa có guard và không nằm trong allowlist công khai.
- **[Trung bình]** `Handler()` ~560 dòng (`server.go:98-656`); đường dẫn SQLite hard-code trong `New()`; hạ tầng ops (pg_dump, systemd-run, soffice) nằm trong web server; trạng thái toàn cục cấp package (`financeOnce`, `commentsReady`, `intakeLimiter`, `miniHandoff`…) — nếu chạy 2 instance thì limiter/handoff không chia sẻ (cần xác minh cách deploy); goroutine không có vòng đời; N+1 chéo hai store (`commission_split.go:485`, `partner_api.go:1101`); SQL thô lẫn sqlc (~672 vs ~452), thiếu helper `withTx`.
- **[Thấp]** Frontend: ~113 chỗ định dạng tiền riêng lẻ bên cạnh `lib/format/money.ts`; trang quá lớn (`bi.vue` 796 dòng); route trùng nghĩa (`payment/` vs `payments/`, `signup`/`dk`); hai cây `internal` (`backend/internal`, `internal/platform`).

### 3.2 Bảo mật

Đã kiểm tra và ổn: không secret trong git/lịch sử; SQL injection (chỗ nối chuỗi chỉ dùng hằng nội bộ); command injection; path traversal/upload; sanitizer rich text dạng allow-list; cookie `HttpOnly`/`SameSite=Lax`/`Secure` ở production; so sánh token constant-time, token lưu dạng hash; TOTP dùng-một-lần; webhook Zalo bot kiểm secret; `ClientIP` chỉ tin `X-Real-IP` từ loopback.

- **[Cao] Login không giới hạn thử** (`auth_http.go:20-63`, đã xác nhận: chỉ `logAccess("login_failed")`). Thêm limiter theo IP và theo email, `limit_req` ở nginx; áp dụng tương tự `passkeyLoginStart/Finish`, `passkeyKnown`, `login2FA`.
- **[Trung bình] Đổi mật khẩu không thu hồi session khác và không rate limit** (`account_http.go` ~159-180; so với `password_reset.go:215` có revoke).
- **[Trung bình] Thiếu HSTS và CSP**, trong khi frontend dùng `v-html` (`campaigns/[id].vue:342,360,568`). Sanitizer tốt nhưng nên có lớp thứ hai.
- **[Trung bình] SSRF TOCTOU (DNS rebinding) ở postback đối tác** (`partner_api.go` ~427-470): kiểm tra DNS rồi mới gọi lại; phản hồi được lưu và hiện lại. `domains.go:217-236` làm đúng (kiểm IP trong `DialContext`) — dùng lại mẫu đó; thêm chặn 100.64.0.0/10, multicast.
- **[Trung bình-Thấp] `windowLimiter` xoá toàn bộ khi >10000 key** (`signup_http.go:183-185`, đã xác nhận) → kẻ tấn công làm tràn key để reset giới hạn OTP/reset mật khẩu của người khác. Dùng loại key hết hạn/LRU, tách map cho nhóm nhạy cảm.
- **[Trung bình-Thấp]** Không có CSRF token/kiểm `Origin`/`Sec-Fetch-Site` (dựa SameSite=Lax); `clearSessionCookie` thiếu `Secure`/`SameSite`.
- **[Thấp]** `passkeyKnown` là oracle không xác thực; `appBase` rơi về `r.Host` khi chưa cấu hình PublicURL (`ekyc_http.go:154`) — cần xác minh prod đã đặt; `/track/{code}` không rate limit và `sub1..sub5` không cắt độ dài; CORS Zalo cho phép `http` và mọi subdomain `zdn.vn`/`zalo.me`; token postback nằm trong path nên lọt vào access log; OAuth tự liên kết theo email (Microsoft consumer); `zaloDataWebhook` chưa xác minh chữ ký (hiện vô hại).
- **[Cần xác minh]** Chạy `govulncheck ./...` và `npm audit --omit=dev`.

### 3.3 Lỗi logic & độ tin cậy

Điểm tốt: `withdraw()` dùng advisory lock theo publisher và tính số dư trong cùng transaction; unique index `payment_order_lines_open_idx`; credit ví có idempotency key; `allocate` khoá `FOR UPDATE`.

- **[Cao→Nghiêm trọng] `payPaymentOrder` không nguyên tử** (`payment_orders.go:525-556`, đã xác nhận): `orderStep(approved→paid)` commit trước; vòng `settleWithdrawal` chạy trên `r.Context()`; lỗi chỉ `Warn`, `UPDATE payment_order_lines SET open=false` bỏ qua lỗi. Nếu client ngắt kết nối/restart giữa chừng, lệnh đã `paid` (không chạy lại được vì `orderStep` chỉ nhận `approved`) trong khi khoản rút còn `pending` và bị `withdrawalOnOrder` chặn. Đề xuất: một transaction cho đổi trạng thái + settle + đóng `open`; `context.WithoutCancel`; cách chạy lại cho lệnh `paid` còn dòng `open`; test cho nhánh skip.
- **[Cao] `runPayouts` vs `markPayoutPaid` tranh nhau** (`payout_auto.go:104-135, 341-394`): dòng có thể chèn vào phiếu vừa `paid`; `ON CONFLICT (earning_id) DO UPDATE` có thể chuyển dòng của phiếu đã chi sang phiếu khác. `RunPayoutLoop` đang bị comment (`main.go:349`) nên chỉ kích hoạt qua `POST /payouts/run`.
- **[Cao] Cổng payOS** (`payout_gateway.go`): `gateway_reference` ghi sau claim bằng `_, _ = Exec` (dòng 316, đã xác nhận); `Status` (195-204, đã xác nhận) không từ chối reference rỗng và dùng `page.Data[0]` không đối chiếu `ReferenceId` (hành vi SDK với tham số rỗng: cần xác minh). `missing` >30 phút → `failed` rồi gửi lại với reference/idempotency key mới → có thể chi hai lần; `refusedByGateway` đoán theo regex, coi mọi 4xx là "chưa gửi". Đề xuất: ghi reference ngay trong UPDATE claim, giữ cùng key cho mọi lần gửi lại, `missing` → trạng thái "cần xác minh thủ công".
- **[Cao] TOCTOU chi hai lần** giữa gateway và lệnh chi (`payout_gateway.go:310-312`, `payment_orders.go:368-372`, `wallet.go:530-548`): dùng subquery không khoá; dùng chung advisory lock `wallet:<publisher>` hoặc `FOR UPDATE OF w`.
- **[Cao] Goroutine nền không `recover`** (grep `recover()` không có kết quả ngoài updater): `main.go:331-347`, `partner_sync.go:1017`, `money_http.go:154,333`, `commission_recompute.go:164`. Thêm `safeGo(name, fn)` có recover, backoff, WaitGroup khi shutdown.
- **[Trung bình]** `ensurePayoutGatewayColumns` chạy 7 `ALTER TABLE withdrawals` mỗi request (8 call site, khoá ngắn nhưng có thể xếp hàng sau transaction dài); `syncProject` ghi đè cấu hình bằng bản đọc từ đầu (lost update, `partner_sync.go:291, 350, 399`); `cancelPayoutSlip` có thể huỷ phiếu đã `paid` (`payout_auto.go:298-303`, thiếu `AND status='draft'`); chứng từ chi ký khác nhau giữa chi tay (gross/tax/net) và chi tự động (tax=0) (`wallet.go:555` vs `payout_gateway.go:345`); lọc `period` (chuỗi tự do "T10/2026") bằng so sánh chuỗi với `YYYY-MM` trong báo cáo TNCN (`finance_accounting.go:292`, cần xác minh định dạng thực tế).
- **[Thấp-Trung bình]** Mã lệnh chi sinh bằng `count(*)+1` không khoá (`payment_orders.go:361`); `repriceOrder` coi mọi lỗi DB là "không có đơn"; hạn mức ngày của gateway cộng gross thay vì net và bỏ qua lỗi truy vấn (`payout_gateway.go:295-301`, đã xác nhận `_ =`); `noticeReleasedCredits` đánh dấu đã báo trước khi gửi; postback đối tác gửi tuần tự (at-least-once); `RunPricingCatchUp` chạy lại mọi campaign mỗi lần restart.
- **Chưa rà kỹ**: `commission_table.go`, `commission_split.go`, `reconcile_conversions.go`, `reconcile_export.go`, `finance_exceptions.go`, `finance_history.go`, `order_statuses.go`, `partner_sync_json.go`.

### 3.4 Hiệu năng

Chưa biết số dòng thực của `clicks`/`conversions`/số advertiser; mức độ thực tế phụ thuộc vào đó.

- **[Nghiêm trọng] Vòng live 3 giây** (`live.go:104-128`, đã xác nhận): mỗi tenant đang mở trang chạy `count(*)`/`max()`/`string_agg(status ORDER BY id)` trên toàn bộ `conversions`, `clicks`, `payouts`, `withdrawals`, `wallet_credits`…, cộng `accessFingerprint` trên SQLite một connection. Thay bằng bộ đếm phiên bản do lệnh ghi cập nhật (hoặc `LISTEN/NOTIFY`), cache `accessFingerprint`.
- **[Nghiêm trọng] Dashboard người dùng không phải admin** (`surface_http.go:463-500`, đã xác nhận): `ListClicks`/`ListConversions` (không LIMIT)/`ListEarnings` của cả tenant rồi lọc scope trong Go; `LIMIT 20000` áp trước khi lọc nên còn cho kết quả sai. Đẩy scope xuống SQL (`WHERE publisher_id = ANY($2)`, `count(*) FILTER`).
- **[Nghiêm trọng] `/track/{code}` công khai ~10 truy vấn đồng bộ mỗi click** (`money_http.go:35-96`; `moduleOn` làm 4 truy vấn license, `intakeProjects` N+1, `AddUsage` upsert chung một dòng/tenant/ngày). Cache license/campaign/member code, trả 302 trước rồi ghi click theo lô.
- **[Cao]** `syncProject` giữ 1 connection PG suốt lượt sync để cầm advisory lock (pool chỉ `MaxConns=10`, `db.go:20`); mỗi dòng import quét lại toàn bộ đơn của campaign bằng `metadata::jsonb #>> …` (`partner_sync.go:775`, O(n²)); thiếu index (bảng dưới); danh sách đơn/click tải toàn bộ rồi cắt `limit` sau (`money_http.go:726-800, 1112`); cache Redis khoá theo fingerprint có `clicks` nên gần như luôn miss, và SSE `clicks` làm mọi tab refetch các endpoint nặng (`cache_redis.go:211`, `plugins/live.client.ts`).

  | Truy vấn | Index đề xuất |
  |---|---|
  | `conversions.updated_at > $4` (postback 20s, recompute 5 phút) | `conversions(tenant_id, updated_at)` |
  | `conversions` theo `publisher_id` | `conversions(tenant_id, publisher_id)` |
  | `ledger_entries` `NOT EXISTS … conversion_id` | `ledger_entries(conversion_id)` |
  | `clicks` mới nhất / theo publisher | `clicks(tenant_id, occurred_at DESC)`, `clicks(tenant_id, publisher_id, occurred_at DESC)` |
  | `lower(u.email)=lower(p.email)` (~21 chỗ) | `users(lower(email))`, `publishers(tenant_id, lower(email))` |
- **[Trung bình]** N+1 ở `recomputeCampaign`, `memberCodePublishers`, danh sách đối tác (~6 truy vấn/người), `projectConfigFor` (44 điểm gọi); dashboard nạp mọi click vào Go để đếm; PDF qua LibreOffice trong request với mutex toàn cục (`contract_pdf.go`) — rủi ro OOM trên VPS 7.8GB; ~35 hàm `ensure*` chạy mỗi lần gọi; goroutine thông báo không giới hạn dùng `context.Background()`; vòng postback đối tác tuần tự (có thể kéo dài tới 500s/lượt) và không dọn `partner_delivery`/`partner_seen`.
- **[Thấp]** `io.ReadAll` không giới hạn (`contracts.go`, `s3.go`); artifact đọc nguyên vào RAM (`distribution_http.go`); `http.DefaultClient` không timeout (`partner_probe.go:60`); pool PG thiếu `MaxConnLifetime`/`statement_timeout`; `http.Server` chỉ có `ReadHeaderTimeout`, SSE không có cap; frontend nhìn chung hợp lý (thư viện nặng lazy-load), font Google chặn render dù đã có `@fontsource`.

### 3.5 Test & chất lượng code

Số liệu: 76 file test ở `backend/server` / ~260 file nguồn; 16 file test ở `backend/internal`; frontend 0 test, không ESLint/Prettier; không TODO/FIXME; chỉ 2 hàm export có thể là code chết (`CreateActiveUser`, `GrantPlatform` ở `seed.go:79,87` — cần xác minh trước khi xoá).

- **[Cao] Luồng tiền chính chưa có test trực tiếp**: `payment_orders.go` (707 dòng), `wallet.go` (790, chỉ `TestWalletFromOwnerFile`), `money_http.go` (1381; `applyOrder` 212 dòng), `member_statements.go`, `finance.go`, `finance_exceptions.go`, `reconcile_pay.go`, `member_delete.go`, `commission_recompute.go`. Ưu tiên test state machine lệnh chi (draft→submitted→approved→paid, chi hai lần, một dòng bị skip), `settleWithdrawal` idempotent, race của `withdraw`.
- **[Cao] Auth/session/RBAC tầng HTTP gần như chưa có test**: `auth_http.go`, `session_policy.go`, `password_reset.go`, `email_change.go`, `data_scope.go` (lớp chặn IDOR), `roles_fixed.go`, `kyc.go`.
- **[Cao] Test skip im lặng**: `bootSignupServer` (`signup_http_test.go:89-112`) bỏ qua khi thiếu `TEST_DATABASE_URL` hoặc DB không có tenant; một số test khác skip khi thiếu đơn/file cấu hình/`soffice`. Môi trường mới có thể báo "pass" dù đã skip. Cho fail nếu có SKIP ngoài allowlist; seed dữ liệu trong helper.
- **[Trung bình]** Cleanup test bỏ qua lỗi (`payout_import_test.go` ~46); `time.Sleep` cố định trong `zalo_bot_test.go:67,83,139,141` (dễ flaky khi box bận); không có `t.Parallel()` nên suite ~15 phút; 181 chỗ `_, _ = s.pool.Exec` trong `server/`; hàm/file quá dài (`Handler` ~556 dòng, `importTransaction` 261, `applyOrder` 212, `reconciliationData` 204; file >1000 dòng: `money_http`, `affiliate_http`, `partner_api`, `partner_sync`, `contracts_http`); frontend không test/lint/CI.
- **[Thấp]** Tên file test không khớp file nguồn; `internal/ledger` và `internal/artifact/store.go` chưa có test.

### 3.6 Phụ thuộc & vận hành

Điểm tốt: `.env`/`secrets/` quyền 600 và bị ignore; script deploy dùng `set -euo pipefail`; `promote-uat` có health check và rollback; API chỉ listen loopback; `client_max_body_size 8m`, TLS 1.2/1.3; `heavy.slice` giới hạn bộ nhớ.

- **[Cao] Không CI, không kiểm thử trước deploy** (không có `.github/`; `deploy-uat` chỉ build + restart).
- **[Cao] Service chạy root, không hardening** (`deploy/systemd/3rdvn-hub-api.service`, nuxt, git-autopush): thiếu `User=`, `NoNewPrivileges`, `ProtectSystem`, `PrivateTmp`. API có `exec.Command` nên hậu quả RCE là root. Cần xác minh trạng thái thật trên VPS.
- **[Cao] Nginx thiếu HSTS/CSP và `limit_req`** (header chỉ có trong Nuxt `routeRules`; response trực tiếp từ API không có).
- **[Cao] Backup**: `BackupVerify` chỉ chạy qua CLI, không timer; chỉ `pg_restore --list`, chưa restore thử; khoá `data/kyc/key` nằm ngoài backup (mất VPS = ảnh eKYC không giải mã được); chỉ báo lỗi chứ không báo "backup quá cũ".
- **[Trung bình]** `deploy-uat` không rollback khi health fail (api cũ bị ghi đè); `deploy-web` build tại chỗ, không rollback; `promote-uat` chỉ giữ một bản rollback, không rollback DB, `$RESTART` không quote; nginx trong repo lệch ~299 dòng so với bản chạy và comment cũ "NOT INSTALLED"; chưa có giám sát bên ngoài (`3rdvn-crm.service` đang crash loop, `3rdvn-disk-guard` inactive — nằm ngoài repo); `go.mod` chưa `tidy` (nhiều dependency direct bị ghi `// indirect`); log lẫn `log.Printf`/`fmt.Println`/`slog`, `access_log` lưu IP/UA 365 ngày.
- **[Thấp]** Frontend: `jszip` không import trực tiếp, `@types/qrcode` nên ở devDependencies, `lucide` + `lucide-vue-next` cùng có mặt (cần xác minh); nhị phân lớn trong git (OCR 11.5MB, wasm ~10MB, `output/imagegen/`), `.git` 107MB; `.env.example` thiếu biến của PayOS/Zalo/S3 (nằm trong `secrets/*.env`); `git-autopush` đẩy lên GitHub cá nhân mỗi 5 phút với bộ lọc secret hợp lý — cần xác minh repo là private; **README.md lỗi thời** (cổng sai, lệnh `./worker/cmd/worker` trỏ vào thư mục không tồn tại).

---

## 4. Điểm mạnh

- Phân quyền được thiết kế có chủ đích (8 role cố định, `dataScope`), quét ~428 handler không thấy IDOR rõ ràng.
- Bí mật được quản lý tốt: không có trong git/lịch sử, `.gitignore` chặt, kiểm tra cấu hình bắt buộc `SESSION_SECRET` ≥ 32 ký tự; session/reset/hợp đồng lưu token dạng hash.
- 2FA/TOTP, passkey, OTP ký hợp đồng có khoá thử, dùng-một-lần; che thời gian đăng nhập bằng `dummyHash`.
- Rút tiền dùng advisory lock + tính số dư trong cùng transaction; chống chi trùng bằng điều kiện trạng thái trong `WHERE` và unique index.
- Sanitizer rich text allow-list; upload kiểm MIME và ghi lại bằng tên ngẫu nhiên; `domains.go` kiểm IP trong `DialContext` (mẫu tốt cho SSRF).
- Quy trình phát hành UAT → Prod có health check và rollback; test đã chặn chạy nhầm lên DB thật; có `scripts/heavy` bảo vệ VPS dùng chung.
- Tài liệu quy tắc (`AGENTS.md`, `CLAUDE.md`) rõ ràng, comment ghi lý do theo yêu cầu của chủ sản phẩm.
- Frontend: lớp API tập trung có retry, thư viện nặng lazy-load, tách chunk theo route.

---

## 5. Lộ trình khắc phục đề xuất

### Việc nhanh (vài giờ – vài ngày, rủi ro thấp)
1. Rate limit đăng nhập/passkey/đổi mật khẩu (limiter theo IP + email) và sửa `windowLimiter` đừng xoá toàn bộ khi đầy.
2. Thêm index PG (tạo bằng `CREATE INDEX CONCURRENTLY` trong migration mới): các index ở bảng 3.4.
3. `safeGo` có `recover` cho mọi vòng/goroutine nền.
4. `payout_gateway.go`: ghi `gateway_reference` ngay trong UPDATE claim; `Status` từ chối reference rỗng và đối chiếu `ReferenceId`; `missing` không tự thành `failed`.
5. `payPaymentOrder`: kiểm tra lỗi của UPDATE đóng `open`, dùng `context.WithoutCancel`, cho phép chạy lại phần còn lại.
6. `ensurePayoutGatewayColumns` và các `ensure*` chạy mỗi request: bọc `sync.Once`/cờ ready.
7. HSTS + header bảo mật ở nginx, `limit_req` cho `/api/v1/auth/`; thu hồi session khi đổi mật khẩu.
8. `go mod tidy`; thêm `govulncheck` và `npm audit` chạy tay; viết lại README; xác minh repo autopush là private.
9. Thêm `AND status='draft'` vào `cancelPayoutSlip`; `trim` `sub1..sub5` ở `/track`.

### Trung hạn (vài tuần)
1. Biến `payPaymentOrder` và `settleWithdrawal` thành một transaction; dùng chung khoá `wallet:<publisher>` cho gateway, lệnh chi, chi tay.
2. Runner migration có version cho Postgres và SQLite; bỏ `ensure*` khỏi handler; WAL cho SQLite.
3. Provision thành viên/xoá dự án/xoá thành viên: hàm service trả lỗi thật + job đối soát PG↔SQLite (hoặc outbox).
4. Đẩy lọc scope xuống SQL cho dashboard, danh sách đơn/click; phân trang keyset; bỏ vòng fingerprint quét toàn bảng.
5. Cache đường `/track` (license/campaign/member code), ghi click theo lô; sửa cache dashboard không phụ thuộc click; debounce SSE `clicks`.
6. Test cho luồng tiền (payment order, wallet, `applyOrder`, payout) và HTTP auth/`data_scope`; test duyệt cây router kiểm guard; fail khi có SKIP ngoài allowlist.
7. CI (hoặc bước bắt buộc trong `deploy-uat`): `go vet`, `go test` trên DB test, `nuxt typecheck`, `go mod tidy -diff`.
8. Hardening systemd: user riêng, `NoNewPrivileges`, `ProtectSystem=strict`; đồng bộ nginx vào repo; timer `backup-verify` hằng tuần + sao lưu `data/kyc/key` và `secrets/` ra ngoài VPS; `docs/RESTORE.md`.
9. SSRF postback: kiểm IP trong `DialContext`; middleware kiểm `Origin`/`Sec-Fetch-Site` cho request ghi.

### Dài hạn (vài tháng)
1. Tách package `server` theo miền; dựng package `ledger`/`money` là nơi duy nhất ghi bảng tiền, kèm test bất biến tổng ledger = số dư.
2. Repository cho SQLite (đóng `liteDB.db`) hoặc dời dữ liệu nhỏ sang Postgres để có một transaction; lint cấm `.lite.db` ngoài file store.
3. Phân quyền khai báo theo route (`r.With(s.perm(...))`) thay cho kiểm tra inline; bỏ `advertiserGuard` phân tích URL.
4. Tách ops (backup, release console, UAT, soffice) khỏi web server; PDF qua job nền.
5. Frontend: ESLint + vitest cho `lib/`, `utils/`, `composables/`; gom định dạng tiền về `lib/format/money.ts`; chia các trang >600 dòng; dọn route trùng.
6. Logging có cấu trúc (`slog` JSON + `request_id`), che token trong access log; giám sát bên ngoài (uptime, `OnFailure=`, cảnh báo backup quá cũ); chuyển file nhị phân lớn khỏi git.

---

## 6. Giới hạn của lần rà soát

- Chỉ đọc tĩnh: chưa chạy test, build, `govulncheck`, `npm audit`; chưa đo số dòng thật của các bảng lớn.
- Các mục ghi "cần xác minh" (hành vi SDK payOS với `ReferenceId` rỗng, định dạng `period` thực tế, repo autopush có private không, prod có đặt `PublicURL`, có chạy nhiều instance cùng lúc không, route trùng ở `Handler()`) chưa được chứng minh.
- Phát hiện Nghiêm trọng/Cao đã được tự mở file gốc xác nhận cho: `payPaymentOrder`, login không limiter, commit-PG-rồi-ghi-SQLite, ghi reference payOS bỏ qua lỗi và `Status` không kiểm reference rỗng, vòng fingerprint live, dashboard scoped, `windowLimiter` reset, `SetMaxOpenConns(1)`, không có `recover()`, `RunPayoutLoop` bị comment. Các mục còn lại dựa trên báo cáo của từng nhóm rà soát.
