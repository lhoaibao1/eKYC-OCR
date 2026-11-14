# API_HANDOFF — dùng chung API, tài khoản và dữ liệu với web PC (3RDHub Vietnam)

Ngày lập: 2026-11-13 · Nguồn: đọc trực tiếp code trong repo này (nhánh `lifecycle/v1.0.1-real-vps`).
Mọi ví dụ dùng **dữ liệu giả**; không có token, mật khẩu, khoá API hay thông tin khách hàng thật.

Ký hiệu độ tin cậy:
- ✅ **Đã chạy thử** trên Prod ngày 2026-11-13 (không đăng nhập: chỉ kiểm được endpoint công khai, mã lỗi 401 và CORS).
- 📄 **Xác nhận qua source** (đọc code; chưa gọi thử bằng tài khoản thật vì không có mật khẩu).

Repo **không có** `openapi.json`, `swagger.yaml` hay Postman collection. Bảng route đầy đủ nằm ở
`backend/server/server.go`, hàm `Handler()` (khoảng dòng 100–700).

---

## 1. API đang chạy ở đâu

| Môi trường | Web | API (gọi từ trình duyệt) | API nội bộ trên máy chủ |
|---|---|---|---|
| Production | `https://app.3rdvn.io.vn` | `https://app.3rdvn.io.vn/api/v1` ✅ | `http://127.0.0.1:3410` |
| UAT (bản thử, dữ liệu là bản sao Prod) | `https://uat-app.3rdvn.io.vn` | `https://uat-app.3rdvn.io.vn/api/v1` ✅ | `http://127.0.0.1:3411` |
| Dev trên máy | `http://localhost:3412` (`cd frontend && npm run dev`) | `http://localhost:3412/api/v1` (Nuxt proxy sang :3410) 📄 | — |

- **Prefix:** mọi API dùng chung `/api/v1/…`. Không có prefix riêng theo vai trò hay theo đơn vị.
- **Định dạng trả về** (`backend/internal/platform/http/*.go`, hàm `WriteData` / `WriteError`):
  - Thành công: `{"data": …}`
  - Lỗi: `{"error": {"code": "…", "message": "…", "request_id": "…"}}`
- **Body gửi lên phải khớp đúng tên trường.** Máy chủ đọc JSON với `DisallowUnknownFields`, gửi thừa một trường là bị trả `400 invalid json`. 📄
- **Tiền:** số nguyên, **đơn vị đồng (VND)**, không có phần lẻ. Ví dụ `350000` = 350.000 đ. Web định dạng bằng `Intl.NumberFormat("vi-VN", {style:"currency", currency:"VND"})` (`frontend/lib/format/money.ts`). 📄
- **Thời gian:** chuỗi ISO 8601 theo UTC (ví dụ `2026-11-12T06:20:00Z`). Web hiển thị theo giờ Việt Nam.

### PWA chạy ở tên miền khác thì cần gì

Hiện **chưa có CORS cho tên miền khác**. Máy chủ chỉ mở CORS cho Zalo Mini App (`*.zdn.vn`, `*.zalo.me`), xem
`backend/server/zalo_cors.go`. Thử preflight từ `https://pwa.example.com` thì bị trả `405`, không có header
`Access-Control-Allow-*` nào. ✅

Có 2 cách:

1. **Khuyên dùng: chạy PWA cùng tên miền với API**, ví dụ `https://app.3rdvn.io.vn/pwa/…`, hoặc cho nginx của
   tên miền PWA chuyển `/api/` về API. Khi đó không cần CORS, cookie phiên dùng chung luôn.
   - Web điện thoại hiện tại (`:3422`) đang chạy đúng kiểu này.
   - Gợi ý cấu hình nginx cho tên miền mới: chép khối `location /api/ { … }` trong
     `/etc/nginx/sites-available/app.3rdvn.io.vn.conf` (có `proxy_set_header Host $host` và
     `X-Forwarded-For`).
