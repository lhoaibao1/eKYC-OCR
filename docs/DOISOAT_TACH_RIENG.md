# Tách App Đối soát thành app riêng — spec (2026-11-03)

Trạng thái: **bản đề xuất, chưa làm code**. Chủ sản phẩm duyệt từng giai đoạn; mọi bước lên UAT trước (AGENTS.md §1).

## 1. Quyết định đã chốt (owner, 2026-11-03)

- App Đối soát có **database riêng**, lấy số liệu từ HUB **qua API**, không dùng chung DB, không import code HUB
  ("t đang muốn đối soát nó sẽ là DB riêng luôn và call api số liệu về HUB … không muốn xài chung").
- **Đăng nhập:** gọi API HUB để xác thực người dùng; chỉ những người được cho phép mới vào được.
- **Lịch chi hoa hồng:** HUB giữ dữ liệu (HUB cần nó để tính ngày chi); màn sửa nằm ở Đối soát, sửa qua API.
- **Lệnh chi:** Kế toán lập → Giám đốc duyệt trên Đối soát, xong Đối soát gọi HUB đánh dấu đã chi. HUB giữ ví / số dư.
- **Code:** thư mục riêng `commission/` ở gốc repo, cùng repo (sau này nhấc ra repo riêng được).

## 2. Ranh giới: ai giữ cái gì

| HUB giữ (nguồn sự thật) | Đối soát giữ (DB riêng) |
|---|---|
| Người dùng, mật khẩu, 2FA, vai trò, cây HOD → AM → TL | Phiên đăng nhập Đối soát, passkey (Face ID / vân tay) |
| Case (conversions), chiến dịch, dự án, đối tác | Bản chụp case để đối soát (`hub_cases`), chụp lại khi HUB báo đổi |
| Bảng Khoán / Chia, **cách tính hoa hồng** (`orderEarnings`) | Biên bản đối tác, VAT, ngoại lệ (chuyển kỳ, điều chỉnh ±), file đính kèm |
| Lịch chi hoa hồng (payout plans), ngày chi từng khoản | Tiền về (receipts) và phân bổ, thanh toán đối tác (partner payments) |
| Ví, yêu cầu rút tiền, trạng thái đã chi, cổng payOS | Đối soát nhân sự (member statements) + sửa tay từng case, thuế TNCN |
| Lịch sử gán case (`conversion_assignments` chuyển sang HUB vì gán là đổi case của HUB) | Lệnh chi (payment orders), duyệt 2 bước, file Techcombank |
| | Thông báo `ds.*`, cài đặt Đối soát, giao diện (look), phiên bản |

Nguyên tắc: **tiền thành viên chỉ tính ở HUB**. Đối soát không chép `orderEarnings`; cần số thì hỏi HUB (`/earnings/quote`).
Sửa tay trên đối soát nhân sự (`member_statement_rates`) là dữ liệu của Đối soát, áp lên số HUB trả về.

## 3. Thư mục

```
commission/
  go.mod                  # module riêng, KHÔNG import github.com/3rdvn/affiliate-saas/backend/...
  cmd/doisoat/main.go     # binary Đối soát
  internal/               # handler, store (Postgres riêng), hubclient (gọi API HUB), auth, mail
  migrations/             # schema DB Đối soát
  frontend/               # Nuxt riêng: chuyển từ frontend/components/bi/*, pages/bi.vue, pages/auth/reconcile.vue,
                          #   pages/unc.vue, layouts/bi.vue, lib/bi*.ts, lib/passkey.ts, assets/pbi-feedback.css
  README.md
```

`scripts/check` thêm luật: `commission/` không được import code HUB, HUB không được import `commission/`.
Tên thư mục không được chứa `bin`, `data`, `output`, `dist`, `backup` (git-autopush bỏ các thư mục đó).

## 4. Đăng nhập — chỉ người được cho phép

