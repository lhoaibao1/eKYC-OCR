# Đồng bộ API đối tác và map cột báo cáo

Đồng bộ dùng kết nối của nhà quảng cáo. ACCESSTRADE có mẫu giao dịch sẵn; đối tác khác dùng API JSON với đường dẫn giao dịch, tham số truy vấn, đường dẫn danh sách/tổng số bản ghi, phân trang, lọc đúng dự án và gán trường mã đơn/trạng thái/tiền/ngày. Không lấy offer làm đơn. Chưa có tài liệu endpoint thì để cấu hình chưa bật.

- `POST /api/v1/projects/{id}/sync/preview` nhận cấu hình nháp, đọc trang đầu, trả tên trường và mẫu đã che; không lưu cấu hình, đơn hay hoa hồng.
- `GET /api/v1/projects/{id}/sync` trả `{config, connection}`; kết nối chỉ gồm URL, cách xác thực và thông báo đã lưu key. Key chỉ lấy ở backend.
- Ngày bắt đầu và ngày kết thúc (bao gồm cả ngày cuối) theo giờ Việt Nam; ngày kết thúc trống lấy tới hiện tại. Query nhận `{since}`, `{until}` dạng YYYY-MM-DD hoặc DD-MM-YYYY HH:mm:ss khi chọn `query_date_format=dmy_hms`, `{pub_id}`, `{merchant}`, `{page}`, `{limit}`. Phân trang số bắt đầu 1, mặc định 100 bản ghi/trang. Cấu hình phải theo API đối tác; API cursor/POST chưa hỗ trợ.
- API JSON sử dụng khóa object có dấu chấm (`customer.phone`); giữ scalar nguồn trong metadata để map báo cáo. Mã đơn phải duy nhất. Gán trạng thái tường minh; trạng thái chưa gán, tiền sai, thiếu/lặp trang hoặc mã đơn trùng sẽ dừng trước khi nhập. Thời gian có múi giờ theo RFC3339 hoặc Unix milliseconds với `time_format=unix_ms`. Tiền là VND nguyên đồng; số lẻ làm tròn theo quy tắc nhập hiện có, giá trị gốc vẫn giữ trong metadata. Trường tiền bỏ trống ghi 0; nếu API chỉ gửi giá trị đơn ở một số bản ghi, bật `sale_missing_zero` để ghi 0 cho giá trị không gửi. Sai định dạng tiền vẫn báo lỗi. Có thể xác nhận phản hồi thành công bằng `success_field` / `success_value`; HTTP 200 với mã thất bại không được nhập.
- Key được gửi theo cấu hình nhà quảng cáo: query token / X-API-Key / Authorization Token / Bearer. Đường dẫn giao dịch phải cùng host HTTPS đã lưu, không theo redirect.
- `approved` là trạng thái có thể ghi hoa hồng khi khớp Publisher; đối tác mới duyệt, chưa xác nhận thanh toán phải gán `hold`. Không suy đoán ý nghĩa mã trạng thái giữa các đối tác.

**Map cột** tại Dự án → Map cột báo cáo hoặc Cài đặt → Trường báo cáo đơn → chọn chiến dịch. Bên trái là tên trường nguồn đối tác gửi, bên phải là cột hiển thị. Ví dụ URL `phone={customer_phone}` thì map nguồn `phone` vào cột `customer_phone`. API `customer.phone` dùng nguyên đường dẫn. Tên nguồn được tìm từ đơn đã nhập qua API, postback đã nhận và tham số postback cấu hình. Mẫu đã che để kiểm tra. Lưu map áp dụng cả đơn cũ, không sửa số tiền hay trạng thái; cột mới có dữ liệu tự hiện nếu chưa tùy chỉnh danh sách cột.

## Mẫu ACCESSTRADE

Ở **Dự án → Đồng bộ API**, nhập merchant do ACCESSTRADE cung cấp, ngày bắt đầu, tham số chứa mã thành viên và mã click. API key được lấy từ hồ sơ nhà quảng cáo đã cấu hình endpoint HTTPS `api.accesstrade.vn`; không trả key về trình duyệt.