2. **PWA ở subdomain riêng và gọi thẳng `https://app.3rdvn.io.vn/api/v1`**: phải sửa backend.
   - Thêm origin của PWA (ví dụ `https://m.3rdvn.io.vn`) vào một danh sách cho phép.
   - Trả `Access-Control-Allow-Credentials: true` nếu dùng cookie.
   - Cookie hiện đặt `SameSite=Lax`, nên gọi khác site **không gửi được cookie**. Cách này phải dùng Bearer token
     (mục 2). Xem mục 5.

---

## 2. Đăng nhập

Nguồn: `backend/server/auth_http.go`, `backend/server/server.go` (`requireSession`, `setSessionCookie`,
`bearerToken`), `backend/server/twofactor.go`, `backend/server/session_policy.go`,
`backend/server/tenant_http.go`, `frontend/lib/api/client.ts`.

### Phiên làm việc: cookie, hoặc Bearer

- Đăng nhập thành công thì máy chủ đặt **cookie `saas_session`**: `HttpOnly`, `Path=/`, `SameSite=Lax`, `Secure`
  trên Prod. Hạn của cookie lấy theo cài đặt phiên. 📄
- Mọi request sau đó máy chủ nhận phiên theo thứ tự (`requireSession`, `server.go` ~679): 📄
  1. cookie `saas_session`;
  2. nếu không có cookie thì header `Authorization: Bearer <token>`.
- Web PC dùng **cookie**: `fetch(path, { credentials: "include" })` (`frontend/lib/api/client.ts` dòng ~40).
- **Lấy token Bearer:** chỉ khi request đăng nhập có header **`X-Client: zalo`** thì máy chủ trả thêm `"token"`
  trong JSON (`finishLoginAs`, `auth_http.go` ~80). Header này được làm cho Zalo Mini App. Nếu PWA cần Bearer
  thì có thể dùng tạm, nhưng nên thêm một giá trị riêng (ví dụ `X-Client: pwa`); xem mục 5.
- **CSRF:** không có token CSRF. Chống CSRF hiện dựa vào cookie `SameSite=Lax` và việc mọi API ghi dữ liệu đều
  nhận JSON (`Content-Type: application/json`). PWA không cần gửi gì thêm. 📄
- **Hết phiên:**
  - Không hoạt động quá thời gian cho phép (`idle_minutes`) thì trả `401` với
    `code: "session_expired"` (`session_policy.go` ~124).
  - Chưa đăng nhập hoặc phiên sai thì trả `401` với `code: "unauthorized"`. ✅
  - Không có endpoint "làm mới phiên" (refresh). Mỗi request hợp lệ tự gia hạn thời gian không hoạt động. Hết hạn
    tối đa (`max_hours`) thì phải đăng nhập lại.
- **Đơn vị (tenant):** route nghiệp vụ cần biết người dùng đang ở đơn vị nào (`requireTenant`,
  `tenant_http.go` ~14).
  - Có đúng 1 đơn vị (trường hợp hiện tại: "3RDHub Vietnam") thì **không cần gửi gì**.
  - Có nhiều đơn vị thì gửi header `X-Tenant-ID: <tenant_id lấy từ /auth/me>`. Không gửi thì bị `400 tenant_required`.

### Endpoint

| Việc | Method · Path | Gửi lên | Trả về | Nguồn |
|---|---|---|---|---|
| Đăng nhập | `POST /api/v1/auth/login` | `{"email","password"}` | `200 {"data":{"user":{…},"platform_role":""}}` (+ `token` nếu `X-Client: zalo`) | `auth_http.go` `login` |
| Bước 2 (khi bật 2FA) | `POST /api/v1/auth/login/2fa` | `{"ticket","code"}` | giống đăng nhập | `twofactor.go` ~420 |
| Tài khoản của tôi | `GET /api/v1/auth/me` | — | user, các đơn vị, chính sách phiên | `auth_http.go` `me` |
| Quyền trong đơn vị | `GET /api/v1/tenant/context` | — | quyền, module, vai trò, `can_refer`… | `tenant_http.go` `tenantContext` |
| Hồ sơ thành viên | `GET /api/v1/tenant/account` | — | thông tin cá nhân, ngân hàng | `server.go` route `/account` |
| Tính năng đang bật | `GET /api/v1/features` (không cần đăng nhập) | — | `{"data":{"on":["login_v2","doi_soat_cot","moi_ctv_thuong"]}}` ✅ | `release_items.go` |
| Đăng xuất | `POST /api/v1/auth/logout` | — | xoá phiên và cookie | `auth_http.go` `logout` |

