# Đối soát — UAT, 2026-10-30

## Phạm vi giao diện

- Trong HUB: **Tài chính → Đối soát** (`/doi-soat`), chỉ đọc lead đã duyệt và hoa hồng đã/chưa thanh toán. Bảng không xuống dòng; trên điện thoại cuộn ngang để xem các cột.
- Cổng báo cáo: `https://doisoat.3rdvn.io.vn/uat` vào môi trường UAT, đăng nhập tại `/auth/reconcile`, báo cáo tại `/bi`. Trang đăng nhập dùng tài khoản HUB và giữ luồng xác thực hai bước hiện có.
- Bộ lọc kiểu Power BI dùng `BiSlicer.vue`: tìm kiếm không phân biệt dấu, checkbox nhiều lựa chọn, chọn tất cả và xóa bộ lọc. Tháng bắt đầu/kết thúc chọn một giá trị.

## Quyền truy cập

`reconcile.read` nằm trong nhóm **Tài chính**, tên hiển thị **Xem Đối soát (lead đã duyệt và thanh toán hoa hồng)**. Cấp theo vai trò hoặc từng thành viên trong trang Phân quyền. Admin có quyền mặc định; các vai trò khác cần được cấp. Thiết lập cũ `reconcile_open` không còn mở quyền truy cập.

API kiểm tra quyền độc lập với giao diện và giữ phạm vi dữ liệu hiện có. Người dùng chỉ xem phần hoa hồng của mình trên các lead thuộc phạm vi được phép. Quyền đọc không cho phép ghi nhận thanh toán. Các trang nghiệp vụ trên cổng báo cáo chỉ hiện khi API trả `can_manage`, theo quyền quản lý thanh toán sẵn có.

## Ý nghĩa dữ liệu

Chỉ lấy chuyển đổi có trạng thái `approved` hoặc `paid`. Giao diện mặc định **Tất cả thời gian** (`period=all`); có thể chuyển sang khoảng tháng duyệt (tối đa 12 tháng mỗi khoảng). `earnings.status = settled` là hoa hồng đã được thanh toán qua luồng payout. Không suy trạng thái chi hoa hồng từ việc nhà quảng cáo đã thanh toán đơn.

`commission_state`: `none` (không phát sinh), `unpaid`, `partial`, `paid`. Tiền chưa thanh toán là phần chênh lệch không âm giữa tổng hoa hồng và phần đã thanh toán.

## Danh mục dự án và xuất báo cáo

Danh mục lấy từ `projects` trong tenant và theo phạm vi được phép, độc lập với lead đã duyệt. Dự án chưa có chiến dịch, dự án ngừng hoạt động hoặc có 0 lead đã duyệt vẫn có tên trong bộ lọc và bảng tổng hợp. Số lượng đếm theo các lead người xem được phép truy cập. Lọc chéo chỉ cập nhật số đếm, không xóa tên dự án. Khi đổi kỳ, giữ dữ liệu cũ kèm thông báo đang tải; khóa xuất cho đến khi có dữ liệu kỳ mới. Làm mới mỗi phút và khi quay lại cửa sổ.

`POST /tenant/reconcile/export` nhận danh sách ID lead và dự án được chọn, đọc lại dữ liệu qua cùng hàm kiểm tra RBAC/phạm vi; không nhận số tiền từ trình duyệt. File có bốn sheet: **Tong quan**, **Theo du an** (gồm dự án 0 lead), **Theo thanh vien**, **Chi tiet lead**. Ghi kỳ, thời điểm xuất, bộ lọc, tổng tiền và chi tiết; tiền là ô số. Cột tiền đối tác chỉ dành cho phạm vi quản trị như API đọc.

## Kiểm chứng và triển khai

- Go: `TestReconcileCommissionPaymentStates` và `TestReconcileReadPermissionScopeAndApprovedOnly` chạy trên database test riêng; kiểm tra quyền vai trò/cá nhân, phạm vi, trạng thái, API ghi, giới hạn tháng, danh mục dự án trống, tất cả lịch sử và bốn sheet của file xuất (không lọt ID ngoài phạm vi).
- Playwright trên bản UAT: desktop 1440px và mobile 390px; bảng, bộ lọc/tìm kiếm, thu hồi quyền, đăng nhập bằng mật khẩu/2FA và đăng xuất. Dữ liệu trong kiểm thử trình duyệt là fixture, không phải số liệu kinh doanh.
- Đã build API và Nuxt, khởi động lại riêng `3rdvn-uat-api.service` và `3rdvn-uat-web.service`. Build UAT: `03a121bd-5a97-4d1a-887c-59aff4e7c834`.
- Không triển khai Prod trong đợt này.

