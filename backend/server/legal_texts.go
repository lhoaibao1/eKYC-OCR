package server

// Điều khoản sử dụng và Chính sách bảo vệ dữ liệu cá nhân (owner, 2026-11-14: "Làm lại Điều khoản, Bảo vệ dữ liệu
// cá nhân đi. Tìm hiểu luật và làm cho đàng hoàng"). Written against the law in force on that day:
//   - Luật Bảo vệ dữ liệu cá nhân số 91/2025/QH15 (from 01/01/2026) and Nghị định 356/2025/NĐ-CP (replaces
//     Nghị định 13/2023): consent per purpose, never by default; sensitive data named as such; the data subject's
//     rights with Điều 5 NĐ 356 deadlines; breach notice within 72 hours;
//   - Luật Thương mại điện tử số 122/2025/QH15 (from 01/07/2026): an affiliate service provider verifies the
//     identity of its affiliates and blocks links to unlawful goods/services; affiliates take such links down;
//   - Bộ luật Dân sự 2015, Luật Giao dịch điện tử 2023, Luật Quảng cáo, Luật Kế toán, tax law on withholding.
// The texts describe what HUB really does (eKYC with face photos, bank details, clicks with IP, leads of the
// customers members refer, Cloudflare/Google/Microsoft/Zalo/AI providers, RustFS storage, backups, logs) — keep them
// true when features change. Variables: {{thuong_hieu}}, {{doanh_nghiep}}, {{lien_he}}. The renderer
// (components/legal/LegalDocument.vue) knows "## " / "### " headings, "- " bullets and blank-line paragraphs.
// Saved pages are capped at 30000 characters (putLegalSettings), so each text stays under that.

const legalUpdated = "14/11/2026"