Đăng nhập Google / Microsoft / Zalo và passkey cũng có (`/auth/oauth/{provider}/start`, `/auth/passkey/*`).
Chúng đều mở phiên bằng cùng cookie, nhưng chạy theo luồng chuyển trang nên không ghi ví dụ ở đây.

**Lỗi đăng nhập hay gặp** (`auth_http.go`):

| HTTP | `code` | Khi nào |
|---|---|---|
| 401 | `unauthorized` (`invalid credentials`) | Sai email hoặc mật khẩu, hoặc tài khoản bị khoá ✅ |
| 403 | `email_unverified` | Đúng mật khẩu nhưng chưa xác nhận email đăng ký |
| 429 | (quá nhiều lần thử) | Quá 10 lần/15 phút cho một email, hoặc 40 lần/10 phút cho một IP |
| 200 | `{"two_factor":true,"ticket":"…"}` | Tài khoản bật 2FA: gọi tiếp `/auth/login/2fa` |

**Mẫu `/auth/me`** (`auth_http.go` ~120–150, dữ liệu giả):

```json
{"data":{
  "user":{"id":"11111111-1111-1111-1111-111111111111","email":"ctv.demo@example.com","display_name":"Nguyễn Văn A","status":"active","avatar_url":""},
  "platform_role":"",
  "memberships":[{"tenant_user_id":"22222222-…","tenant_id":"33333333-…","slug":"dev-north","name":"3RDHub Vietnam","status":"active","tenant_status":"active"}],
  "ui_pref":{"ui_system":"astra","color_mode":"light"},
  "session":{"idle_minutes":60,"max_hours":168}
}}
```

**`/tenant/context`** trả các khoá: `tenant`, `permissions` (map quyền → bật/tắt), `modules`, `scope`
(`TENANT` = cả đơn vị, `SELF` = chỉ của mình), `role_name`, `role_code`, `can_refer`, `me` (mã RD, TeamLead, AM),
`license`. PWA nên dựa vào `permissions` để ẩn hoặc hiện màn, giống `frontend/composables/useAccess.ts`. 📄

---

## 3. Các màn cần nối

Mọi route trong mục này cần: **đã đăng nhập** và **đã chọn đơn vị** (xem mục 2), cộng với **quyền** ghi ở từng
dòng. Thiếu quyền thì trả `403 {"error":{"code":"forbidden",…}}`.

Dữ liệu tự lọc theo người gọi (`dataScope`, `backend/server/data_scope.go`):
- Thành viên chỉ thấy đơn và tiền **của mình**.
- TeamLead / AM thấy thêm nhánh của họ.
- Admin thấy cả đơn vị.

**Không có phân trang phía máy chủ** ở các danh sách trong mục này. API trả cả danh sách, web tự chia trang.
Riêng `/conversions` nhận `?limit=N` (tối đa 50) để lấy N đơn mới nhất.

### 3.1 Chiến dịch

