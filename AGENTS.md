# QUY TẮC BẮT BUỘC — mọi AI làm việc trong repo này phải đọc và làm theo

File này là **nơi duy nhất** giữ quy tắc của chủ sản phẩm (cập nhật 2026-10-31). Claude, Codex, Gemini, Cursor…
đều đọc file này trước khi làm. Ai thêm quy tắc mới thì ghi vào đây, không ghi chỗ khác. Phần "bàn giao 2026-09-28"
phía dưới là ghi chú cũ, nhiều chỗ đã lỗi thời — chỉ phần quy tắc này là hiện hành.

## 1. Phát hành: UAT trước, Prod sau

- **Mọi thay đổi lên UAT trước.** Không bao giờ sửa thẳng Prod.
- **Chỉ lên Prod khi chủ sản phẩm bấm "Áp dụng cho Prod" hoặc nói rõ "đẩy prod".** Câu như "áp dụng luôn", "làm đi"
  không phải lệnh đẩy Prod.
- Hai app phát hành riêng:
  - **HUB** (app.3rdvn.io.vn): `scripts/deploy-uat` → uat-app.3rdvn.io.vn; Prod qua Phát hành (`scripts/promote-uat`).
  - **App Đối soát** (doisoat.3rdvn.io.vn): `scripts/deploy-doisoat-uat` → doisoat.3rdvn.io.vn/uat; Prod qua
    `scripts/promote-doisoat`. Đổi backend dùng chung (lịch chi, hoa hồng…) thì phải đẩy **cả hai**.
