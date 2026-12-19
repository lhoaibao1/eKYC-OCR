# Bàn giao: module eKYC chạy riêng (UAT) trên máy Admin

Ngày 2026-12-19. Chạy trên máy Admin (180.93.195.224), tách hẳn khỏi HUB UAT, Admin và Partner.

## Là gì
Cùng mã nguồn HUB nhưng chạy ở vai trò `HUB_ROLE=ekyc` (backend/server/ekyc_app.go): API chỉ trả lời các đường của
trang eKYC (`/api/v1/ekyc/*`, giao diện thương hiệu, tỉnh/phường, cấu hình tính năng). Mọi đường khác trả 404 (đăng nhập,
ví, đơn hàng, quản trị…). Không chạy job nền, không gửi gì ra ngoài.

| | |
|---|---|
| Thư mục | `/opt/3rdvn-ekyc-uat` (người dùng hệ thống `ekyc_uat`) |
| API | `127.0.0.1:3981` — dịch vụ `3rdvn-ekyc-uat-api` |
| Web | `127.0.0.1:3982` — dịch vụ `3rdvn-ekyc-uat-web` |
| nginx | `/etc/nginx/sites-enabled/ekyc-uat.conf` (server_name `ekyc-uat.3rdvn.io.vn`, cổng 127.0.0.1:8080 như các UAT khác) |
| Cơ sở dữ liệu | PostgreSQL `ekyc_uat` (chỉ cấu trúc bảng, không có dữ liệu thành viên) + SQLite `data/hub.sqlite` |
| Ảnh giấy tờ | `data/kyc/` (mã hóa), chỉ của người dùng thử |
| Người dùng thử | `nguoi.thu@ekyc-uat.invalid` (id trong `.env`, khóa `HUB_EKYC_TEST_USER`) |

Không có dữ liệu thật: không chép thành viên, CCCD hay ảnh nào từ HUB.

## Dùng thử
Đường thử có khóa, chỉ bật ở vai trò ekyc, header `X-Test-Token` (giá trị trong `/opt/3rdvn-ekyc-uat/TEST-TOKEN`, chỉ root đọc):

```bash
TOK=$(cat /opt/3rdvn-ekyc-uat/TEST-TOKEN); H="Host: ekyc-uat.3rdvn.io.vn"
curl -s -X POST -H "X-Test-Token: $TOK" -H "$H" http://127.0.0.1:3981/api/v1/ekyc/test/link      # link dùng một lần (30 phút); {"phone":true} cho link điện thoại
curl -s        -H "X-Test-Token: $TOK" -H "$H" http://127.0.0.1:3981/api/v1/ekyc/test/results   # trạng thái hồ sơ (không kèm ảnh)
curl -s -X POST -H "X-Test-Token: $TOK" -H "$H" http://127.0.0.1:3981/api/v1/ekyc/test/reset     # xóa hồ sơ để thử lại
```
Mở link trả về (dạng `https://ekyc-uat.3rdvn.io.vn/ekyc?token=…`) trên trình duyệt. Link chỉ mở được một lần.
Kiểm tra trọn luồng bằng script: `python3 -I /root/shadow-build/ekyc-smoke.py` (link → mở → hỏi mặt → gửi → kết quả → xóa).

## Còn thiếu từ phía chủ
Tên miền `ekyc-uat.3rdvn.io.vn` chưa trỏ về máy này (Cloudflare). Có thể dùng tên khác, chỉ cần sửa `server_name` trong
`ekyc-uat.conf` và `BASE_URL` / `PUBLIC_APP_URL` trong `/opt/3rdvn-ekyc-uat/.env`, rồi khởi động lại API.
Khi chưa có tên miền: `ssh -L 18080:127.0.0.1:8080 root@<máy Admin>` rồi mở trình duyệt với tên miền ánh xạ về cổng đó.

## Cập nhật bản mới
Dựng `bin/api` từ cây HUB (`scripts/heavy go build -o … ./backend/cmd/api`), chép vào `/opt/3rdvn-ekyc-uat/bin/api`, khởi động lại
`3rdvn-ekyc-uat-api`. Web: chép bản dựng web HUB vào `/opt/3rdvn-ekyc-uat/web` rồi khởi động lại `3rdvn-ekyc-uat-web`.
Lưu ý: bản web hiện là bản HUB UAT lúc 2026-12-19; một lời gọi `/api/v1/app/release` trả 404 (vô hại).