| Method · Path | Quyền | Gửi lên | Trả về | Nguồn |
|---|---|---|---|---|
| `GET /api/v1/campaigns` | `campaigns.read` | — | mảng chiến dịch (mẫu dưới) | `affiliate_http.go` `listCampaigns` ~366 |
| `GET /api/v1/campaigns/{id}` | `campaigns.read` | — | 1 chiến dịch kèm `offer` đầy đủ (mô tả, banner, bảng hoa hồng) | `affiliate_http.go` `getCampaign` ~421 |
| `GET /api/v1/campaigns/code/{code}` | `campaigns.read` | — | `{id, project_id, code}` (mở theo mã như `MBLIFE`) | `affiliate_http.go` ~1351 |
| `GET /api/v1/campaigns-membership` | đăng nhập | — | `{"<campaign_id>":"approved\|pending\|rejected", …}` trạng thái tham gia của tôi | `campaign_join.go` `myMemberships` |
| `GET /api/v1/campaigns-joined` | đăng nhập | — | mảng id chiến dịch tôi đã tham gia | `campaign_join.go` `joinedCampaigns` |
| `GET /api/v1/campaigns/{id}/join` | `campaigns.read` | — | `{status, eligibility, has_publisher, open}` | `campaign_join.go` `campaignJoin` |
| `POST /api/v1/campaigns/{id}/join` | `campaigns.read` | (không body) | như trên, với `status` mới | như trên |
| `GET /api/v1/my-rates` | đăng nhập | — | mức hoa hồng riêng của tôi theo chiến dịch / phân loại | `commission_split.go` `getMyRates` ~738 |
| `GET /api/v1/tracking-links` | `tracking.manage` | — | link tôi đã tạo (`url` dạng `https://go.3rdvn.io.vn/t/<code>`) | `tracking_links.go` ~254 |
| `POST /api/v1/tracking-links` | `tracking.manage` | `{"campaign_id","name"?, "sub1".."sub5"?, "utm_source".."utm_term"?}` | link mới | `tracking_links.go` ~136 |

**Mẫu một phần tử của `GET /campaigns`** (`campaignJSON` + `listCampaigns`, dữ liệu giả):

```json
{
  "id":"44444444-4444-4444-4444-444444444444","tenant_id":"33333333-…","project_id":"55555555-…",
  "name":"Ngân hàng Demo - Vay tín chấp","slug":"DEMO-VAY","status":"active",
  "destination_url":"https://partner.example.com/apply?sub1={member_code}&aff_sub={click_id}",
  "eligibility":"open","conversion_cap":0,
  "commission":{"advertiser":{"model":"fixed","fixed_minor":0},"publisher":{"model":"fixed","fixed_minor":350000}},
  "content":"","participants":12,"position":3,"rating":{"avg":4.5,"count":8},
  "created_at":"2026-10-01T02:00:00Z","starts_at":null,"ends_at":null,
  "offer":{
    "banner_url":"/api/v1/campaign-art/<file>.jpg","thumb_url":"/api/v1/campaign-art/<thumb>.jpg",
    "category":"Khoản vay","badge":"","highlights":["hot"],"effect":"","referral":false,
    "commission_rates":[{"label":"Mọi đơn","channel":"","kind":"fixed","rate_bps":0,"amount_minor":350000,"note":""}]
  }
}
```

Cách đọc mẫu trên:
- `status`: `active` / `paused` / `draft` / `archived`.
- `commission_rates[].kind`:
  - `fixed`: số tiền ở `amount_minor`, đơn vị đồng.
  - `percent`: tỷ lệ ở `rate_bps`, đơn vị 1/100 %. Ví dụ `1200` = 12 %.
- Chiến dịch **Mời CTV** có `offer.referral = true`. Mỗi dòng của nó có thêm `from_minor` / `to_minor`: khoảng giá
  trị đơn giải ngân đầu tiên của người được mời.
- Ảnh (`banner_url`…) là đường dẫn tương đối, ghép với tên miền API. Ảnh công khai, không cần đăng nhập.

**Lỗi khi tham gia chiến dịch** (`campaign_join.go`):

| HTTP | `code` | Khi nào |
|---|---|---|
| 409 | `no_publisher` | Tài khoản chưa có hồ sơ thành viên |
| 409 | `refused` | Bị từ chối hoặc khoá ở chiến dịch này |
| 409 | `closed` | Chiến dịch tạm dừng hoặc hết hạn |
| 404 | `not_found` | Sai id |

**Lỗi khi tạo link:** `409` khi đã có 4 link đang chạy cho cùng chiến dịch (`maxLinksPerCampaign`,
`tracking_links.go`).

### 3.2 Hoa hồng (đơn hàng và hoa hồng từng đơn)