const privacyText = `Chính sách này cho biết {{thuong_hieu}} thu thập dữ liệu cá nhân nào, dùng vào việc gì, chia sẻ cho ai, lưu bao lâu, bảo vệ thế nào và bạn có những quyền gì. Chính sách được xây dựng theo Luật Bảo vệ dữ liệu cá nhân số 91/2025/QH15, Nghị định 356/2025/NĐ-CP và các văn bản liên quan.

Vui lòng đọc kỹ. Bạn có quyền không đồng ý; khi đó một số tính năng cần dữ liệu tương ứng sẽ không dùng được (ví dụ: chưa định danh thì chưa rút được tiền).

## 1. Bên kiểm soát và xử lý dữ liệu
{{doanh_nghiep}}

Trong Chính sách này, "chúng tôi" là đơn vị nêu trên, vận hành nền tảng tiếp thị liên kết {{thuong_hieu}} (ứng dụng web, ứng dụng trên điện thoại, các trang định danh, ký hợp đồng và đối soát đi kèm). "Bạn" là người dùng có tài khoản; mục 9 dành riêng cho khách hàng được người dùng giới thiệu.

## 2. Dữ liệu chúng tôi thu thập
### 2.1 Khi bạn đăng ký và đăng nhập
- Họ tên, email, số điện thoại, mã giới thiệu của người mời (nếu có).
- Mật khẩu: chỉ lưu dạng băm một chiều, không ai đọc được, kể cả chúng tôi. Mã xác thực hai lớp (nếu bạn bật).
- Khi đăng nhập bằng Google hoặc Microsoft: email, tên hiển thị và mã tài khoản do Google/Microsoft cung cấp. Khi liên kết Zalo: mã người dùng Zalo và tên hiển thị. Chúng tôi không nhận mật khẩu của các tài khoản này.
- Ảnh đại diện nếu bạn tự tải lên.

### 2.2 Khi bạn định danh (eKYC) — dữ liệu nhạy cảm
- Ảnh hai mặt Căn cước/CCCD và thông tin trên thẻ: số định danh, họ tên, ngày sinh, giới tính, quê quán/nơi thường trú, ngày cấp, nơi cấp (đọc từ mã QR và chữ trên thẻ).
- Ảnh chân dung và các ảnh chụp khi bạn làm theo thử thách nhận diện người thật (quay trái, quay phải, chớp mắt…). Đây là **dữ liệu sinh trắc học**, thuộc nhóm dữ liệu cá nhân nhạy cảm.
- Thông tin thiết bị và địa chỉ IP lúc gửi hồ sơ, để chống giả mạo.

### 2.3 Khi bạn nhận tiền — dữ liệu nhạy cảm
- Tên chủ tài khoản, số tài khoản, ngân hàng; mã số thuế cá nhân. Đây là **thông tin tài khoản ngân hàng**, thuộc nhóm dữ liệu cá nhân nhạy cảm.
- Hoa hồng, số dư ví, yêu cầu rút tiền, khoản đã chi trả, thuế thu nhập cá nhân đã khấu trừ, chứng từ liên quan.

### 2.4 Khi bạn ký hợp đồng dịch vụ
- Thông tin bên B trên hợp đồng (lấy từ hồ sơ định danh và tài khoản ngân hàng ở trên), thời điểm ký, mã xác nhận gửi qua email, bản hợp đồng đã ký.

### 2.5 Khi bạn làm tiếp thị liên kết
- Link và mã theo dõi của bạn; lượt click vào link (thời điểm, địa chỉ IP, trình duyệt, trang giới thiệu); đơn hàng, trạng thái đơn, hoa hồng của từng đơn.
- Thông tin khách hàng bạn giới thiệu (xem mục 9).

### 2.6 Khi bạn dùng ứng dụng
- Nhật ký truy cập: đăng nhập, đăng xuất, đăng nhập lỗi, trang đã xem, địa chỉ IP, trình duyệt — để bảo vệ tài khoản và điều tra sự cố.
- Cookie phiên đăng nhập (bắt buộc để giữ bạn đăng nhập) và lựa chọn giao diện lưu trên máy bạn. Chúng tôi **không** dùng cookie quảng cáo hay công cụ theo dõi của bên thứ ba.
- Đăng ký nhận thông báo đẩy (nếu bạn bật), nội dung hộp thư thông báo.
- Câu hỏi bạn gửi trợ lý AI (nếu tính năng này được mở cho bạn).
- Nội dung bạn gửi khi liên hệ hỗ trợ, bình luận chiến dịch.

Chúng tôi không thu thập dữ liệu về sức khỏe, tôn giáo, quan điểm chính trị, đời sống riêng tư, và không lấy vị trí GPS của thiết bị.

## 3. Mục đích xử lý
Mỗi loại dữ liệu chỉ dùng cho đúng mục đích dưới đây:
- **Tạo và bảo vệ tài khoản:** đăng ký, đăng nhập, xác thực hai lớp, khôi phục mật khẩu, phát hiện đăng nhập bất thường.
- **Định danh người làm tiếp thị liên kết:** Luật Thương mại điện tử 2025 yêu cầu đơn vị cung cấp dịch vụ tiếp thị liên kết xác thực danh tính người tham gia. Hồ sơ eKYC dùng để xác minh bạn là người thật, đúng chủ thẻ, mỗi người một tài khoản.
- **Ghi nhận, đối soát và chi trả hoa hồng:** gắn click và đơn hàng với tài khoản, đối soát với đối tác, tính hoa hồng, chi trả về đúng tài khoản ngân hàng của bạn.
- **Ký và lưu hợp đồng dịch vụ** giữa bạn và chúng tôi.
- **Thực hiện nghĩa vụ pháp luật:** khấu trừ, kê khai thuế thu nhập cá nhân, lưu chứng từ kế toán, cung cấp thông tin khi cơ quan nhà nước có thẩm quyền yêu cầu.
- **Chống gian lận:** phát hiện click ảo, đơn giả, tài khoản trùng hoặc mạo danh.
- **Thông báo cho bạn** về đơn hàng, hoa hồng, thanh toán, hợp đồng, bảo mật (trong ứng dụng, email, Zalo, thông báo đẩy).
- **Hỗ trợ và cải thiện dịch vụ:** trả lời yêu cầu, sửa lỗi, thống kê tổng hợp không nhận diện cá nhân.

Chúng tôi không bán dữ liệu cá nhân và không dùng dữ liệu của bạn để quảng cáo cho bên thứ ba. Nếu muốn dùng cho mục đích mới, chúng tôi sẽ hỏi ý kiến bạn trước.

## 4. Căn cứ xử lý và sự đồng ý
- Phần lớn dữ liệu được xử lý để **thực hiện thỏa thuận** giữa bạn và chúng tôi (Điều khoản sử dụng và hợp đồng dịch vụ) và để **thực hiện nghĩa vụ theo luật** (thuế, kế toán, thương mại điện tử).
- Trước khi dùng ứng dụng, bạn đánh dấu đồng ý Điều khoản sử dụng và việc xử lý dữ liệu cá nhân theo Chính sách này; khi văn bản có bản mới, bạn được hỏi lại.
- Với dữ liệu nhạy cảm (ảnh giấy tờ, ảnh chân dung, sinh trắc học, tài khoản ngân hàng), chúng tôi xin sự **đồng ý riêng** của bạn ở bước định danh và khi bạn khai hoặc đổi tài khoản nhận tiền.
- Không có ô đồng ý nào được chọn sẵn. Mỗi lần đồng ý được lưu kèm thời điểm, phiên bản văn bản, địa chỉ IP và trình duyệt để làm bằng chứng.
- Bạn có thể rút lại sự đồng ý bất cứ lúc nào (mục 7). Việc rút lại không làm mất hiệu lực các xử lý đã thực hiện trước đó, và không áp dụng với dữ liệu chúng tôi buộc phải giữ theo luật.

## 5. Chia sẻ dữ liệu
Chúng tôi chỉ chia sẻ phần dữ liệu cần thiết, với:
- **Đối tác có chiến dịch** (ngân hàng, công ty tài chính, nhà bán hàng…): thông tin đơn hàng/khách hàng bạn giới thiệu và mã giới thiệu để họ xử lý đơn và đối soát hoa hồng. Đối tác **không** nhận ảnh định danh, sinh trắc học hay tài khoản ngân hàng của bạn.
- **Người quản lý trong tuyến của bạn** (Trưởng nhóm, Quản lý vùng, Trưởng kênh) và nhân viên vận hành được phân quyền: xem hiệu quả, đơn hàng của thành viên trong phạm vi được giao. Mỗi thành viên chỉ xem được tiền của chính mình.
- **Nhà cung cấp dịch vụ** giúp vận hành, chỉ xử lý theo chỉ dẫn của chúng tôi: hạ tầng máy chủ và lưu trữ; Cloudflare (bảo vệ và tăng tốc kết nối); dịch vụ gửi email; Google, Microsoft, Zalo (đăng nhập, liên kết tài khoản, nhắn tin thông báo); dịch vụ thông báo đẩy của trình duyệt/hệ điều hành; nhà cung cấp mô hình trí tuệ nhân tạo (chỉ nội dung câu hỏi bạn gửi trợ lý AI).
- **Cơ quan nhà nước có thẩm quyền** khi pháp luật yêu cầu (thuế, công an, cơ quan quản lý thương mại điện tử…).

### Chuyển dữ liệu ra nước ngoài
Máy chủ và kho lưu trữ chính của chúng tôi đặt tại Việt Nam. Một số nhà cung cấp nêu trên (Cloudflare, Google, Microsoft, dịch vụ thông báo đẩy, nhà cung cấp AI) có máy chủ ở nước ngoài, nên dữ liệu kết nối, thông tin đăng nhập và nội dung liên quan có thể đi qua hoặc được xử lý ở nước ngoài. Chúng tôi lập và lưu hồ sơ đánh giá tác động chuyển dữ liệu ra nước ngoài theo quy định, và không gửi ảnh định danh, sinh trắc học hay tài khoản ngân hàng của bạn ra nước ngoài.

## 6. Lưu trữ và thời hạn
- **Tài khoản, hồ sơ, định danh, hợp đồng:** trong thời gian tài khoản còn hoạt động; sau khi tài khoản chấm dứt, giữ tiếp trong thời hạn cần để giải quyết khiếu nại, tranh chấp và theo yêu cầu của pháp luật, rồi xóa hoặc ẩn danh.
- **Đơn hàng, hoa hồng, chi trả, thuế, chứng từ:** theo thời hạn lưu trữ chứng từ kế toán và hồ sơ thuế (thường 10 năm với chứng từ dùng để lập báo cáo tài chính).
- **Nhật ký truy cập:** 12 tháng, sau đó tự động xóa.
- **Bản sao lưu:** bản hằng ngày giữ 30 ngày, bản đầu mỗi tháng giữ 12 tháng; dữ liệu đã xóa sẽ mất hẳn khi bản sao lưu cũ hết hạn.

## 7. Quyền của bạn
Theo Luật Bảo vệ dữ liệu cá nhân, bạn có quyền:
- **Được biết** về việc xử lý dữ liệu của mình (chính là Chính sách này).
- **Đồng ý, không đồng ý, rút lại sự đồng ý.**
- **Xem và chỉnh sửa** dữ liệu: phần lớn thông tin xem và sửa được ngay trong mục Tài khoản. Thông tin định danh đã duyệt thì gửi yêu cầu để được chỉnh sửa sau khi đối chiếu.
- **Yêu cầu cung cấp** bản sao dữ liệu của bạn.
- **Yêu cầu xóa** dữ liệu và tài khoản, trừ phần pháp luật buộc phải lưu (mục 6).
- **Yêu cầu hạn chế xử lý, phản đối xử lý**, kể cả phản đối nhận tin tiếp thị.
- **Khiếu nại, tố cáo, khởi kiện, yêu cầu bồi thường** thiệt hại theo quy định của pháp luật.
- **Yêu cầu áp dụng biện pháp bảo vệ** dữ liệu của mình.

### Cách gửi yêu cầu và thời hạn trả lời
Gửi yêu cầu qua kênh liên hệ ở mục 12, ghi rõ yêu cầu và email đăng nhập; chúng tôi có thể xác minh bạn đúng là chủ tài khoản trước khi thực hiện. Chúng tôi xác nhận đã nhận trong 02 ngày làm việc và thực hiện trong thời hạn Nghị định 356/2025/NĐ-CP quy định:
- Xem, chỉnh sửa, cung cấp dữ liệu: 10 ngày (15 ngày nếu cần bên xử lý khác phối hợp).
- Rút đồng ý, hạn chế, phản đối xử lý; yêu cầu biện pháp bảo vệ: 15 ngày (20 ngày nếu cần bên khác phối hợp).
- Xóa dữ liệu: 20 ngày (30 ngày nếu cần bên khác phối hợp).

Trường hợp cần thêm thời gian, chúng tôi báo lý do và gia hạn một lần trong giới hạn luật cho phép. Nếu từ chối (ví dụ dữ liệu phải giữ theo luật), chúng tôi nói rõ lý do.

## 8. Bảo vệ dữ liệu
- Kết nối được mã hóa (HTTPS). Mật khẩu băm một chiều; có xác thực hai lớp; phiên đăng nhập tự hết hạn khi không dùng.
- Ảnh định danh, hợp đồng và ảnh đại diện được **mã hóa** khi lưu; chỉ đọc được qua hệ thống, sau khi kiểm tra quyền. Không có đường dẫn công khai tới các tệp này.
- Phân quyền theo vai trò và theo tuyến quản lý; mọi thao tác quan trọng (duyệt định danh, sửa đơn, chi trả) đều được ghi nhật ký.
- Sao lưu mã hóa hằng ngày và kiểm tra khả năng khôi phục.

Không hệ thống nào an toàn tuyệt đối. Nếu xảy ra sự cố lộ, mất dữ liệu có thể gây hại, chúng tôi báo cơ quan chuyên trách bảo vệ dữ liệu cá nhân chậm nhất 72 giờ kể từ khi phát hiện, và báo cho người bị ảnh hưởng khi sự cố liên quan đến dữ liệu sinh trắc học hoặc tài khoản ngân hàng, kèm hướng dẫn những việc nên làm.

## 9. Dữ liệu của khách hàng được giới thiệu
Khi bạn (hoặc một khách hàng tự điền qua link của bạn) gửi thông tin khách hàng — họ tên, số điện thoại, số giấy tờ, nhu cầu sản phẩm, trạng thái hồ sơ — chúng tôi xử lý để chuyển cho đúng đối tác của chiến dịch, theo dõi trạng thái và tính hoa hồng.
- Người làm tiếp thị liên kết phải có sự đồng ý của khách hàng trước khi gửi thông tin của họ, và chỉ gửi đúng thông tin chiến dịch yêu cầu.
- Trong ứng dụng, thông tin liên hệ của khách hàng được che bớt với người không có nhiệm vụ.
- Đối tác nhận thông tin là bên kiểm soát độc lập đối với phần xử lý của họ (thẩm định, cấp tín dụng, bán hàng…) theo chính sách riêng của đối tác.
- Khách hàng có các quyền như mục 7 và gửi yêu cầu theo mục 12.

## 10. Trẻ em
Dịch vụ dành cho người từ đủ 18 tuổi. Chúng tôi không cố ý thu thập dữ liệu của trẻ em; nếu phát hiện, chúng tôi sẽ xóa.

## 11. Dữ liệu từ Google và Microsoft
Thông tin nhận từ Google hoặc Microsoft chỉ dùng để đăng nhập và liên kết với tài khoản của bạn; không dùng cho quảng cáo, không bán, không chuyển cho bên thứ ba. Việc sử dụng thông tin nhận từ Google API tuân thủ Chính sách dữ liệu người dùng của Google API Services, bao gồm các yêu cầu về Sử dụng giới hạn (Limited Use). Bạn có thể gỡ liên kết bất cứ lúc nào trong mục Tài khoản.

## 12. Liên hệ về dữ liệu cá nhân
{{lien_he}}

Ghi tiêu đề "Yêu cầu về dữ liệu cá nhân" để được xử lý nhanh. Nếu không đồng ý với cách chúng tôi giải quyết, bạn có quyền khiếu nại tới cơ quan chuyên trách bảo vệ dữ liệu cá nhân (Bộ Công an) hoặc khởi kiện theo quy định của pháp luật.

## 13. Thay đổi chính sách
Khi Chính sách thay đổi, chúng tôi cập nhật trang này cùng ngày cập nhật bên dưới. Thay đổi quan trọng (thêm loại dữ liệu, mục đích hoặc bên nhận mới) sẽ được thông báo trong ứng dụng hoặc qua email trước khi áp dụng, và xin lại sự đồng ý khi luật yêu cầu.`