## Sửa TINVAY và cấu hình trạng thái, 2026-10-30

- Bộ lọc chiến dịch dùng danh mục `campaigns` riêng, không dựng từ các lead đã được duyệt. TINVAY và các chiến dịch 0 lead luôn có tên trong phạm vi được phép.
- Lưu map dự án hoặc Cài đặt → Trạng thái đơn áp dụng đồng bộ lên đơn đã lưu, trả `application` (updated/unchanged/blocked/failed/details). Không cần chờ hoặc gọi lại API đối tác. UI hiển thị kết quả áp dụng và làm mới các báo cáo liên quan.
- Các trạng thái tiền đi qua `applyOrder` và cấu hình `auto_earnings` hiện có; chạy lại không nhân đôi hoa hồng. Đơn đã duyệt/đã thanh toán không bị đổi cách tính tiền do cấu hình: trả số bị chặn và lý do. Chỉ đổi tên nghiệp vụ trên một đơn đã trả vẫn giữ trạng thái tiền `paid`.
- ACCESSTRADE giữ trạng thái đối tác ban đầu trong metadata trước khi chuẩn hóa, để lần áp dụng map sau đọc đúng giá trị gốc. Phân giải trạng thái hỗ trợ `status_is_confirmed`, nhóm + trạng thái, trạng thái đơn và mã nghiệp vụ đã lưu.
- Đối soát và Excel dùng tên trạng thái nghiệp vụ hiện cấu hình; badge trên web dùng màu tương ứng. TINVAY dùng ngày đơn theo `order_date` trong cấu hình dự án khi chia kỳ đối soát.
- Dữ liệu thật UAT: đã áp dụng lại TINVAY từ `hold/da_duyet` sang `approved/da_giai_ngan` cho 141 lead (139 đã khớp thành viên), không lỗi, không tạo khoản chi/earnings mới vì tự ghi hoa hồng đang tắt. Theo tháng đơn: 8/2026 có 11, 9/2026 có 101, 10/2026 có 29. Không sửa cấu hình hoặc dữ liệu Prod.
- Có bản sao riêng của Postgres/SQLite UAT trước khi áp dụng, trong thư mục rollback của UAT. Kiểm thử DB riêng bao gồm lưu map/cài đặt, duyệt offline, chiến dịch paused, lead chưa gán, đơn đã chi, chống ghi trùng, tên/màu trạng thái trong report và catalogue TINVAY 0 lead. Kiểm thử trình duyệt dùng fixture; kiểm tra dữ liệu thật qua replay và truy vấn chỉ đọc.

## Nghiệp vụ kế toán bổ sung

- Mọi select trên cổng báo cáo dùng `BiSlicer`/`BiSelect`: giao diện phẳng, tìm kiếm, chọn một/nhiều và xóa lựa chọn. Trang kế toán có bộ lọc riêng; không hiển thị bộ lọc báo cáo không tác động đến trang đó. Làm mới tải lại cả dữ liệu kế toán đang mở.
- Biên bản: phân trang API 25/50/100/200 dòng, tìm mã/tên Publisher, lọc chiến dịch và tình trạng gán; số đếm/tổng tiền của toàn bộ kết quả. Xuất tất cả case khớp bộ lọc qua endpoint riêng, không chỉ trang đang xem. Bản nháp có nút cập nhật lại case của kỳ; bản chốt không được sửa hoặc làm mới snapshot. Khoảng ngày dùng cùng cơ sở `order_date` như đối soát.
- VAT: `0022_finance_vat.sql` thêm chế độ không VAT / cộng VAT / số xác nhận đã gồm VAT và thuế suất bps trên biên bản; làm tròn đồng bằng số nguyên. Hồ sơ cũ giữ VAT 0. Khoản tiền về ghi phần VAT riêng; chỉ phần không VAT được phân bổ vào case, kể cả khi phân bổ tiếp. Không tự chọn thuế suất cho người dùng.
- Trang **Thuế & hóa đơn**: VAT theo kỳ biên bản, VAT trong khoản tiền về theo ngày nhận; TNCN theo bảng hoa hồng đã nạp (`wallet_credits`) tách khỏi TNCN thực khấu trừ ở yêu cầu rút đã chi. Ngày chi của lệnh ngân hàng (`paid_on`) được ưu tiên, giao dịch khác dùng `decided_at`. Không cộng hai số TNCN để tránh trùng. Có xuất bảng VAT/TNCN và phân trang.
- Quyền `reconcile.assign` (**Gán Publisher trên Đối soát**) trong Tài chính; mặc định Admin. Người có phạm vi toàn đơn vị và quyền đọc/gán được chọn case chưa gán, chọn Publisher rồi xác nhận. API cập nhật cùng dòng `conversions` với HUB, trong transaction; kiểm tra tenant, Publisher đang hoạt động, trạng thái, ghi sổ; từ chối đổi chủ case đã có Publisher hoặc đã thanh toán. Một xung đột hủy cả lượt gán. Giữ ngày duyệt gốc, áp dụng luồng hoa hồng/`auto_earnings` hiện có và ngày đến hạn tương ứng, không tạo khoản chi tự động. Có audit.
- Kiểm thử trên DB test riêng: phân trang đủ 122 case, Excel toàn bộ case, VAT và budget phân bổ, TNCN theo đúng ngày ngân hàng, khóa biên bản, quyền đọc/gán, gán trùng và rollback khi xung đột. Trình duyệt dùng fixture 123 case để kiểm tra trang cuối/số dòng/xuất đủ, select, xóa lựa chọn, trang thuế và xác nhận gán Publisher. Không gán Publisher hoặc tạo chứng từ thật khi kiểm thử.