| Method · Path | Quyền | Gửi lên | Trả về | Nguồn |
|---|---|---|---|---|
| `GET /api/v1/conversions` | `conversions.read` | `?limit=N` (tuỳ chọn, ≤ 50, kèm `campaign_name`) | mảng đơn trong phạm vi của tôi | `money_http.go` `listConversions` ~803 |
| `GET /api/v1/conversions/{id}/history` | `conversions.read` (+ hạng mục `doi_soat`) | — | các bước trạng thái của đơn | `status_history.go` ~120 |
| `GET /api/v1/dashboard/overview` | đăng nhập (dữ liệu theo phạm vi) | `?from=YYYY-MM-DD&to=YYYY-MM-DD` | số liệu Tổng quan: hoa hồng, đơn, click | `dashboard_series.go` ~339 |
| `GET /api/v1/dashboard/series` | như trên | như trên | dữ liệu biểu đồ theo ngày / giờ | `dashboard_series.go` |

**Mẫu một đơn** (`listConversions` ~865, dữ liệu giả):

```json
{"id":"66666666-…","campaign_id":"44444444-…","project_id":"55555555-…","publisher_id":"77777777-…",
 "external_order_id":"DEMO-000123","status":"approved",
 "sale_amount":15000000,"advertiser_payout":0,"publisher_commission":350000,"network_revenue":0,
 "created_at":"2026-11-10T03:15:00Z","updated_at":"2026-11-11T08:00:00Z","approved_on":"2026-11-11T08:00:00Z",
 "campaign_name":"Ngân hàng Demo - Vay tín chấp"}
```

Cách đọc mẫu trên:
- `status`: `pending` / `hold` / `approved` / `paid` / `rejected` / `cancelled`.
- `publisher_commission`: hoa hồng của **người nhận đơn**, đơn vị đồng.
- `campaign_name` chỉ có khi gửi `?limit`.

Lưu ý: với thành viên, tiền **chi trả thật** không lấy từ đơn mà lấy theo **kỳ** ở Ví (mục 3.3).
`GET /api/v1/finance/earnings` hiện trả mảng rỗng cho thành viên (`money_http.go` ~906, ghi chú trong code: hoa hồng
thành viên là phần owner nạp theo kỳ).

### 3.3 Ví

| Method · Path | Quyền | Gửi lên | Trả về | Nguồn |
|---|---|---|---|---|
| `GET /api/v1/wallet` | `wallet.withdraw` | — | số dư, các kỳ hoa hồng, lịch sử rút, ngân hàng, thuế | `wallet.go` `getWallet` ~176 |
| `POST /api/v1/wallet/withdraw` | `wallet.withdraw` | `{"amount": 500000}` (đồng) | `201 {"data":{"id":"…"}}` | `wallet.go` `requestWithdraw` ~224 |
| `POST /api/v1/wallet/withdrawals/{id}/cancel` | `wallet.withdraw` | `{"reason":"…"}` | huỷ yêu cầu đang chờ chuyển | `wallet.go` ~314 |

**Mẫu `GET /wallet`** (kiểu `walletBalance`, `walletCreditView`, `walletBank` ở `wallet.go` ~67–150, dữ liệu giả):

```json
{"data":{
  "member":true,
  "balance":{"credited":7950000,"held":2500000,"next_release":"2026-11-18T00:00:00+07:00","pending":500000,
             "withdrawn":1500000,"available":3450000,"received":1500000,"tax_withheld":0},
  "bank":{"bank_name":"Vietcombank","bank_account_number":"••••6789","bank_account_name":"NGUYEN VAN A","ready":true,"kyc_done":true},
  "min_amount":100000,
  "tax_plan":{…},"tax_due":0,
  "credits":[{"id":"…","period":"T11/2026","gross":2500000,"tax":0,"amount":2500000,"note":"","created_at":"2026-11-12T06:20:00Z","release_at":"2026-11-18T00:00:00+07:00"}],
  "withdrawals":[{"id":"…","amount":500000,"tax":0,"net":500000,"status":"pending","bank":"Vietcombank · ••••6789 · NGUYEN VAN A","note":"","requested_at":"2026-11-12T06:20:00Z","decided_at":null}]
}}
```

