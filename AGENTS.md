# QUY TẮC BẮT BUỘC — mọi AI làm việc trong repo này phải đọc và làm theo

File này là **nơi duy nhất** giữ quy tắc của chủ sản phẩm (cập nhật 2026-11-03). Claude, Codex, Gemini, Cursor…
đều đọc file này trước khi làm. Ai thêm quy tắc mới thì ghi vào đây, không ghi chỗ khác. Phần "Bàn giao 2026-11-03"
phía dưới là hiện trạng và việc còn dở lúc bàn giao — đọc tiếp sau phần quy tắc.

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
- **Tách UAT khỏi Prod** (owner, 2026-11-03: "UAT + Prod dồn vào 1 … tách nhau ra"; cho phép làm miễn an toàn, không cần hỏi
  lại): UAT chỉ build từ **một commit cụ thể** trong worktree sạch, bản build ghi mã commit (`.release.json`); Prod chỉ
  nhận bản build đã qua UAT khi tag khớp mã commit đó. Script mới `scripts/deploy-uat-v2` / `scripts/promote-uat-v2`
  (chưa nối vào Phát hành, chưa chạy thử trên VPS; xem `docs/split-scripts-draft/README-split-scripts.md`). Cho tới khi
  chạy thử xong và chủ sản phẩm nói rõ, **vẫn dùng `deploy-uat` / `promote-uat` cũ**. Mỗi AI làm việc trong worktree
  riêng (`git worktree add`), không sửa chung một cây. Không bao giờ đẩy Prod khi chủ sản phẩm chưa nói "đẩy prod".

## 2. An toàn

- **Luồng UAT thử tách hệ thống** (owner, 2026-11-15: “Viết .md và tạm tách thêm 1 luồng UAT nữa để cho claude làm thử”):
  worktree `/opt/3rdvn-worktrees/network-lab`, nhánh `claude/network-split-uat`, runtime `/opt/3rdvn-network-lab`,
  API `3710`, web `3720`, DB `network_lab_uat` và DB test `network_lab_uat_test`. Đọc `docs/NETWORK-LAB-CLAUDE.md`.
  Luồng này thử mô hình Admin giữ nghiệp vụ, HUB gọi API Admin, Partner cung cấp API đối tác; chưa thay đổi hợp đồng
  nghiệp vụ của Prod. Dùng `scripts/network-lab` / `scripts/deploy-network-lab` trong worktree đó; không dùng các
  script deploy/promote/refresh UAT hiện hành cho thử nghiệm này. Giữ nguyên UAT chính, Prod và URL postback thật.

- Không in ra secret: `.env`, `secrets/*`, token Zalo bot, khóa OA, mật khẩu. Không rotate secret, không đổi mật khẩu.
- Không đụng: `/opt/3rdvn-hub-demo`, nginx site khác, Cloudflare, PM2 legacy, DB legacy.
- Không `git reset --hard`, không `git clean`, không xóa file lạ — working tree cố ý bẩn. Chỉ commit khi được bảo.
- Không ghi trực tiếp vào dữ liệu Prod (Postgres / SQLite) nếu chủ sản phẩm chưa đồng ý; sửa dữ liệu thì đi theo
  bản phát hành (hàm `ensure…` chạy lúc khởi động) hoặc hỏi trước.
- File chủ sản phẩm gửi có thông tin người thật (tên, số tài khoản…): chỉ đọc phần cần, không chép ra nơi khác.
- Không bịa số liệu chiến dịch, sao, lượt tham gia, số tiền.
- **`config/projects/*.json` có thể bị web Prod sửa** (owner, 2026-11-13, hạng mục `sync_tren_web`): Dự án → Cấu hình →
  Đồng bộ API ghi thẳng 6 khoá của khối `sync` (enabled, merchant, since, until, member_sub, click_sub; ai sửa ghi ở
  audit `project.sync.update`). Trước khi sửa tay hoặc commit các file này: **đọc lại file ngay lúc đó** (`git diff`
  xem web đã đổi gì), không giữ bản cũ mở trong editor rồi ghi đè. File tạm `.<MÃ>.tmp*` là của trình ghi web
  (đã `.gitignore`). Test không bao giờ ghi vào thư mục thật — chép sang thư mục tạm.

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
- Làm sai thì nhận là mình sai, không đổ cho dữ liệu cũ, phiên bản cũ hay "bản chi" (owner, 2026-11-01). Làm đúng câu
  chủ sản phẩm nói; không tự ý đổi cách tính.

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
  chỉ gửi mail khi chủ sản phẩm bấm Gửi mail, không bao giờ tự gửi (`backend/server/member_statements.go`). Bố cục
  **y như biên bản đối tác**. Bản nháp tự tính lại theo bảng Khoán mỗi lần mở. **Sửa tay được từng case** (owner,
  2026-11-02): hoa hồng (giữ / % / số tiền cố định / về mặc định) và cách chi (theo lịch / chi đủ một lần / chia tuần
  với kỳ 1 riêng), cho một case, cả chiến dịch hoặc các case chọn — bảng `member_statement_rates`.