## Rà soát nghiệp vụ và trải nghiệm — UAT, 30/10/2026

Build `becbc07c-8a42-4b39-9c78-5f24d773de96`.

- Biên bản mở trong màn làm việc riêng, mặc định danh sách case; tách tab xác nhận/VAT và chứng từ. Có lọc danh sách biên bản, phân trang và cảnh báo số lượng/tổng phải thu của nguồn khác snapshot. Thanh phân trang case nằm trong vùng nhìn ở desktop 1600×1100 và 1280×900.
- Xóa số đối tác xác nhận hoặc tiền hóa đơn gửi `null` và thực sự xóa ở DB; bỏ qua trường vẫn giữ số cũ. Kiểm tra số nguyên đồng, giới hạn tiền, tổng gồm VAT; xác nhận/chốt đòi giải trình nếu tiền hóa đơn khác tổng tính toán.
- Biên bản và cài đặt giữ nội dung chưa lưu khi query nền cập nhật. Cảnh báo khi rời màn hình hoặc đóng tab. Biên bản dùng `expected_updated_at` và khóa dòng để trả 409 nếu bản đã thay đổi, giữ bản đang nhập để người dùng đối chiếu và nạp lại.
- Tiền về mặc định là danh sách có tìm kiếm, lọc tình trạng phân bổ, phân trang; biểu mẫu mở bằng nút Ghi nhận tiền về. Nút Xem case truy vết khoản tiền đến từng phân bổ thật, tìm kiếm và xuất toàn bộ phân bổ đã lọc. API GET `/tenant/finance/receipts/{id}/allocations` kiểm tra quyền nghiệp vụ và tenant.
- Case legacy trạng thái `paid` được coi đã thu đủ trong chi tiết/tổng biên bản, giống báo cáo Đối soát. Cả ghi thu trực tiếp và phân bổ từ khoản tiền về chặn thu vượt phần còn lại, kể cả case có phải thu bằng 0; lỗi không để lại khoản tiền về dở dang.
- Người được chỉ định lập/duyệt lệnh chi thấy trang Lệnh chi khi có quyền đọc cổng, không cần mở quyền xem tiền đối tác. API báo `can_make_orders`/`can_approve_orders`; gỡ chỉ định sẽ thu quyền tương ứng. Trang cài đặt cần quyền quản lý cài đặt.
- Thuế có lọc VAT theo đối tác/hóa đơn/trạng thái và xuất trạng thái tiếng Việt. Tổng VAT xác nhận chỉ cộng bản đã xác nhận/chốt; nháp/đã gửi vẫn hiện ở bảng. Kỳ VAT là kỳ biên bản, tiền VAT đã nhận theo ngày nhận. Lỗi tải không hiển thị các số 0 hoặc cho xuất dữ liệu cũ như đã tải thành công.
- Kiểm thử API trên DB test riêng: nullable/omitted money, lưu đè 409, VAT, phân trang/xuất đầy đủ, legacy paid, rollback phân bổ, truy vết khoản tiền, quyền maker và thu hồi, TNCN, ngày ngân hàng và khóa biên bản. Kiểm thử browser fixture: 123 case, draft khi refresh/chuyển trang, xung đột, xóa tiền, truy vết/xuất phân bổ, trạng thái lỗi bảng thuế, menu maker, select thống nhất. Luồng báo cáo chỉ đọc kiểm tra desktop/mobile, login/2FA và thiếu quyền.
- Không tạo khoản thu hay gán Publisher thật khi kiểm thử. Đọc đối chiếu trước/sau triển khai: biên bản 9/2026 vẫn 111 case, 28.871.500 đ; TINVAY vẫn 141 case hợp lệ. Không triển khai Prod.