- `GET/PUT /api/v1/projects/{id}/sync`: xem/lưu cấu hình trong SQLite.
- `POST /api/v1/projects/{id}/sync/run`: đồng bộ ngay.
- API chạy lịch mỗi 30 phút cho dự án bật tự đồng bộ. Mỗi dự án phải có đúng một chiến dịch. Ngày bắt đầu để trống lấy 45 ngày gần nhất; đặt ngày cố định nếu cần theo dõi việc đối soát đơn cũ.
- Đơn, số tiền và tham số báo cáo được lưu trong Postgres. Nhập lại cùng khóa chuyển đổi nguồn không tạo bản ghi hoặc hoa hồng trùng. Lượt thủ công và lịch tự động dùng cùng khóa theo dự án.
- Mã thành viên được đối chiếu từ `sub1`… qua mã RD trong SQLite, thành viên và email Publisher cùng tenant. Ví dụ `RD260076_NNF006` đối chiếu mã `RD260076`. Không suy đoán danh tính khi không khớp. Đơn chưa gán vẫn hiện với quản trị có phạm vi toàn đơn vị, không tạo earnings.
- ACCESSTRADE `status=0` → chờ xử lý; `status=2` → từ chối; `status=1, is_confirmed=0` → tạm giữ/chờ đối soát; chỉ `status=1, is_confirmed=1` → duyệt. Đơn đã gán dùng quy tắc hoa hồng, giới hạn và sổ cái hiện có. Đối tác hủy đơn đã duyệt đi qua hoàn hoa hồng. Thay đổi đơn đã chốt cần kiểm tra, không tự sửa sổ cái.
- Ngày phát sinh dùng `transaction_time` và `time_zone` từ đối tác; bản gốc và tham số báo cáo được giữ trong metadata. Tổng nhà quảng cáo tính từ toàn bộ đơn trong phạm vi xem, gồm các trạng thái; không bị giới hạn bởi danh sách 200 đơn gần nhất và không đồng nghĩa với khoản đã thanh toán.
- API dùng `offset` (tăng theo số bản ghi đã đọc), giữ nguyên ID số dài và giãn các trang theo giới hạn 10 yêu cầu/phút. Khóa nguồn là `conversion_id`: `id` và `transaction_id` có thể lặp giữa các chuyển đổi độc lập. Bản ghi mới dùng khóa lưu `at:<conversion_id>`; bản ghi đã nhập được tìm lại bằng metadata để giữ khóa cũ. Báo cáo hiển thị mã đơn và mã chuyển đổi thật của đối tác. Phản hồi thiếu trang hoặc lặp cùng chuyển đổi sẽ dừng trước khi nhập. Danh sách đơn/lead lấy đủ dữ liệu đã nhập, không cắt ở 200 bản ghi khi lọc báo cáo tháng cũ.

Tài liệu chính thức: [API giao dịch](https://developers.accesstrade.vn/api-publisher-vietnamese/lay-danh-sach-giao-dich), [nhận diện đơn đã đối soát](https://help.accesstrade.vn/nhan-dien-don-hang-da-duyet-qua-api/).

Kiểm tra: `go test ./backend/server -run '^TestPartner' -count=1`. Kiểm tra Postgres chỉ chạy khi `TEST_DATABASE_URL` trỏ đến database `*_test` riêng; không dùng database thật.

## HyperLead / SFinance

Theo tài liệu API do chủ sản phẩm cung cấp ngày 2026-10-01:

- API giao dịch: `https://publisher-api.riofintech.net/v1/conversions`; auth `query:token` lấy key đã lưu, username đi qua `publisher_id={pub_id}`. Tài khoản `quytt2003` là Publisher ID, không phải ID số.
- Ngày thực tế API chấp nhận: `date_from={since}`, `date_to={until}`, định dạng `dmy_hms`. Trang `page`, giới hạn `limit`, danh sách `data`, xác nhận root `status=1`.
- SFinance: giao dịch thực tế trả `offer_id=shbfinance`; danh sách offer trả `shbf-2` cho SHB Finance nên không dùng mã catalog đó để lọc báo cáo. Lọc cả query `offer_id=shbfinance` và trường `offer_id` trong từng bản ghi.
- Khóa `transaction_id` (đã kiểm tra duy nhất cả 1.039 bản ghi tháng 8); trạng thái `conversion_status`; số tiền `conversion_sale_amount` (có thể không gửi), payout `conversion_publisher_payout`; thời gian `conversion_time` là Unix milliseconds.
- `pending` → pending; `rejected` → rejected; `approved` → hold vì tài liệu chỉ xác nhận duyệt, không xác nhận đã đối soát/thanh toán. Giữ nguyên trạng thái HyperLead trong cột trạng thái phía đối tác. Không tự ghi hoa hồng khi chưa có Publisher hoặc xác nhận thanh toán.
- Map báo cáo SFinance: `conversion_sale_amount` → `amount`, `conversion_status` → `partner_status`, `status_message` → `reason`, `aff_sub1` → `sub_id`, `conversion_time` → `lead_time`. Các trường nguồn khác vẫn được giữ để map thêm.
- Khoảng yêu cầu hiện tại: 2026-08-01 tới hết 2026-08-31; có 1.039 chuyển đổi, 87 approved, 108 pending, 844 rejected. Số lượng là kết quả API thực tế, không phải dữ liệu mẫu.