Cách đọc mẫu trên:
- `available` là số rút được ngay. `held` là phần tạm tính, rút được từ `next_release`.
- Tài khoản không có hồ sơ thành viên thì trả `{"data":{"member":false}}`.
- Thuế TNCN **chưa trừ** vào `amount`. Thuế được giữ lại lúc rút (`tax_plan`, `tax_due`).

**Lỗi khi rút tiền** (`wallet.go` ~224–300):

| HTTP | `code` | `message` (tiếng Việt, hiện thẳng cho người dùng được) |
|---|---|---|
| 403 | `no_member` | tài khoản này không có hồ sơ thành viên |
| 422 | `contract_unsigned` | Bạn cần ký hợp đồng dịch vụ trước khi rút tiền… |
| 422 | `refused` | Chưa định danh / thiếu thông tin ngân hàng / số tiền ≤ 0 / dưới mức tối thiểu / vượt số dư… |

### 3.4 Liên quan khác

| Method · Path | Dùng cho | Nguồn |
|---|---|---|
| `GET /api/v1/tenant/account/referral` | Mời CTV: mã RD, link mời, bảng thưởng | `referral.go` `myReferral` ~234 |
| `GET /api/v1/tenant/account/referral/people` | Danh sách người tôi đã mời (có phân trang phía máy chủ) | `referral_reward.go` ~836 |
| `GET /api/v1/tenant/notifications`, `…/unread` | Hộp thư thông báo | `server.go` route `/notifications` |
| `GET /api/v1/tenant/live` | Luồng SSE "dữ liệu đã đổi", để tải lại danh sách | `live.go` |

### 3.5 Logo, icon, màn chờ (cho app tự build)

`GET /api/v1/brand` — công khai, không cần đăng nhập, cache 5 phút. Mọi URL đều đầy đủ (`https://app.3rdvn.io.vn/...`).
Ảnh lấy theo Cài đặt → Giao diện, nên đổi logo trên web là app nhận được mà không cần build lại. Nguồn: `brand_kit.go`.

```json
{ "data": {
  "version": "a1b2c3d4e5f6",            // đổi khi bất kỳ ảnh/màu nào đổi → app tải lại ảnh
  "name": "3RDHub Vietnam", "short_name": "3RDHub", "tagline": "",
  "colors": { "accent": "", "splash_bg": "#21b8de", "theme": "#07060f" },
  "logo": {
    "full": "…",                         // logo chính (màn đăng nhập)
    "wide": "…", "wide_dark": "…",       // logo ngang trên nền sáng / nền tối
    "mark": "…", "mark_dark": "…",       // logo vuông trên nền sáng / nền tối
    "topbar": "…", "favicon": "…"
  },
  "icon": { "1024": "…/api/v1/pwa/icon-1024.png", "512": "…", "192": "…", "180": "…", "96": "…", "48": "…" },
  "splash": {
    "image": "",                          // "" = dùng icon app
    "background": "#21b8de", "size_percent": 60,
    "rendered": "…/api/v1/pwa/boot-{w}-{h}-{scale}.png"   // màn chờ vẽ sẵn: w,h 200–1400 (point), scale 1–3
  },
  "mascot": { "wave": "…", "wink": "…", "cheer": "…", "check": "…", "cross": "…", "alert": "…", "wait": "…", "typing": "…", "laptop": "…" }
} }
```

- Icon app: `GET /api/v1/pwa/icon-{size}.png`, size bất kỳ 48–1024, PNG vuông. Lúc build (Expo `icon`, `splash`) tải
  bản 1024 về làm file trong dự án; lúc chạy dùng các URL `logo.*` / `mascot.*`.
- Lưu ảnh kèm `version`; mở app gọi lại `/brand`, `version` khác thì tải lại.

---

## 4. Ví dụ gọi từ PWA: đăng nhập → tài khoản → danh sách chiến dịch

Áp dụng khi PWA **chạy cùng tên miền với API** (cách 1 ở mục 1). Đoạn code này viết theo đúng
`frontend/lib/api/client.ts`.