- Gán đơn cho Publisher (owner, 2026-11-01: "t muốn gán cho ai thì kệ mẹ t"): hiện **mọi case**, gán / chuyển cho bất kỳ
  ai, lý do không bắt buộc, có hộp thoại hỏi lại và lịch sử gán (`conversion_assignments`). Chỉ chặn case đã chi xong.
- Bảng hoa hồng trong Đối soát = **mức đã khoán cho từng người** (admin Khoán, AM/TL Chia), không phải bảng giá chiến
  dịch; đọc trực tiếp từ HUB, HUB sửa là Đối soát biết (`commission_table.go`, `notifyPricingChanged`).
- Lịch chi "chi tuần theo % hoa hồng" (owner, 2026-11-01): mọi người trong nhánh (sale, TL, AM) nhận **cùng %** hoa hồng
  của mình mỗi tuần; đặt theo dự án hoặc riêng từng chiến dịch (`payout_plan_setting.go`, mode `share`).
- App Đối soát: **mọi thao tác tạo / sửa / gán / ghi nhận mở bằng nút rồi hộp thoại (`BiDialog`)** có chọn kỳ, xem
  trước, xác nhận — không để ô nhập trơ trọi trên trang (owner, 2026-11-01: "bấm tạo mới ra chọn kỳ … hộp thoại popup rõ
  ràng").
- Biên bản đối soát — tên gọi (owner, 2026-11-01): **"Hệ thống ghi nhận"** (số hệ thống tự tính, chỉ tham khảo — không gọi
  "Phải thu") và **"Đối soát chốt"** (số hai bên chốt); tiền đã về gọi "Đã nhận", "Còn phải nhận" = thực nhận sau VAT − đã nhận.
- Biên bản đối soát: **VAT tính trên số đối tác xác nhận**, không tính trên số hệ thống. Có đúng 3 kiểu: Không tính
  VAT; **Số tiền chưa bao gồm VAT**: VAT = số tiền × thuế suất, tổng = số tiền + VAT (13.000.000 → 14.300.000);
  **Số tiền đã bao gồm VAT**: VAT = số tiền × thuế suất rồi **trừ ra**, KHÔNG chia cho (1 + thuế suất)
  (13.000.000 → VAT 1.300.000 → thực nhận 11.700.000; owner, 2026-11-01). Thuế 5/8/10/15% hoặc tự nhập. Code:
  `statementVAT` (`finance_accounting.go`) và `frontend/lib/biMoney.ts` phải luôn khớp nhau.
  **Chênh lệch = số đối tác xác nhận − số hệ thống** (mọi kiểu VAT).
- **"Đã nhận" của biên bản = tổng tiền về đã ghi nhận cho đúng biên bản đó** (`finance_receipts.statement_id`), không
  suy từ trạng thái case (owner, 2026-11-01: "liên quan đéo gì đến các case có trạng thái … t xác nhận đúng 100% số tiền
  là được"). **Ghi nhận tiền về = "Thực nhận sau VAT" − tiền đã ghi nhận trước đó, KHÔNG cộng thêm VAT**; nhập mã thanh
  toán và **ngày tiền về**.
- Hóa đơn của biên bản (owner, 2026-11-01): "Có xuất VAT" (bắt buộc ghi số hóa đơn khi chốt) hoặc "Không VAT, trừ
  TNCN". **Chỉ là nhãn để lưu và tìm lại** (chủ sản phẩm ký cả cá nhân lẫn công ty) — **thuế vẫn tính như nhau**, không
  đổi công thức tiền theo nhãn này. Cột `invoice_kind`, `invoice_no`.
- Biên bản hiện rõ hệ số: % hoa hồng đối tác trả, tỉ lệ nhận, số hệ thống ghi nhận và số chốt cho từng case.
- Ngoại lệ đối soát: chuyển kỳ case phải có lý do, có lịch sử và hoàn tác; điều chỉnh ± có lý do. Biên bản đã chốt
  không bị đổi.
- Lệnh chi: Kế toán lập → Giám đốc duyệt (Giám đốc được tự duyệt lệnh mình lập, có ghi lại). File Techcombank theo
  mẫu `Payroll_Mixed` (8 cột), ngân hàng ghi **mã 8 số** theo danh sách `DomesticBeneficiaryBank`.
- Ngày cập nhật của đơn = ngày lên đơn; chỉ đổi khi đơn thật sự thay đổi; lịch sử giữ ở "Lịch sử xử lý".
- **App Đối soát tách thành app riêng** (owner, 2026-11-03: "đối soát nó sẽ là DB riêng luôn và call api số liệu về
  HUB"): DB riêng, thư mục `commission/`, không import code HUB, chỉ gọi API nội bộ HUB. Đăng nhập qua API HUB, chỉ người
  được cấp quyền; HUB giữ lịch chi, ví, cách tính hoa hồng; lệnh chi duyệt ở Đối soát rồi gọi HUB đánh dấu đã chi. Spec
  và lộ trình: `docs/DOISOAT_TACH_RIENG.md`. Khi `commission/` đã có thì tính năng mới của Đối soát viết ở đó, không thêm vào `backend/server/`.

---

# Bàn giao 2026-11-03

Người viết: Claude (phiên làm App Đối soát + HUB từ 2026-11-01 tới 2026-11-02). Đọc phần quy tắc ở trên và `CLAUDE.md`
trước. Nhánh `lifecycle/v1.0.1-real-vps`, source `/opt/3rdvn-affiliate-saas`. Một agent khác cũng đang làm song song
(rà soát code, xem `docs/HANDOFF.md` và `docs/CODE_REVIEW.md`) — đọc cả file đó.

## 1. Đang chạy gì (kiểm tra 2026-11-03 04:55 UTC)

| | Prod | UAT |
| --- | --- | --- |
| HUB | Desktop **2.1.13**, PWA **2.1.12** (đẩy 2026-11-02 09:47, build `bead42d3`) | **2.1.14-uat.1** — bản của agent rà soát code, xem mục 2.4 |
| App Đối soát | **1.0.18** (build `8f0ffc89`, đẩy 2026-11-01 11:51) | **1.0.18-uat.2** — cùng build với Prod |

Xem lại: `curl -s 127.0.0.1:<port>/api/v1/app/release` (HUB Prod 3410, UAT 3411, Đối soát Prod 3450, UAT 3451).
Nhật ký đẩy Prod: `/opt/3rdvn-uat/data/promote.log` (HUB), `/opt/3rdvn-doisoat/promote.log` (Đối soát).

## 2. Việc còn dở — làm theo thứ tự này

### 2.1 Hủy 8 phiếu chi tự động sai (tiền thật, cần chủ sản phẩm chạy)

Ngày 07-08/10 hệ thống tự tạo 8 phiếu chi nhưng **chưa chi thật**; chủ sản phẩm đã bảo hủy hết ("t đã bảo là tháng 8
hủy hết mà"). 4 phiếu `paid` (20.634.700 đ) + 4 phiếu `draft` (2.136.250 đ). Hoa hồng của các phiếu `paid` đang bị
khóa `settled`, nên các case đó (Nam 68 case SFINANCE + 2 VPBANK, Trinh 3, Hòa 3, Triệu Thị Mai 1) chưa được tính lại
theo bảng Khoán ở HUB.

- Script đã khóa đúng 8 id phiếu: `/opt/3rdvn-doisoat/prod-fix-2026-11-01/cancel-auto-slips.sql` (danh sách phiếu lúc
  lập: `slips-before.csv` cùng thư mục). Đầu file có lệnh chạy.
- **AI không được ghi vào DB Prod**, và lệnh đọc Prod từ AI cũng đang bị chặn. Đưa chủ sản phẩm câu lệnh để họ tự chạy
  bằng `! …` trong Claude Code, rồi nhờ họ dán kết quả. Dòng `slips to cancel` phải là **8**; khác 8 thì dừng, hỏi lại.
- Chưa biết chủ sản phẩm đã chạy chưa: lần trước họ chạy `fix.sql` (sửa phiếu tiền về HyperLead) nhưng phần hủy phiếu
  chưa chạy. Hỏi họ hoặc nhờ họ chạy `SELECT status, count(*), sum(amount) FROM payouts WHERE auto GROUP BY 1`.

### 2.2 Tính lại hoa hồng trên HUB Prod chưa thấy chạy

HUB 2.1.12 thêm việc tính lại cả case "Đã giải ngân" (status `paid`) theo Khoán / Chia mới (`commission_recompute.go`:
`recomputeCampaign`, `repriceOrder`, `RunPricingCatchUp` chạy một lần khi HUB Prod khởi động). Sau khi đẩy, theo dõi 200
giây: hoa hồng chưa chi của SFINANCE vẫn **1,5%** (vd Bùi Văn Long), không đổi. Chưa tìm ra nguyên nhân. Hướng xem:

- `RunPricingCatchUp` có được gọi trong `backend/cmd/api/main.go` không, có bị bỏ qua vì đã đánh dấu chạy rồi không;
  log `journalctl -u 3rdvn-hub-api --since …` tìm dòng catch-up / reprice.
- Các earnings bị khóa `settled` bởi 8 phiếu ở 2.1 thì cố ý **không** tính lại — làm 2.1 trước rồi xem lại.
- Lưu ý: agent rà soát code đang sửa `commission_recompute.go` (bọc goroutine bằng `goSafe`), chưa commit.

Đối soát nhân sự **không** phụ thuộc việc này: nó tự tính từ bảng Khoán bằng `orderEarnings` (đã kiểm trên Prod: Nam
tháng 8 SFINANCE 68 case × 2,5% = 26.351.250; tổng 28.593.250).

### 2.3 Banner thông báo (vừa đẩy Prod 2.1.13)

- Lỗi gốc: frontend gọi `/api/v1/promo-banners` nhưng route nằm trong `/api/v1/tenant/...` → 404 từ 25/10, banner
  chưa từng hiện cho ai và không up được ảnh. Đã sửa (`be05b6a`), cùng lỗi ở trang Cài đặt → Chia sẻ link.
- Up được GIF (server giữ nguyên ảnh động, `art_image.go`). Khung banner theo tỉ lệ ảnh: ngang tới 1000px, cao tối đa
  80vh (`995c11e`, `components/layout/PromoBanners.vue`).
- Còn: chủ sản phẩm phải up lại ảnh trên Prod và bấm **Lưu** (lần trước chỉ up trên UAT, chưa lưu). Kích thước khung
  mới chưa ai xem bằng mắt — nếu họ chê thì chụp lại bằng harness (mục 4).

### 2.4 Bản UAT HUB 2.1.14-uat.1 không phải của phiên này

Agent rà soát code đã `deploy-uat` từ working tree với các sửa **chưa commit**: cổng payOS, giới hạn đăng nhập sai
(40 lần/10 phút theo IP, 10 lần/15 phút theo email), `scripts/check` (deploy-uat gọi `--quick`), `safe_go.go`
(`Supervise`/`goSafe`) cho mọi vòng nền. Chi tiết và việc chờ: `docs/HANDOFF.md`.

- **Không đẩy Prod khi chủ sản phẩm chưa nói "đẩy prod"**. Đẩy HUB là chép nguyên bản UAT, nên sẽ mang cả các sửa trên.
- Lần `deploy-doisoat-uat` tới cũng build từ working tree → App Đối soát cũng mang các sửa backend đó. Báo chủ sản phẩm
  trong ghi chú phiên bản.
- Đừng revert hay commit hộ các file đó khi chưa được bảo.

### 2.5 Git

- Các commit của phiên này đã có trên nhánh (mới nhất `995c11e`). Chưa ai `git push` tay nhánh này; timer
  `3rdvn-git-autopush` chụp và đẩy working tree lên nhánh riêng mỗi 5 phút (`scripts/git-autopush --status`).
- `config/release.json` bị sửa bởi mỗi lần đẩy Prod HUB (ghi phiên bản 2.1.12/2.1.13) — chưa commit; commit cùng lần
  sau khi chủ sản phẩm bảo commit.
- Thư mục `Techcombank/` có tên và số tài khoản người thật — đã nằm trong `.gitignore`, không đọc thừa, không chép.

## 3. Đã làm 2026-11-01 → 2026-11-02 (để biết code ở đâu)

App Đối soát (frontend `frontend/components/bi/*`, `frontend/pages/bi.vue`; backend `backend/server/`):

- **Passkey** Face ID / Touch ID / vân tay: `passkey.go` (+ `passkey_test.go` với thiết bị ES256 giả),
  `frontend/lib/passkey.ts`, Cài đặt → Bảo mật. Nhiều thiết bị một tài khoản, xóa rồi thêm lại được, chỉ khóa trên
  thiết bị (không QR), tự quét khi mở trang đăng nhập trên máy đã bật, người đăng nhập Google/Microsoft không cần mật
  khẩu để bật.
- **Hiệu ứng Power BI**: `BiSplash`, `BiLoadBar`, `BiSkeleton`, CSS cuối `pages/bi.vue`,
  `frontend/spa-loading-template.html` (splash riêng cho host doisoat). Plugin `stale-build.client.ts` xóa tham số `_v`
  khỏi URL sau khi cập nhật.
- **Hộp thoại chung `BiDialog.vue`** — teleport vào `.bi` (style nằm dưới `.bi`; teleport vào `body` thì nút mất style).
  Mọi màn tạo/sửa đã chuyển sang dialog: Biên bản, Tiền về, Lệnh chi, Gán Publisher, Lịch chi, Ngoại lệ…
- **Biên bản đối tác** (`BiStatements.vue`, `finance.go`, `finance_accounting.go`, `finance_statement_actions.go`):
  tên "Hệ thống ghi nhận" / "Đối soát chốt", cột hệ số hoa hồng và tỉ lệ nhận, VAT đúng công thức chủ sản phẩm, nhãn
  hóa đơn + số hóa đơn (migration `0023_finance_invoice_kind.sql`), tiền về gắn biên bản + ngày tiền về (`0024_receipt_statement.sql`).
- **Đối soát nhân sự** (`member_statements.go`, `BiMemberStatements.vue`): lập theo kỳ cho người chọn, tính từ Khoán,
  chốt / mở chốt, xem trước mail, gửi tay (UAT chỉ giả lập), sửa tay hoa hồng và cách chi từng case.
- **Gán Publisher** (`reconcile_assign.go`, `BiAssignPublisher.vue`, `BiUnassigned.vue`), **Bảng hoa hồng**
  (`commission_table.go`, `BiCommissionTable.vue`: tab Theo người / Theo chiến dịch, tự làm mới mỗi phút),
  **Lịch chi** (`payout_plan_setting.go`, `earning_plan.go`, `BiPayoutPlans.vue`: theo dự án hoặc riêng chiến dịch,
  kiểu `share`).

HUB: tính lại case đã giải ngân khi đổi Khoán (`80bdff3`), thông báo đổi hoa hồng sang Đối soát, banner (mục 2.3).

## 4. Kiểm tra và bẫy đã gặp

- Test: `set -a; . ./.env; set +a; unset DATABASE_URL; scripts/heavy go test ./backend/server/ -run '<tên>' -count=1`.
  Test liên quan phiên này: `-run 'Passkey|FinanceAccounting|StatementVAT|Reprice|Reconcile|PayoutPlan|PayoutParts|Split|PricingFor'`
  (Đối soát nhân sự / Khoán được thử trong `TestFinanceAccountingPaginationVATTaxAndPublisherAssignment`; chưa có test
  riêng cho sửa tay từng case và gửi mail).
- Xem giao diện: không có mật khẩu admin; chụp bằng harness CDP với API giả (xem `CLAUDE.md` mục Verifying UI). Xóa
  profile trình duyệt giữa các lần build vì service worker giữ bundle cũ.
- Route API cần đăng nhập nằm dưới `/api/v1/tenant/...` (`server.go`, `r.Route("/tenant", …)`). Gọi thiếu `/tenant` là
  404 âm thầm — sau mỗi lần thêm trang, xem log `journalctl -u 3rdvn-uat-api | grep '"status":404'`.
- Số hoa hồng ghi sẵn trên case (`earnings`) có thể cũ hoặc bị phiếu chi khóa — tính tiền cho đối soát luôn qua
  `orderEarnings`.
- UAT không gửi gì ra ngoài (mail, Zalo, push, payOS) — tính năng gửi mail chỉ thử được bằng xem trước.
- Lệnh build/test nặng luôn qua `scripts/heavy`; Go hay báo trùng tên hàm/biến trong package `server` (~250 file) —
  đặt tên riêng theo tính năng.
