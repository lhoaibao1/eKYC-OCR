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