1. HUB thêm quyền mới **`doisoat.access` — "Vào App Đối soát"** trong trang Phân quyền (cấp theo vai trò hoặc từng
   người). Không ai có sẵn ngoài admin. Quyền nghiệp vụ bên trong giữ như hiện nay (`reconcile.read`,
   `payments.manage`, `settings.manage`, phạm vi dữ liệu).
2. Trang đăng nhập Đối soát gửi email + mật khẩu (+ mã 2FA) cho backend Đối soát → backend gọi
   `POST /internal/doisoat/v1/auth/login` sang HUB. HUB kiểm tra mật khẩu, 2FA, khóa đăng nhập sai (limiter hiện có) và
   **từ chối nếu thiếu `doisoat.access`**. Trả về: user id, tên, email, quyền, phạm vi dữ liệu.
3. Đối soát tự mở phiên của mình (cookie riêng). Mật khẩu không lưu ở Đối soát.
4. Passkey: chỉ thay bước mật khẩu; sau khi xác thực passkey, Đối soát vẫn hỏi HUB `GET /auth/users/{id}` xem người đó
   còn quyền không.
5. Thu hồi quyền có hiệu lực nhanh: Đối soát hỏi lại HUB mỗi 5 phút và trước mọi thao tác ghi tiền; HUB cũng bắn sự kiện
   `user.changed` (mục 6).

## 5. API nội bộ HUB cho Đối soát

- Gốc: `/internal/doisoat/v1/...` trên API HUB. **Không mở ra ngoài:** nginx chặn `/internal/` ở mọi host public;
  Đối soát gọi qua `127.0.0.1`.
- Xác thực máy-với-máy: header `Authorization: Bearer <token>`, mỗi môi trường một token (Prod ↔ Prod, UAT ↔ UAT; UAT
  không bao giờ gọi Prod). Token nằm trong `secrets/`, không in ra.
- Người thao tác: header `X-Acting-User: <hub user id>`. HUB kiểm tra lại quyền + phạm vi của người đó cho từng lệnh và
  ghi lịch sử theo người đó (không tin quyền do Đối soát tự báo).
- Mọi lệnh ghi có `Idempotency-Key`. Gửi lại cùng key → HUB trả kết quả cũ, không làm lần hai.

### Đọc
| Endpoint | Dùng cho |
|---|---|
| `GET /auth/users/{id}` | còn quyền không, quyền, phạm vi |
| `GET /cases?updated_since=&cursor=&limit=` | case approved/paid + chiến dịch, dự án, publisher, số tiền, trạng thái, ngày đơn / ngày duyệt / giải ngân |
| `GET /cases/{id}/history` | Lịch sử xử lý của case (HUB) |
| `GET /catalog` | dự án, chiến dịch, đối tác, trạng thái đơn đã map |
| `GET /members` | thành viên, cây quản lý, cờ "Không trừ thuế" |
| `GET /commission-table`, `GET /commission-people` | bảng Khoán / Chia như hiện nay |
| `POST /earnings/quote {conversion_ids}` | hoa hồng từng người trên từng case theo bảng Khoán hiện tại (`orderEarnings`) |
| `GET /payout-plans` | lịch chi theo dự án / chiến dịch |
| `GET /withdrawals?state=waiting` | yêu cầu rút chờ lập lệnh chi (kèm thông tin ngân hàng — chỉ endpoint này) |