const termsText = `Điều khoản sử dụng này là thỏa thuận giữa bạn và đơn vị vận hành {{thuong_hieu}} (mục 1). Khi tạo tài khoản, đăng nhập hoặc sử dụng dịch vụ, bạn xác nhận đã đọc, hiểu và đồng ý với Điều khoản này và Chính sách bảo vệ dữ liệu cá nhân. Nếu không đồng ý, vui lòng không sử dụng dịch vụ.

## 1. Đơn vị vận hành
{{doanh_nghiep}}

## 2. Dịch vụ
{{thuong_hieu}} là nền tảng tiếp thị liên kết: chúng tôi kết nối người làm tiếp thị liên kết (cộng tác viên, đại lý — gọi chung là "thành viên") với các chiến dịch của đối tác (ngân hàng, công ty tài chính, nhà bán hàng…). Thành viên giới thiệu sản phẩm, dịch vụ của đối tác bằng link, mã giới thiệu hoặc thông tin khách hàng; khi đơn hàng đạt điều kiện của chiến dịch, thành viên được hưởng hoa hồng.

Chúng tôi không phải là bên bán sản phẩm, dịch vụ của đối tác. Việc phê duyệt khoản vay, mở thẻ, giao hàng, giá, chất lượng sản phẩm và các cam kết với khách hàng thuộc trách nhiệm của đối tác.

## 3. Điều kiện tham gia và tài khoản
- Bạn là cá nhân từ đủ 18 tuổi, có đầy đủ năng lực hành vi dân sự; hoặc tổ chức có đăng ký hợp pháp.
- Mỗi người chỉ có một tài khoản. Thông tin đăng ký phải chính xác, là của chính bạn, và được cập nhật khi thay đổi.
- Bạn tự bảo mật mật khẩu, mã xác thực, thiết bị đăng nhập và chịu trách nhiệm về mọi hoạt động trên tài khoản. Khi nghi bị lộ, hãy đổi mật khẩu và báo ngay cho chúng tôi.
- Không mua bán, cho mượn, chuyển nhượng tài khoản.

## 4. Định danh và hợp đồng
- Theo Luật Thương mại điện tử, chúng tôi phải xác thực danh tính người làm tiếp thị liên kết. Thành viên cần hoàn tất định danh (eKYC) bằng giấy tờ tùy thân và nhận diện khuôn mặt của chính mình; hồ sơ được duyệt mới được rút tiền.
- Khi được yêu cầu, thành viên ký Hợp đồng dịch vụ với chúng tôi trên trang ký hợp đồng điện tử. Hợp đồng ký điện tử có giá trị pháp lý theo Luật Giao dịch điện tử. Nếu Hợp đồng dịch vụ và Điều khoản này khác nhau, Hợp đồng dịch vụ được áp dụng.
- Hồ sơ giả mạo, dùng giấy tờ hoặc khuôn mặt của người khác là vi phạm nghiêm trọng (mục 7).

## 5. Quy tắc tiếp thị liên kết
Thành viên phải:
- Quảng bá trung thực, đúng thông tin chiến dịch và tài liệu đối tác cung cấp. Không hứa hẹn sai sự thật (ví dụ "chắc chắn được duyệt vay", "lãi suất 0%" khi không đúng), không nhận danh là nhân viên của đối tác hay của chúng tôi khi không phải.
- Tuân thủ pháp luật về quảng cáo, thương mại điện tử, bảo vệ quyền lợi người tiêu dùng và các quy định riêng của từng chiến dịch (kênh được phép, nội dung bị cấm, từ khóa thương hiệu…).
- Chỉ gửi thông tin khách hàng khi khách hàng đã đồng ý, đúng người, đúng nhu cầu; không thu phí của khách hàng dưới bất kỳ hình thức nào nếu chiến dịch không cho phép.
- Gỡ link, nội dung quảng bá ngay khi chúng tôi, đối tác hoặc cơ quan nhà nước có thẩm quyền yêu cầu, hoặc khi phát hiện sản phẩm, dịch vụ vi phạm pháp luật; cung cấp thông tin về hoạt động tiếp thị liên kết khi cơ quan quản lý yêu cầu.
- Tự kê khai các nghĩa vụ thuế, nghĩa vụ khác phát sinh từ hoạt động của mình theo quy định (ngoài phần chúng tôi khấu trừ thay).

Thành viên không được:
- Tạo click, đơn hàng, hồ sơ khách hàng giả; tự mua qua link của mình hoặc dùng người thân để hưởng hoa hồng khi chiến dịch không cho phép; dùng công cụ tự động, mạng ảo, thiết bị giả lập để gian lận.
- Gửi tin nhắn rác, gọi điện quấy rối, mua bán hoặc dùng dữ liệu cá nhân trái phép.
- Dùng tên, logo, nhãn hiệu của đối tác hoặc của {{thuong_hieu}} sai mục đích, tạo trang giả mạo.
- Can thiệp, dò quét, khai thác lỗi, truy cập trái phép hệ thống hoặc dữ liệu của người khác.

## 6. Ghi nhận đơn hàng và hoa hồng
- Đơn hàng được ghi nhận qua link, mã giới thiệu hoặc dữ liệu đối tác gửi về. Trạng thái đơn (chờ duyệt, đã duyệt, từ chối, hủy, đã giải ngân…) do đối tác xác nhận; chúng tôi đối soát với đối tác trước khi hoa hồng được ghi nhận.
- Mức hoa hồng, điều kiện, thời gian đối soát theo từng chiến dịch và mức được giao cho bạn, hiển thị trong ứng dụng tại thời điểm phát sinh đơn.
- Đơn chưa được đối tác duyệt có thể thay đổi trạng thái. Hoa hồng của đơn bị đối tác hủy, hoàn, hoặc xác định gian lận sẽ không được tính; nếu đã chi trả, khoản đó được trừ vào hoa hồng sau hoặc bạn phải hoàn lại.
- Số liệu trong ứng dụng là căn cứ chính; nếu thấy sai lệch, gửi phản hồi trong vòng 30 ngày kể từ khi số liệu được ghi nhận để được đối soát lại.

## 7. Thanh toán và thuế
- Hoa hồng đủ điều kiện được cộng vào ví của bạn. Bạn rút tiền về tài khoản ngân hàng đứng tên chính mình, khi đã định danh, khai đủ tài khoản nhận tiền, ký hợp đồng (nếu được yêu cầu) và đạt mức rút tối thiểu hiển thị trong ứng dụng.
- Chúng tôi khấu trừ thuế thu nhập cá nhân trước khi chi trả theo pháp luật về thuế hiện hành tại thời điểm chi trả và cấp chứng từ khấu trừ thuế khi bạn yêu cầu. Số đã khấu trừ được thể hiện trên từng khoản chi.
- Chúng tôi có thể tạm giữ khoản chi trả liên quan đến đơn hàng đang bị nghi ngờ gian lận hoặc có khiếu nại, trong thời gian xác minh, và sẽ thông báo lý do cho bạn.
- Phí chuyển khoản (nếu có) theo chính sách hiển thị khi rút tiền. Chúng tôi không chịu trách nhiệm khi tiền chuyển sai do bạn khai sai thông tin tài khoản.

## 8. Vi phạm và xử lý
Khi thành viên vi phạm Điều khoản, Hợp đồng dịch vụ, quy định chiến dịch hoặc pháp luật, tùy mức độ chúng tôi có thể: nhắc nhở; gỡ link; hủy hoa hồng của các đơn liên quan; tạm khóa rút tiền hoặc tạm khóa tài khoản trong thời gian xác minh; chấm dứt tài khoản; yêu cầu bồi thường thiệt hại; báo cơ quan có thẩm quyền. Chúng tôi thông báo cho bạn lý do và bạn có quyền giải trình.

## 9. Sở hữu trí tuệ
Phần mềm, giao diện, nhãn hiệu {{thuong_hieu}} thuộc về chúng tôi; tài liệu chiến dịch, nhãn hiệu của đối tác thuộc về đối tác. Bạn được dùng tài liệu chiến dịch chỉ để quảng bá chiến dịch đó trong thời gian chiến dịch còn hiệu lực và theo đúng hướng dẫn. Nội dung bạn tự tạo vẫn thuộc về bạn; bạn cho phép chúng tôi lưu trữ và hiển thị nội dung đó trong phạm vi vận hành dịch vụ.

## 10. Giới hạn trách nhiệm
- Chúng tôi nỗ lực để dịch vụ hoạt động liên tục và số liệu chính xác, nhưng dịch vụ có thể gián đoạn khi bảo trì, nâng cấp hoặc do sự cố ngoài tầm kiểm soát (thiên tai, mất điện, sự cố mạng, sự cố của đối tác hay nhà cung cấp). Chúng tôi sẽ khắc phục trong thời gian sớm nhất và thông báo khi cần.
- Chúng tôi không chịu trách nhiệm về quyết định của đối tác đối với khách hàng, về nội dung do thành viên tự đăng, hay về thiệt hại gián tiếp, lợi nhuận bị mất, trừ trường hợp do lỗi của chúng tôi theo quy định của pháp luật.
- Bạn chịu trách nhiệm và bồi thường cho chúng tôi, đối tác về thiệt hại phát sinh từ vi phạm của bạn.

## 11. Thông báo
Chúng tôi liên lạc với bạn qua ứng dụng, thông báo đẩy, email đăng nhập, Zalo đã liên kết hoặc số điện thoại đã khai. Thông báo gửi qua các kênh này được coi là đã nhận. Bạn giữ các kênh liên lạc còn hoạt động.

## 12. Thay đổi Điều khoản và dịch vụ
Chúng tôi có thể sửa Điều khoản, thay đổi hoặc ngừng chiến dịch, tính năng. Thay đổi ảnh hưởng đến quyền lợi của bạn (hoa hồng, thanh toán, nghĩa vụ mới) được thông báo ít nhất 07 ngày trước khi áp dụng, trừ khi phải thay đổi ngay để tuân thủ pháp luật hoặc yêu cầu của đối tác đối với chiến dịch. Hoa hồng của đơn đã phát sinh trước thời điểm thay đổi được tính theo điều kiện cũ. Tiếp tục sử dụng sau ngày áp dụng là đồng ý với thay đổi; nếu không đồng ý, bạn có quyền chấm dứt sử dụng.

## 13. Chấm dứt
- Bạn có thể ngừng sử dụng và yêu cầu đóng tài khoản bất cứ lúc nào. Khoản hoa hồng đủ điều kiện được thanh toán theo mục 7 sau khi đối soát xong; dữ liệu được xử lý theo Chính sách bảo vệ dữ liệu cá nhân.
- Chúng tôi có thể chấm dứt tài khoản theo mục 8, hoặc khi ngừng cung cấp dịch vụ với thông báo trước ít nhất 30 ngày (trừ trường hợp bất khả kháng).

## 14. Luật áp dụng và giải quyết tranh chấp
Điều khoản này chịu sự điều chỉnh của pháp luật Việt Nam. Tranh chấp được ưu tiên giải quyết bằng thương lượng, hòa giải trong 30 ngày kể từ khi một bên gửi yêu cầu; nếu không thành, một bên có quyền đưa ra Tòa án nhân dân có thẩm quyền theo quy định của pháp luật Việt Nam.

## 15. Liên hệ
{{lien_he}}`