```js
// Đặt trống nếu PWA chạy cùng tên miền; "https://app.3rdvn.io.vn" nếu đã mở CORS (mục 5).
const API = "/api/v1";

async function api(path, { method = "GET", body } = {}) {
  const res = await fetch(API + path, {
    method,
    credentials: "include",                         // gửi và nhận cookie saas_session
    headers: body ? { "content-type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  const json = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new Error(json.error?.message || res.statusText);
    err.status = res.status; err.code = json.error?.code;   // vd 401 "unauthorized" / "session_expired"
    throw err;
  }
  return json.data;                                  // mọi API thành công đều bọc trong {"data": …}
}

// 1) Đăng nhập. Tài khoản giả, thay bằng ô nhập của người dùng.
const login = await api("/auth/login", { method: "POST", body: { email: "ctv.demo@example.com", password: "••••••••" } });
if (login.two_factor) {
  // Tài khoản bật 2FA: hỏi mã 6 số rồi gửi kèm ticket
  await api("/auth/login/2fa", { method: "POST", body: { ticket: login.ticket, code: "123456" } });
}

// 2) Tài khoản và quyền
const me = await api("/auth/me");                    // me.user, me.memberships, me.session
const ctx = await api("/tenant/context");            // ctx.permissions, ctx.role_code, ctx.me (mã RD…)

// 3) Danh sách chiến dịch (cần quyền campaigns.read)
const campaigns = await api("/campaigns");
const mine = await api("/campaigns-membership");     // { "<campaign_id>": "approved" | "pending" | … }
for (const c of campaigns.filter((c) => c.status === "active")) {
  const rate = c.offer.commission_rates[0];
  const label = rate?.kind === "percent"
    ? `${rate.rate_bps / 100}%`
    : new Intl.NumberFormat("vi-VN", { style: "currency", currency: "VND" }).format(rate?.amount_minor ?? 0);
  console.log(c.name, label, mine[c.id] ?? "chưa tham gia");
}

// Đăng xuất
await api("/auth/logout", { method: "POST" });
```

**Nếu PWA ở subdomain khác và dùng Bearer** (cần sửa backend trước, mục 5):

```js
const r = await fetch("https://app.3rdvn.io.vn/api/v1/auth/login", {
  method: "POST",
  headers: { "content-type": "application/json", "X-Client": "zalo" },  // hiện chỉ "zalo" mới được trả token
  body: JSON.stringify({ email: "ctv.demo@example.com", password: "••••••••" }),
});
const { data } = await r.json();          // data.token = "<TOKEN>" (chuỗi bí mật, lưu như mật khẩu)
await fetch("https://app.3rdvn.io.vn/api/v1/campaigns", { headers: { Authorization: `Bearer ${data.token}` } });
```

**Phần nào đã chạy thử:**
- ✅ Gọi `/features`, `/meta`, `/appearance` trả 200.
- ✅ Gọi `/auth/me`, `/tenant/context`, `/campaigns`, `/wallet` khi chưa đăng nhập trả `401 unauthorized` đúng định
  dạng lỗi ở trên.
- ✅ Đăng nhập bằng tài khoản không tồn tại trả `401 invalid credentials`.
- ✅ Preflight CORS từ một tên miền khác bị từ chối (`405`, không có header CORS).
- 📄 Phần đăng nhập thành công, 2FA, `/auth/me`, `/tenant/context`, `/campaigns` có dữ liệu, `/wallet` và rút tiền:
  chỉ xác nhận qua source, vì không có mật khẩu tài khoản để thử. Nên chạy thử trên **UAT** (`uat-app.3rdvn.io.vn`)
  trước khi dùng Prod.

---

## 5. Chỗ còn thiếu, phải sửa backend