- **Mỗi lần đẩy UAT phải có số phiên bản và nội dung thay đổi.** Trước khi chạy deploy, ghi file ghi chú
  `{"notes": ["…", "…"]}` (có thể thêm `"version"`):
  - HUB: `/opt/3rdvn-uat/data/uat-notes.json`
  - Đối soát: `/opt/3rdvn-doisoat/uat-notes.json`
  Deploy tự đặt số `<bản Prod kế tiếp>-uat.<n>` (vd `1.0.3-uat.2`) và hiện trong app (trang Phiên bản, màn "Đã có
  phiên bản mới"). Báo lại cho chủ sản phẩm **số phiên bản UAT** sau mỗi lần đẩy.
- **Xác nhận deploy đã xong thật** (dòng cuối "…now runs <phiên bản> (build …)", api=200 web=200) rồi mới báo
  "đã lên UAT". Deploy chạy nền thì phải chờ xong. Không báo xong khi chưa xong.
- **Nội dung cập nhật cho Prod do chủ sản phẩm duyệt.** Đề xuất, không tự ghi bừa.
- Tính năng mới mà chủ sản phẩm nhìn thấy (HUB) phải có công tắc hạng mục trong `config/release-items.json`.
- Deploy = build + restart + kiểm tra sống, làm trọn một lần; không để service nửa vời.

## 2. An toàn

- Không in ra secret: `.env`, `secrets/*`, token Zalo bot, khóa OA, mật khẩu. Không rotate secret, không đổi mật khẩu.
- Không đụng: `/opt/3rdvn-hub-demo`, nginx site khác, Cloudflare, PM2 legacy, DB legacy.
- Không `git reset --hard`, không `git clean`, không xóa file lạ — working tree cố ý bẩn. Chỉ commit khi được bảo.
- Không ghi trực tiếp vào dữ liệu Prod (Postgres / SQLite) nếu chủ sản phẩm chưa đồng ý; sửa dữ liệu thì đi theo
  bản phát hành (hàm `ensure…` chạy lúc khởi động) hoặc hỏi trước.
- File chủ sản phẩm gửi có thông tin người thật (tên, số tài khoản…): chỉ đọc phần cần, không chép ra nơi khác.
- Không bịa số liệu chiến dịch, sao, lượt tham gia, số tiền.

## 3. Máy và cách chạy

- VPS dùng chung, RAM nhỏ: **mọi build / test / typecheck chạy qua `scripts/heavy`**.
- Test chỉ chạy trên database test: `set -a; . ./.env; set +a; unset DATABASE_URL` rồi `scripts/heavy go test …`.
  Không bao giờ để test thấy `DATABASE_URL` thật. Sửa nhỏ thì chạy test liên quan, không chạy cả bộ (~15 phút).
- Lệnh, kiến trúc, môi trường: xem `CLAUDE.md`.
- Chủ sản phẩm cho phép tự chụp và đẩy code mỗi 5 phút (2026-11-01): `scripts/git-autopush`, cấu hình
  `config/git-autopush.json`, cài bằng `scripts/install-git-autopush`. Timer `3rdvn-git-autopush.timer` dùng repo
  chụp riêng ngoài source để không đổi index hay code AI đang sửa; đẩy vào nhánh riêng, không force-push và không
  triển khai app. Bỏ qua secret, dữ liệu chạy thật, tài liệu khách hàng và file build; lỗi phải ghi trạng thái và thử
  lại ở kỳ tiếp theo. Xem bằng `scripts/git-autopush --status` và journal của `3rdvn-git-autopush.service`.

## 4. Giao diện

- **HUB:** không hiệu ứng tải (spinner, "Đang tải…", thanh chạy trên cùng).
  **App Đối soát thì ngược lại — có hiệu ứng tải kiểu Power BI** (owner, 2026-11-01): thanh vàng chạy dưới thanh công
  cụ (`BiLoadBar`) và khung xám nhấp nháy thay cho bảng / biểu đồ khi chưa có dữ liệu (`BiSkeleton`), không ghi chữ
  "Đang tải…". Thêm chuyển động Power BI: màn mở app có cột vàng + chấm chạy (`BiSplash`, cả sau khi đăng nhập), ô biểu
  đồ hiện dần và cột/thanh mọc lên mỗi lần chuyển trang (CSS cuối `pages/bi.vue`), trang đăng nhập có thẻ trượt vào và
  chấm chạy trên đầu thẻ khi đang đăng nhập (`pages/auth/reconcile.vue`, form có `aria-busy`).
- Xác nhận trong app (`askConfirm` / `askText`), không dùng `window.confirm` / `prompt`.
- Danh sách dài phải phân trang.
- Ô nhập tiền tự thêm dấu chấm khi gõ (`v-money` trong app Đối soát).
- **Mọi danh sách nghiệp vụ (case, conversion, biên bản, tiền về, lệnh chi…) phải bấm vào dòng được để xem chi tiết +
  "Lịch sử xử lý"** (ai làm, lúc nào, ghi chú). Làm tính năng mới thì làm luôn phần này, không chờ nhắc.
- Thiết kế: chủ sản phẩm đã chê nhiều lần khi AI tự đoán — **hỏi ảnh mẫu** trước khi làm giao diện mới.
- **App Đối soát tách hẳn khỏi HUB:** giao diện kiểu Power BI (Fluent, góc vuông, Segoe UI), logo và tên riêng
  "3RDHub Vietnam", phiên bản riêng, thông báo riêng (kind `ds.*`), cài đặt riêng. Không đưa trang / kiểu HUB vào.
- Trả lời chủ sản phẩm bằng tiếng Việt, ngắn, rõ; nói thật chỗ chưa làm / chưa kiểm tra được.

## 5. Nghiệp vụ đã chốt (đừng làm khác)

- Vai trò cố định 8 role, nhánh HOD → AM → TeamLead → thành viên. % hoa hồng từng người đặt ở HUB (Khoán / Chia
  hoa hồng); chiến dịch chi 2 kỳ thì AM/TL chọn kỳ 1 (tuần) và kỳ 2 (T+1) cho cấp dưới, không ai nhận hơn quản lý ở
  bất kỳ kỳ nào.
- Lịch chi (Đối soát → Lịch chi hoa hồng): chi tuần tối đa X% giá trị đơn, phần còn lại chi **sau khi chốt biên bản
  đối soát tháng**.
- Đăng nhập passkey (Face ID / Touch ID / vân tay / Windows Hello) cho app Đối soát (owner, 2026-11-01, "như app bank tự nhận
  diện thiết bị"): `backend/server/passkey.go` (go-webauthn, RP = doisoat.3rdvn.io.vn, khóa thiết bị + bắt buộc xác thực
  sinh trắc, thay cả mật khẩu lẫn 2FA), bật trong Cài đặt → Bảo mật & đăng nhập (nhập lại mật khẩu; nút ở trang đăng nhập chỉ hiện trên máy đã bật), tên/biểu tượng theo thiết bị ở
  `frontend/lib/passkey.ts` (MacBook = Touch ID, iPhone = Face ID trừ dòng có nút Home, Android = vân tay).
- **Đối soát tính phí dịch vụ (hoa hồng thành viên) theo bảng Khoán / Chia hoa hồng hiện tại** (owner, 2026-11-01: "đối soát
  là sẽ lấy phí dịch vụ theo giá trên bảng khoán hoa hồng"): tính lại từng case bằng `orderEarnings`, KHÔNG lấy số
  hoa hồng HUB đã ghi trên case (`earnings`) — số ghi sẵn có thể là giá mặc định cũ hoặc bị phiếu chi khóa.
- Đối soát thành viên (owner, 2026-11-01): Thuế TNCN mặc định **10%** (thành viên "Không trừ thuế" = 0%); lập → chốt →
  chỉ gửi mail khi chủ sản phẩm bấm Gửi mail, không bao giờ tự gửi (`backend/server/member_statements.go`).
- Biên bản đối soát — tên gọi (owner, 2026-11-01): **"Hệ thống ghi nhận"** (số hệ thống tự tính, chỉ tham khảo — không gọi
  "Phải thu") và **"Đối soát chốt"** (số hai bên chốt); tiền đã về gọi "Đã nhận", "Còn phải nhận" = thực nhận sau VAT − đã nhận.
- Biên bản đối soát: **VAT tính trên số đối tác xác nhận**, không tính trên số hệ thống. Có đúng 3 kiểu: Không tính
  VAT; **Số tiền chưa bao gồm VAT** (+ VAT = tổng số tiền); **Số tiền đã bao gồm VAT** (tách thuế VAT ra). Thuế
  5/8/10/15% hoặc tự nhập. **Chênh lệch = số đối tác xác nhận − số hệ thống** (mọi kiểu VAT). "Đã thu" chỉ tính tiền đã ghi
  nhận thật (tiền về / thanh toán), không suy từ trạng thái case ("đã giải ngân" không phải tiền đối tác trả). **Ghi nhận tiền về = "Thực nhận sau VAT" − tiền đã
  ghi nhận trước đó, KHÔNG cộng thêm VAT** (vd đã gồm VAT 10%: xác nhận 8.229.000 → thực nhận 7.480.909); chỉ cần
  nhập mã thanh toán.
- Ngoại lệ đối soát: chuyển kỳ case phải có lý do, có lịch sử và hoàn tác; điều chỉnh ± có lý do. Biên bản đã chốt
  không bị đổi.
- Lệnh chi: Kế toán lập → Giám đốc duyệt (Giám đốc được tự duyệt lệnh mình lập, có ghi lại). File Techcombank theo
  mẫu `Payroll_Mixed` (8 cột), ngân hàng ghi **mã 8 số** theo danh sách `DomesticBeneficiaryBank`.
- Ngày cập nhật của đơn = ngày lên đơn; chỉ đổi khi đơn thật sự thay đổi; lịch sử giữ ở "Lịch sử xử lý".

---

# 3RDVN HUB — bàn giao cho Claude Code

Ngày: 2026-09-28. Người dùng là chủ sản phẩm. Đọc file này rồi làm tiếp trên máy thật. Không đoán, không reset git, không đụng hệ thống khác trên cùng VPS.

## Việc cần làm tiếp

Sản phẩm là **một web affiliate tự host**, không phải SaaS.

Khi vào `https://app.3rdvn.io.vn` phải là app affiliate bình thường. Không đưa người dùng vào control plane, license, API license, instance, channel.

Chủ sản phẩm đã nói rõ:

- Bỏ control / license khỏi trải nghiệm khách.
- Bỏ module UPL và TKTT.
- Không còn chữ PKFinance, PKF, PK, Phú Khang.
- Postgres giữ hoa hồng, đơn, click, báo cáo.
- SQLite giữ phân quyền, role, nội dung chiến dịch, cấu hình lặt vặt.
- Năm giao diện phải khác **bố cục**, không chỉ đổi màu.
- Chiến dịch phải là catalog offer, và trang xem một chiến dịch phải giống bố cục Accesstrade ở dưới.

Ảnh mẫu chủ sản phẩm gửi ngày 2026-09-28:

1. Danh sách: tiêu đề Chiến dịch, pill sắp xếp (Mới nhất / Nhiều người tham gia nhất / Đánh giá cao nhất), lưới thẻ. Mỗi thẻ có ảnh banner, tên, sao, số người tham gia, dòng hoa hồng.
2. Chi tiết trên: banner trái, bên phải tên, hoa hồng, nhà quảng cáo, thời hạn, nút Tạo link ngay, số người tham gia, chu kỳ đối soát, CVR / EPC / tỉ lệ duyệt.
3. Chi tiết dưới: bảng hoa hồng theo phân loại, accordion (Giới thiệu, Chính sách hoa hồng, Điều kiện ghi nhận, Cookies, Lý do hủy, Quy định traffic), thanh dính dưới cùng.

Không copy ảnh VietCredit / Shinhan / Accesstrade vào sản phẩm. Không bịa chiến dịch, sao, hay số người tham gia. Thiếu ảnh thì để ô trống và cho upload. Thiếu đánh giá thì ghi chưa có, không gắn `(0)` giả cho có.

## Hiện trạng thật, chưa xong

Danh sách chiến dịch **chưa giống** ảnh mẫu. Bản đang chạy mới có thẻ chữ, pill sắp xếp, một chiến dịch thật `DEVELOPMENT Spring Offer`, hoa hồng `50.000 đ cố định`, 0 người tham gia, chưa có ảnh. CSS catalog vừa được gắn lại (`frontend/assets/offer-catalog.css`) để thẻ không còn kéo full ngang. Trang chi tiết đã đổi khung nhưng chưa đủ bảng hoa hồng, accordion, banner, thanh dính như ảnh 2–3.

Working tree **đang bẩn**. Mọi sửa gần đây chưa commit. Đừng `git reset`, đừng `git clean`, đừng checkout đè.

## Máy và đường dẫn

| Mục | Giá trị |
| --- | --- |
| VPS | `180.93.32.170` |
| Source đúng | `/opt/3rdvn-affiliate-saas` |
| Public | `https://app.3rdvn.io.vn` |
| Legacy, chỉ đọc | `/opt/3rdvn-hub-demo` |
| Branch | `lifecycle/v1.0.1-real-vps` |
| Commit cuối | `b8a1852` Stop tracking the local rollback binaries |
| API | `127.0.0.1:3410`, systemd `3rdvn-hub-api.service` |
| Nuxt | `127.0.0.1:3420`, systemd `3rdvn-hub-nuxt.service`, `node .output/server/index.mjs` |
| Nginx site | `/etc/nginx/sites-enabled/app.3rdvn.io.vn.conf` |
| Postgres | `DATABASE_URL` trong `/opt/3rdvn-affiliate-saas/.env` |
| SQLite | `/opt/3rdvn-affiliate-saas/data/hub.sqlite` |
| Ảnh thương hiệu | `/opt/3rdvn-affiliate-saas/data/branding/` |

Hai unit systemd là **transient** (`/run/systemd/transient/`). Restart được, nhưng reboot máy là mất unit. Đừng đụng nginx site khác, Cloudflare, PM2 legacy, DB legacy, `.env`, secret.

Sandbox không phải nơi triển khai. Sửa trên VPS, build trên VPS, restart service trên VPS.

## Đăng nhập

Tài khoản đang dùng trên site: `admin@dev.3rdvn.test` (hiển thị North admin). Còn `south-admin@dev.3rdvn.test`, `publisher@dev.3rdvn.test`, `platform@localhost`. Không đổi mật khẩu, không rotate secret. Mật khẩu không ghi trong file này.

## Stack

- API: Go, chi, sqlc, module `github.com/3rdvn/affiliate-saas`. Binary `bin/api`.
- Web: Nuxt 4, Vue, file trong `frontend/`.
- Tiền và sự kiện: Postgres (`campaigns`, `clicks`, `conversions`, `earnings`, `payouts`, …).
- Nội dung và quyền: SQLite, code `backend/server/lite.go`.
- Giao diện cài đặt: bảng Postgres `install_appearance` (migration `migrations/0010_appearance.sql`). Cột thêm tay: `sidebar_mark_url` (logo lúc sidebar thu). Logo lúc bung là `sidebar_logo_url`.

## Việc đã làm trên cây đang bẩn

Chưa commit. File mới đáng chú ý:

- `backend/server/appearance_http.go` — GET/PUT appearance, upload và gỡ ảnh. JPEG nền xám gần trắng được tách nền rồi lưu PNG.
- `backend/server/lite.go` — SQLite: role, permission, `campaign_content`.
- `backend/server/account_http.go`, `member_profile.go` — hồ sơ thành viên, thanh toán, định danh, hợp đồng, đổi mật khẩu, API key.
- `frontend/pages/app/settings/index.vue`, `appearance/`, `brand/` — thương hiệu và chọn UI.
- `frontend/components/layout/SidebarNav.vue`, `UserMenu.vue` — logo bung/thu, menu tài khoản, icon sáng/tối trong menu.
- `frontend/components/ui/Select.vue` — select native, bấm cả ô là mở list.
- `frontend/pages/app/campaigns/index.vue` và `[id].vue` — catalog và trang chi tiết mới, chưa đạt ảnh mẫu.
- `frontend/assets/offer-catalog.css` — style thẻ catalog. Bản build có file `.output/public/_nuxt/offer-catalog.*.css`.
- `frontend/components/affiliate/RecordPage.vue` — prop `market` để trang chiến dịch không hiện bảng quản lý bên dưới.

Nav khách đang thấy: Tổng quan, Chiến dịch, Tạo link, Đơn hàng, Click, Lead, Báo mất đơn, Nhà quảng cáo, Dự án, Thành viên, Hoa hồng, Thanh toán, Thông báo, Giao diện, Phân quyền, Cài đặt.

Route `frontend/pages/app/upl` và `tktt` vẫn còn trong cây. Chủ sản phẩm muốn bỏ. Đừng xóa nhầm dữ liệu đơn hay hoa hồng khi gỡ UI.

`frontend/pages/control/*` và bảng license/instance/release vẫn còn trong repo. Ẩn khỏi app khách. Đừng xóa dữ liệu license nếu chưa được yêu cầu riêng.

## Sidebar logo

- Bung: `sidebar_logo_url`. File đang dùng sau khi tách nền: `/api/v1/brand-assets/sidebar-wide.png`.
- Thu: `sidebar_mark_url`. Chưa có thì lúc đóng sidebar không nhét logo ngang vào ô vuông.
- Có logo thì không hiện chữ tên cạnh logo.
- Upload có nút Gỡ.
- Chủ sản phẩm vẫn chê logo lúc bung lệch và nhỏ. Lần sửa cuối kéo logo lên trên và tăng `max-height` khoảng 108px trong `frontend/public/astra/astra.css` và `frontend/public/themes/hub-themes.css` (mốc `/* sidebar-top */`). Cache CSS `?v=14` trong `frontend/nuxt.config.ts`.

## Build và restart

```bash
cd /opt/3rdvn-affiliate-saas
set -a && source .env && set +a
go build -o bin/api ./backend/cmd/api
systemctl restart 3rdvn-hub-api.service

cd frontend
npm run build
systemctl restart 3rdvn-hub-nuxt.service
```

Sửa CSS public thì tăng query `?v=` trong `nuxt.config.ts` rồi build lại, nếu không trình duyệt giữ bản cũ.

## Cấm

- Không sửa `/opt/3rdvn-hub-demo`.
- Không đổi Cloudflare, nginx site khác, PM2 legacy.
- Không rotate `.env`, auth secret, mật khẩu user.
- Không `git reset --hard`, không xóa file lạ trong working tree.
- Không commit trừ khi chủ sản phẩm bảo.
- Không bịa số liệu chiến dịch.
- Không nhả partner release.

## Cách kiểm tra

Mở `https://app.3rdvn.io.vn/app/campaigns` bằng trình duyệt, tài khoản admin ở trên. So với ba ảnh Accesstrade. Chưa giống thì chưa báo xong.