### Lệnh ghi
| Endpoint | Thay cho code hiện tại |
|---|---|
| `POST /cases/{id}/assign {publisher_id, reason}` | `reconcile_assign.go` ghi thẳng `conversions` + `applyOrder` |
| `POST /cases/{id}/approved-at {at, reason}` | `reconcile_conversions.go:245` + `repriceOrder` |
| `POST /cases {…}` | tạo case tay (`createManualCase`) |
| `POST /statements/locked {ref, locked_on, conversion_ids}` / `POST /statements/unlocked {ref}` | `payout_plan_setting.go:76-101` (`UPDATE earnings SET due_on`). HUB lưu ngày chốt vào bảng của nó; `statementRestDue` thôi đọc `finance_statements` |
| `PUT /payout-plans/{project}`, `PUT /payout-plans/campaign/{id}` | sửa lịch chi (HUB giữ, tự tính lại) |
| `POST /withdrawals/reserve {order_ref, ids}` / `POST /withdrawals/release {order_ref}` | thay việc payOS đọc `payment_order_lines` (`payout_gateway.go:321`). Khoản đang giữ: payOS và chi tay đều bỏ qua → **chặn chi hai lần (CODE_REVIEW #3)** |
| `POST /withdrawals/paid {order_ref, ids, paid_on}` | `payPaymentOrder`: HUB đánh dấu đã chi + tất toán ví **trong một transaction** (sửa CODE_REVIEW #1 tại HUB) |

### HUB báo Đối soát (webhook)
`POST <đối soát>/internal/hub/v1/events`, ký HMAC, nội dung chỉ là loại + id: `case.changed`, `pricing.changed`
(thay `notifyPricingChanged`), `member.changed`, `user.changed`, `withdrawal.changed`. Đối soát nhận xong tự gọi API đọc
lại. Ngoài ra Đối soát tự kéo `GET /cases?updated_since=` mỗi 5 phút phòng mất sự kiện.

## 6. DB Đối soát

- Postgres riêng: `doisoat` (Prod), `doisoat_uat` (UAT), cùng máy chủ Postgres, user riêng không có quyền vào DB HUB.
  Tạo DB trên VPS cần chủ sản phẩm đồng ý.
- Bảng chuyển sang: `finance_*`, `partner_payments`, `member_statements*`, `member_statement_rates`, `payment_orders`,
  `payment_order_lines`, passkey, thông báo `ds.*`, cài đặt Đối soát. Khóa ngoại sang `conversions` / `publishers` /
  `withdrawals` đổi thành cột id thường + cột chụp (tên, số tiền) lúc ghi.
- `hub_cases`: bản chụp case. Biên bản đã chốt giữ số tại lúc chốt, không đổi theo HUB.
- File đính kèm: kho file riêng của Đối soát (mã hóa như `filestore.go`, thư mục / bucket riêng).
- Gửi mail đối soát nhân sự: Đối soát cần cấu hình SMTP riêng (xem câu hỏi mở).

## 7. An toàn tiền

- Mỗi ngày Đối soát chạy đối chiếu: lệnh chi đã chi ↔ HUB có ghi đã chi đúng khoản, đúng số; khoản HUB đang giữ ↔ lệnh chi
  còn mở. Lệch thì báo `ds.*` cho admin, không tự sửa.
- Gọi HUB lỗi giữa chừng: lệnh chi giữ trạng thái "đang báo HUB", gửi lại cùng `Idempotency-Key` tới khi HUB xác nhận.
- Hai môi trường không bao giờ gọi chéo (token khác nhau, URL HUB nằm trong cấu hình từng môi trường).

## 8. Lộ trình

| GĐ | Việc | Ước lượng |
|---|---|---|
| 0 | Dọn đường: commit phần sửa của agent rà soát code (khi chủ sản phẩm bảo); chạy script hủy 8 phiếu chi; tìm vì sao HUB chưa tính lại hoa hồng; deploy build từ commit sạch | vài ngày |
| 1 | HUB: quyền `doisoat.access`, API nội bộ (đọc + lệnh ghi + idempotency + giữ chỗ rút tiền + ngày chốt biên bản), webhook. Lên HUB UAT; app Đối soát cũ vẫn chạy như cũ | 1–2 tuần |
| 2 | Dựng `commission/`: backend + DB `doisoat_uat` + đăng nhập qua HUB; chuyển frontend `bi/*` | 1–2 tuần |
| 3 | Chuyển từng màn sang API: chỉ đọc trước → gán case / ngoại lệ → biên bản, tiền về → đối soát nhân sự → lệnh chi cuối. Mỗi bước lên Đối soát UAT để duyệt | 2–3 tuần |
| 4 | Chuyển dữ liệu cũ sang DB Đối soát; đối chiếu tổng tiền trước / sau (vd Nam tháng 8 SFINANCE = 28.593.250) | 2–3 ngày |
| 5 | Lên Prod khi chủ sản phẩm nói "đẩy prod" (đẩy HUB trước, rồi Đối soát). Gỡ route và bảng Đối soát khỏi HUB sau một thời gian chạy ổn | — |

Phát hành: `scripts/deploy-doisoat-uat` / `promote-doisoat` build từ `commission/`; systemd của Đối soát đổi
`DATABASE_URL` sang DB riêng + thêm URL / token HUB. Các unit và nginx doisoat hiện chỉ có trên VPS — đưa vào `deploy/`
trước khi sửa.

## 9. Câu hỏi còn mở

1. ~~Trang Đối soát chỉ xem trong HUB~~ — **giữ lại cho thành viên xem** (owner, 2026-11-03: "tạm thời là vậy chưa có
   phương án vì đang lỡ dở"). Trang này nằm ở HUB, đọc dữ liệu của HUB (`GET /tenant/reconcile`: case đã duyệt + hoa
   hồng đã / chưa chi), không phụ thuộc DB Đối soát. Khi tách: giữ nguyên route, component `BiSlicer` và `lib/bi`
   mà nó dùng ở lại `frontend/` (bản sao cho HUB). Phương án lâu dài để sau.
2. **Mail** đối soát nhân sự: Đối soát dùng SMTP riêng, hay nhờ HUB gửi qua API?
3. **Thông báo:** người dùng HUB có cần thấy thông báo `ds.*` trong HUB không, hay chỉ trong app Đối soát?

## 10. Trạng thái giai đoạn 1 (2026-11-03)

Đã có trong HUB (tắt mặc định, chưa chạy với DB thật):
- `backend/server/internal_doisoat.go`: gốc `/internal/doisoat/v1`, chỉ trả lời khi biến môi trường
  `HUB_INTERNAL_DOISOAT_TOKEN` khác rỗng; chỉ nhận từ loopback và không có header proxy; `Authorization: Bearer`;
  `X-Acting-User` dựng đúng ngữ cảnh người dùng để `s.can` / `s.dataScope` dùng được. Có `GET /ping`,
  `GET /users/{id}/access`, `GET /cases`.
- `backend/server/internal_doisoat_cases.go`: `GET /cases` (phân trang keyset theo `updated_at, id`, `updated_since`,
  chỉ trạng thái approved / paid, không có thông tin ngân hàng hay liên hệ). **Phần SQL chưa chạy lần nào** — thử trên
  UAT trước. `disbursed_at` đang lấy từ `approved_at` giống báo cáo hiện tại.
- Quyền mới `doisoat.access` ("Vào App Đối soát"): chỉ Admin có, hiện trong trang Phân quyền (mục Tài chính).

THỨ TỰ BẮT BUỘC khi bật: (1) thêm `location /internal/ { return 404; }` vào nginx của MỌI host public (app, uat-app,
doisoat) — nginx proxy từ 127.0.0.1 nên kiểm tra loopback một mình không đủ; (2) rồi mới đặt
`HUB_INTERNAL_DOISOAT_TOKEN` (mỗi môi trường một token riêng, để trong `secrets/`, không in ra); (3) thử `GET /ping` và
`/cases` từ chính VPS trên UAT.

Còn lại của giai đoạn 1: các lệnh ghi (gán case, sửa ngày duyệt, chốt biên bản, giữ chỗ / nhả / đánh dấu đã chi yêu cầu
rút), `earnings/quote`, `payout-plans`, `members`, `commission-table`, `catalog`, webhook sự kiện, và `Idempotency-Key`.