| # | Vấn đề | Ảnh hưởng tới PWA | Đề xuất | File cần sửa |
|---|---|---|---|---|
| 1 | **Không có CORS** cho origin khác (chỉ Zalo) | PWA ở subdomain riêng không gọi được API | Thêm danh sách origin cho phép (vd `https://m.3rdvn.io.vn`), trả `Allow-Credentials: true` nếu dùng cookie, `Allow-Headers: Authorization, Content-Type, X-Tenant-ID, X-Client` | `backend/server/zalo_cors.go` (`zaloOrigin`) |
| 2 | **Token Bearer chỉ trả cho `X-Client: zalo`** | PWA khác site không dùng được cookie (`SameSite=Lax`), cần token | Nhận thêm `X-Client: pwa` ở `finishLoginAs`, hoặc thêm `POST /api/v1/auth/token` riêng | `backend/server/auth_http.go` ~80 |
| 3 | **Không có refresh token**; phiên hết khi không hoạt động quá `idle_minutes` | PWA phải đưa người dùng về màn đăng nhập khi gặp `401 session_expired` | Chấp nhận như web PC, hoặc thêm `POST /auth/refresh` | `backend/server/session_policy.go` |
| 4 | **Danh sách không phân trang phía máy chủ** (`/campaigns`, `/conversions`, `/wallet`) | Dữ liệu lớn dần làm chậm trên điện thoại | Thêm `?page`/`?limit`/`?before` cho `/conversions` trước | `backend/server/money_http.go` `listConversions` |
| 5 | **"Hoa hồng theo kỳ"** chỉ có trong `/wallet` (`credits`), **chưa có API riêng** cho màn hoa hồng thành viên | Màn "Hoa hồng của tôi" phải tự tách từ `/wallet` + `/conversions` | Nếu cần màn riêng: `GET /api/v1/my-commission?period=YYYY-MM` gộp đơn đã duyệt + kỳ đã nạp | dữ liệu kỳ: `backend/server/wallet.go` (`wallet_credits`); đơn: `money_http.go` |
| 6 | Web còn gọi `/projects`, `/advertisers`, `/publishers` để lấy **tên**; thành viên thường không có quyền | Gọi từ PWA sẽ nhận `403` | Chỉ gọi khi `ctx.permissions` có quyền tương ứng (web đã sửa ở `frontend/composables/useNetworkNames.ts`, chưa lên Prod) | — |

Các màn **đã có API đầy đủ**, PWA gọi được ngay:
- danh sách chiến dịch, chi tiết, tham gia;
- tạo link;
- danh sách đơn;
- ví: số dư, lịch sử, rút tiền, huỷ rút;
- Mời CTV.

Mình không thấy màn nào ở web PC lấy dữ liệu trực tiếp từ máy chủ lúc dựng trang (server-side render): web là
SPA, mọi dữ liệu đều đi qua `/api/v1`. Phần dựng phía máy chủ duy nhất là thẻ chia sẻ link (SEO,
`frontend/server/plugins/share-meta.ts`). Thẻ này cũng lấy dữ liệu từ API công khai `GET /api/v1/share-meta`.

---

### Đường dẫn file nguồn để đối chiếu

| Nội dung | File |
|---|---|
| Bảng route | `backend/server/server.go` (`Handler`) |
| Đăng nhập, phiên | `backend/server/auth_http.go`, `backend/server/server.go` (`requireSession`, `setSessionCookie`), `backend/server/oauth_http.go` (`startSession`), `backend/server/session_policy.go`, `backend/server/twofactor.go` |
| Đơn vị và quyền | `backend/server/tenant_http.go`, `backend/server/data_scope.go`, `frontend/composables/useAccess.ts` |
| CORS | `backend/server/zalo_cors.go` |
| Chiến dịch | `backend/server/affiliate_http.go`, `backend/server/campaign_join.go`, `backend/server/offer_http.go`, `backend/server/commission_split.go` (`getMyRates`) |
| Link | `backend/server/tracking_links.go` |
| Đơn hàng | `backend/server/money_http.go`, `backend/server/status_history.go` |
| Ví | `backend/server/wallet.go` |
| Định dạng phản hồi | `backend/internal/platform/http/` (`WriteData`, `WriteError`, `Decode`) |
| Cách web gọi API | `frontend/lib/api/client.ts` |
