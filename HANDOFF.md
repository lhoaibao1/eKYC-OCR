# Bàn giao — rà soát code + sửa 4 mục (2026-11-02)

Đọc `AGENTS.md` (mục "QUY TẮC BẮT BUỘC") và `CLAUDE.md` trước. Nhánh: `lifecycle/v1.0.1-real-vps`. **Chưa commit gì** — mọi thay đổi dưới đây đang nằm trong working tree trên VPS.

## 1. Đã làm

### Rà soát toàn bộ (chỉ đọc)
Báo cáo đầy đủ: `CODE_REVIEW.md` (6 nhóm: kiến trúc, bảo mật, lỗi logic, hiệu năng, test, vận hành; top 10; lộ trình nhanh/trung/dài hạn). Các phát hiện Nghiêm trọng/Cao đã được mở file gốc xác nhận.

### Đã sửa (mục 4, 5, 6, 7 trong top 10)
| Mục | Thay đổi | File |
|---|---|---|
| 4. Cổng payOS | Ghi `gateway_reference` lỗi thì dừng + nhả claim về `failed` (trước: nuốt lỗi). `Status` từ chối reference rỗng và chỉ nhận kết quả có `ReferenceId` đúng. "Không thấy lệnh" chờ **24 giờ** (trước 30 phút) mới `failed` | `backend/server/payout_gateway.go` |
| 5. Đăng nhập | Limiter: 40 lần/10 phút theo IP, 10 lần/15 phút theo email (429). `windowLimiter` khi đầy chỉ xoá key nhàn rỗi >1 giờ, không xoá hết | `auth_http.go`, `signup_http.go` |
| 6. Kiểm tra trước deploy | `scripts/check` (`--quick` / mặc định / `--test`); `scripts/deploy-uat` gọi `scripts/check --quick`; workflow `.github/workflows/ci.yml` (chưa chạy trên GitHub) | `scripts/`, `.github/` |
| 7. Goroutine nền | `safe_go.go`: `recoverPanic`, `goSafe`, `Supervise` (panic → log stack, chạy lại sau 10 giây). Mọi vòng nền trong `cmd/api/main.go` qua `Supervise`; các `go func()` nghiệp vụ, vòng sync đối tác, Zalo bot đã bọc | `safe_go.go`, `main.go`, `notify.go`, `money_http.go`, … |

Test mới: `backend/server/safe_go_test.go` (Supervise, goSafe, limiter) — đã chạy qua `scripts/heavy`, pass. `go vet` sạch. Phần payOS chưa có test (chưa có sender giả).

`config/release.json` đã bị sửa từ trước phiên này, không phải do mình.

### Đã lên UAT
- `scripts/deploy-uat` xong: **2.1.14-uat.1** (build b5265bd5), api=200 web=200.
- Ghi chú phiên bản (chờ chủ sản phẩm duyệt) ở `/opt/3rdvn-uat/data/uat-notes.json`.
- **Chưa đẩy Prod.** Chỉ chủ sản phẩm bấm "Áp dụng cho Prod" ở `uat-app.3rdvn.io.vn/phat-hanh`.

## 2. Việc đang chờ

1. Chủ sản phẩm test UAT: đăng nhập sai >10 lần cùng email phải bị chặn; đăng nhập thường vẫn vào được. UAT không có mạng ra ngoài nên **payOS không test được ở UAT**.
2. Duyệt nội dung cập nhật rồi tự quyết định đẩy Prod.
3. Commit — chỉ khi được bảo (quy tắc AGENTS.md §2). File mới chưa tracked: `CODE_REVIEW.md`, `HANDOFF.md`, `backend/server/safe_go.go`, `backend/server/safe_go_test.go`, `scripts/check`, `.github/`.
4. Chuyển máy: working tree chưa commit nên **kiểm tra `scripts/git-autopush --status`** xem đã đẩy chưa; nếu không chắc, lấy thay đổi thẳng trên VPS (`git diff` + các file untracked ở trên). Đừng `git reset --hard` / `git clean` (AGENTS.md §2).

## 3. Chưa làm (còn lại từ top 10 / lộ trình)

Theo thứ tự ưu tiên của `CODE_REVIEW.md`:
- **#1** `payPaymentOrder` không nguyên tử (`payment_orders.go:525-556`): gói đổi trạng thái + settle + đóng `open` trong một transaction, `context.WithoutCancel`, cho chạy lại lệnh `paid` còn dòng `open`. Chưa động vì là luồng tiền, nên có test đi kèm.
- **#2** Ghi chéo Postgres → SQLite bị `_ =` nuốt (`signup_http.go:681-705`, `campaign_remove.go`, `member_delete.go`): hàm service trả lỗi thật + job đối soát.
- **#3** Chi hai lần giữa cổng payOS và lệnh chi/chi tay: dùng chung advisory lock `wallet:<publisher>` hoặc `FOR UPDATE`. Cũng chưa giữ cùng idempotency key khi gửi lại (mục 4 mới xử lý một phần).
- **#8, #9** Hiệu năng: vòng `live` 3 giây quét toàn bảng (`live.go`), dashboard người dùng thường tải toàn bộ rồi lọc bằng Go (`surface_http.go:463-500`), thiếu index (`conversions(tenant_id, updated_at)`, `ledger_entries(conversion_id)`, `clicks(...)`…).
- **#10** Vận hành: service chạy root, nginx thiếu HSTS/CSP/`limit_req`, backup chưa restore thử + `data/kyc/key` không nằm trong backup.
- Quyết định mở: khoản rút kẹt `processing` (payOS "không thấy lệnh") nay không huỷ được trong 24 giờ — có muốn nút xử lý tay cho admin không?
- `go.mod` chưa `tidy` (`scripts/check` chỉ cảnh báo); `govulncheck` / `npm audit` chưa chạy.

## 4. Lưu ý khi làm tiếp

- Build/test/typecheck luôn qua `scripts/heavy`. Test chỉ trên DB `_test`: `set -a; . ./.env; set +a; unset DATABASE_URL`. Đừng in secret.
- Mỗi lần đẩy UAT phải có `uat-notes.json` trước, rồi `scripts/deploy-uat`, đợi dòng "UAT now runs …" và api=200 web=200 mới báo xong; báo số phiên bản UAT.
- Mục "cần xác minh" trong `CODE_REVIEW.md` chưa được chứng minh: hành vi SDK payOS với `ReferenceId` rỗng, định dạng `period` thật trong báo cáo TNCN, repo autopush có private không, prod có đặt `PublicURL`, có chạy nhiều instance cùng lúc không.
- File tạm do subagent bảo mật tạo ngoài repo: `/tmp/claude-0/h.txt` (xoá được).
