# Macro postback ACCESSTRADE dùng chung

Bộ macro chủ sản phẩm cung cấp ngày 01/10/2026, dùng tham khảo và cấu hình cho các dự án ACCESSTRADE sau này.

| Tham số | Mô tả |
| --- | --- |
| `{transaction_id}` | Mã unique trên hệ thống AccessTrade |
| `{order_id}` | Mã đơn hàng hiển thị trên trang pub |
| `{campaign_id}` | ID của campaign trên hệ thống |
| `{product_id}` | Mã sản phẩm |
| `{quantity}` | Số lượng sản phẩm |
| `{product_category}` | Group commission của sản phẩm |
| `{product_price}` | Giá của một sản phẩm |
| `{reward}` | Hoa hồng nhận được |
| `{sales_time}` | Thời gian phát sinh của đơn hàng |
| `{browser}` | Trình duyệt sử dụng |
| `{conversion_platform}` | Platform sử dụng |
| `{status}` | Status của đơn hàng gồm 3 giá trị: 0: new, 1: approved, 2: rejected |
| `{ip}` | IP phát sinh đơn hàng |
| `{referrer}` | click_referrer |
| `{click_time}` | Thời gian phát sinh click |
| `{is_confirmed}` | Đơn hàng khóa data và được thanh toán: 0: chưa đối soát, 1: đã đối soát |
| `{utm_source}` | Thông tin tùy biến pub truyền vào url trong param utm_source |
| `{utm_campaign}` | Thông tin tùy biến pub truyền vào url trong param utm_campaign |
| `{utm_content}` | Thông tin tùy biến pub truyền vào url trong param utm_content |
| `{utm_medium}` | Thông tin tùy biến pub truyền vào url trong param utm_medium |
| `{customer_type}` | Thuộc tính của khách hàng phụ thuộc theo campaigns |
| `{confirmed_date}` | Kỳ đối soát đến ngày |

`transaction_id` là mã unique; `order_id` là mã hiển thị. `product_price` là giá một sản phẩm, `quantity` là số lượng. `status=1` và `is_confirmed=1` là hai thông tin khác nhau: giữ cả trạng thái và kết quả đối soát. Thư viện này không tự thay cấu hình hoặc link postback của các dự án đang chạy.

Trong **Dự án → Postback → Tham số bổ sung**, có thể thêm/xóa tên tham số và macro tự chọn hoặc chọn **Thêm đủ 22 macro vào postback**. Bấm **Lưu cấu hình postback** để lưu riêng theo dự án và giữ sau khi tải lại. Tối đa 64 tham số bổ sung; tên trùng trong link được ghép một lần, ưu tiên trường hệ thống. Chọn macro trong thư viện chỉ thay bản nháp cho đến khi lưu.
