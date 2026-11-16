# Bàn giao Claude — luồng UAT riêng để thử tách Admin / HUB / Partner

Cập nhật: 15/11/2026. Chủ sản phẩm yêu cầu: “Viết .md và tạm tách thêm 1 luồng UAT nữa để cho claude làm thử”.

**Bắt đầu ở đây:** mở thư mục `/opt/3rdvn-worktrees/network-lab` trong VS Code. Đây là worktree riêng cho thử nghiệm. Đọc `AGENTS.md` trước, rồi tài liệu này và [phương án V2](reports/PHUONG-AN-ADMIN-HUB-PARTNER-V2.md).

## 1. Đã có gì, còn phải làm gì?

Đã dựng một bản nền chạy được, có HTTPS, service, database và tài khoản thử riêng. Bản nền vẫn là ứng dụng hiện tại; **chưa tách xong ba hệ thống Admin, HUB và Partner**. Claude dùng luồng này để thực hiện và chứng minh phương án, không triển khai thử vào UAT chính.

| Hạng mục | Địa chỉ / vị trí thực tế |
| --- | --- |
| Web thử | https://network-lab.180.93.32.170.nip.io |
| Nhánh Git | `claude/network-split-uat` |
| Worktree Claude sửa | `/opt/3rdvn-worktrees/network-lab` |
| Commit nền sạch | `5d4ca6806f44fe661e676e29ad9d4acb4a51bc31` |
| Runtime | `/opt/3rdvn-network-lab` — thư mục riêng, không liên kết vào runtime cũ |
| API / web | `127.0.0.1:3710` / `127.0.0.1:3720` |
| PostgreSQL / role | `network_lab_uat` / `network_lab` |
| Database test | `network_lab_uat_test` |
| SQLite và file thử | `/opt/3rdvn-network-lab/data/` |
| Cấu hình dự án thử | `/opt/3rdvn-network-lab/config/projects/` — ban đầu rỗng |
| Phiên bản lúc bàn giao | **0.1.0-uat.2**, build `9514dea9-9d25-48d9-8bed-a9ef99533822`; trạng thái mới nhất xem `scripts/network-lab status` |
| Bản build sạch | `/opt/3rdvn-lab-build/` |

Tên miền tạm dùng `nip.io` trỏ tới IP VPS hiện tại vì chưa có DNS tên miền thương hiệu riêng cho luồng thử. Đã có chứng chỉ HTTPS. Đây là tách ứng dụng và dữ liệu **trên cùng VPS**, chưa phải VPS độc lập; vẫn dùng chung CPU, RAM, ổ đĩa và máy chủ PostgreSQL.

## 2. Đăng nhập

- Email thử: `admin@network-lab.test`.
- Mật khẩu mới của riêng môi trường thử nằm trong `/opt/3rdvn-network-lab/secrets/login.json` (chỉ root đọc). Chủ sản phẩm mở file đó trong VS Code để lấy; không chép vào Markdown, Git hoặc nhật ký.
- Tài khoản thuộc tenant thử `NETWORK LAB - Du lieu thu`, không liên quan tài khoản thật. Không có đơn thật, thông tin ngân hàng thật hoặc khóa API đối tác thật.
- Tài khoản mới có thể gặp màn chấp thuận điều khoản. Chỉ xác nhận cho tài khoản thử này. Không sửa dữ liệu Prod để bỏ qua các màn đó.
- Đăng nhập email/mật khẩu dùng được. Google, Microsoft, Zalo, gửi mail, push, payOS, AI bên ngoài và đồng bộ đối tác thật không được cấu hình cho lab.

## 3. Hệ thống sẽ được tách như thế nào?

Phân vai theo yêu cầu đã sửa của chủ sản phẩm:

| Hệ thống | Người sử dụng | Làm gì? | Không tự giữ gì? |
| --- | --- | --- | --- |
| **Admin** | Người vận hành affiliate network | Quản lý đối tác, dự án, chiến dịch, nguồn dữ liệu, thành viên, quyền, quy tắc hoa hồng; xử lý tracking, đơn và ví bằng backend nghiệp vụ | Không phụ thuộc việc trình duyệt HUB đang mở |
| **HUB** | Publisher, HOD, AM, TeamLead | Đăng nhập, xem chiến dịch, tạo link, xem đơn, xem thu nhập, gửi yêu cầu theo quyền; gọi API Admin | Không cấp API cho đối tác, không tự đồng bộ nguồn, không tự tính tiền bằng một bản công thức khác |
| **Partner** | Hệ thống đối tác muốn tích hợp | Cấp/quản lý khóa, tài liệu API, đọc báo cáo và nhận webhook theo phạm vi đã cấp | Không truy vấn trực tiếp DB nghiệp vụ; không chuyển tiếp mọi lượt gọi về HUB |
| **Đối soát** | Kế toán, giám đốc, người được cấp quyền | Giữ chứng từ, biên bản và quy trình kế toán riêng; gọi nghiệp vụ lõi khi cần | Không tạo một số dư ví thứ hai |

“HUB không có tính năng API” được hiểu là HUB không cung cấp API cho bên ngoài. Trình duyệt HUB vẫn cần gọi API của Admin để sử dụng hệ thống. Backend nghiệp vụ là một phần của hệ thống Admin, không phải thêm một website thứ năm cho người dùng.

Trong bản đang chạy thật, nhiều nghiệp vụ vẫn nằm ở backend HUB. Việc đổi quyền sở hữu sang Admin dưới đây là **mục tiêu thử nghiệm trong lab**, chưa thay thế các hợp đồng và quy tắc hiện hành của Prod trong `AGENTS.md`.

### 3.1 Sơ đồ môi trường hiện tại

```mermaid
flowchart TB
    P["PROD hiện tại<br/>HUB + Đối soát + postback thật"]
    U["UAT chính hiện tại<br/>Dành cho kiểm thử phát hành hiện hành"]
    C["Claude sửa code<br/>worktree network-lab"] --> B["Build một commit sạch<br/>scripts/deploy-network-lab"]
    B --> W["NETWORK LAB UAT<br/>web :3720 + API :3710"]
    W --> D["PostgreSQL network_lab_uat<br/>SQLite / file thử riêng"]
    T["Test qua scripts/network-lab test"] --> TD["network_lab_uat_test"]
```

Ba khối Prod, UAT chính và Network Lab tồn tại song song. Luồng lab không sao chép dữ liệu thật, không cập nhật hai môi trường còn lại và không có nút đưa thẳng lên Prod.

### 3.2 Sơ đồ vận hành đích cần làm thử

```mermaid
flowchart LR
    O["Nhân sự vận hành"] --> A["ADMIN<br/>Giao diện quản trị"]
    P["Publisher / HOD / AM / TL"] --> H["HUB<br/>Cổng thành viên"]
    A --> C["Backend Admin<br/>Quyền, đơn, hoa hồng, ví"]
    H -->|"Gọi API theo quyền người đăng nhập"| C
    C --> D[("DB nghiệp vụ Admin")]
    S["Nguồn đơn đối tác"] -->|"Đồng bộ / postback"| C
    C --> E["Sự kiện thay đổi<br/>Outbox + worker có retry"]
    E --> R[("DB báo cáo Partner")]
    X["Hệ thống đối tác tích hợp"] --> K["PARTNER<br/>Khóa + scope + API + webhook"]
    K --> R
    O --> F["ĐỐI SOÁT<br/>Quy trình kế toán"]
    F --> FD[("DB kế toán riêng")]
    F -->|"Gọi nghiệp vụ được cấp quyền"| C
```

Partner chịu tải đọc từ bên ngoài bằng DB báo cáo của mình. Admin không xử lý lại truy vấn báo cáo mỗi khi đối tác kéo dữ liệu. Vẫn cần giới hạn trang, bộ lọc, tốc độ và phạm vi; tách website đơn thuần không tự giải quyết quá tải.

### 3.3 Từ tạo link đến nhận đơn và trả hoa hồng

```mermaid
sequenceDiagram
    participant P as Publisher
    participant H as HUB
    participant A as Backend Admin
    participant N as Nguồn đối tác
    participant K as Partner
    participant F as Đối soát
    P->>H: Chọn chiến dịch, yêu cầu tạo link
    H->>A: Tạo link với phiên đăng nhập của Publisher
    A->>A: Kiểm tra quyền, lưu chủ link và mã tracking
    A-->>H: Link đã tạo
    H-->>P: Sao chép link
    Note over A,N: Tracking / postback giữ URL đang sử dụng khi chuyển thật
    N->>A: Đơn mới hoặc cập nhật đơn
    A->>A: Chống trùng, ghép Publisher, chuẩn hóa trạng thái, tính hoa hồng
    A-->>H: Trả dữ liệu đúng quyền khi HUB đọc
    A-->>K: Sự kiện để cập nhật DB báo cáo
    F->>A: Đọc dữ liệu phục vụ đối soát
    F->>A: Khi lệnh chi đã duyệt, yêu cầu ghi nhận chi
    A->>A: Ghi ví một lần, lưu lịch sử
```

Ở lab, dùng nguồn mô phỏng và link lab. Chưa đổi đích bất kỳ postback/tracking thật nào; việc giữ URL thật bằng gateway chỉ được cấu hình ở giai đoạn chuyển đổi được duyệt sau.

## 4. Chạy, kiểm tra, deploy trong luồng này

Các lệnh dưới đây chạy trên VPS bằng tài khoản có quyền quản trị service; đường dẫn cố định giúp tránh chạy nhầm môi trường. Không nạp `.env` của repo chính.

```bash
cd /opt/3rdvn-worktrees/network-lab
scripts/network-lab status
scripts/network-lab check

# Ví dụ một kiểm tra hẹp; helper bỏ DATABASE_URL và dùng DB test riêng.
scripts/network-lab test go test ./backend/server -run '^TestStatementVATIntegerAmounts$' -count=1

# Dừng hoặc mở lại đúng hai service lab.
scripts/network-lab stop
scripts/network-lab start
```

`scripts/network-lab test` chỉ nhận lệnh `go test ...` và chạy qua `scripts/heavy`. Build/typecheck thủ công cũng phải qua `scripts/heavy`; helper không phải sandbox cho câu lệnh tùy ý.

### Deploy một commit cụ thể

Sau khi chủ sản phẩm cho phép commit phần thay đổi của Claude, ghi chú riêng cho lab rồi deploy mã commit đó:

```bash
cd /opt/3rdvn-worktrees/network-lab
python3 - <<'PY'
import json
from pathlib import Path
Path('/opt/3rdvn-network-lab/data/uat-notes.json').write_text(
    json.dumps({'notes': ['Nội dung thay đổi thực tế cần kiểm thử']}, ensure_ascii=False, indent=2)
)
PY
scripts/deploy-network-lab <MA_COMMIT_CU_THE>
scripts/network-lab check
```

Script clone commit sang cây build sạch, build Go/Nuxt qua `scripts/heavy`, kiểm tra revision của binary, migrate **chỉ DB lab**, thay artifact và khởi động lại **chỉ service lab**. Ghi mã commit, build và hash API trong `.release.json`. Số phiên bản tự tăng theo `0.1.0-uat.n`; file ghi chú được tiêu thụ nên cần tạo lại mỗi lần deploy.

Chỉ báo đã deploy khi có dòng cuối `Network Lab UAT now runs ... api=200 web=200` và kiểm tra web thành công. Không tích hợp luồng này vào console Phát hành hiện tại.

**Giới hạn khôi phục:** script giữ artifact trước ở `releases/before-*` và tự phục hồi artifact nếu bước thay bản bị lỗi. Không tự phục hồi schema/dữ liệu PostgreSQL hoặc SQLite. Migration phải tương thích ngược; trước thử nghiệm phá schema cần backup riêng dữ liệu lab và phương án khôi phục. Tác vụ kiểm tra hiện tại không chứng minh phục hồi toàn bộ database.

Không dùng các lệnh `deploy-uat`, `deploy-doisoat-uat`, `promote-*`, `uat-refresh`, `uat-from-prod` cho công việc trong lab: chúng trỏ vào các môi trường đang có. Không dùng nút Phát hành của bản nền để thử deploy; các đường dẫn console đã bị chặn trên host lab.

## 5. Hạ tầng, ranh giới và các điểm cần lưu ý

- Hai unit: `3rdvn-network-lab-api.service`, `3rdvn-network-lab-web.service`; slice `3rdvn-network-lab.slice`. Chạy user hệ thống `network_lab`, không chạy root. API ghi được thư mục data/config lab; source và runtime cũ bị chặn trong mount namespace của service.
- Slice giới hạn tổng RAM 900 MB và CPU tương đương một core. API tối đa 400 MB, web 300 MB. Đây là hạn mức tài nguyên, không phải bảo đảm hiệu năng khi cả VPS thiếu tài nguyên.
- Service đặt `HUB_ENV=uat`, chặn mạng ra ngoài trừ loopback bằng cấu hình systemd. Chưa bật một nguồn tích hợp thật nào; muốn thử nguồn ngoài thì thiết kế mock trước, không mở rộng quyền sang Prod.
- PostgreSQL role riêng không có quyền superuser/tạo DB/tạo role. Cùng máy PostgreSQL không đồng nghĩa được phép đọc bảng nghiệp vụ môi trường khác.
- Secret runtime/test/web nằm ở `/opt/3rdvn-network-lab/secrets/`, không commit. Không sao chép `.env`, khóa mã hóa file hay `config/projects` của Prod.
- Nginx riêng: `/etc/nginx/sites-available/3rdvn-network-lab.conf`. Host lab không được Google lập chỉ mục. Không sửa cấu hình nginx của host khác.
- **Bẫy proxy Nuxt:** code nền có route mặc định trỏ API cũ. Lab đã override route rule lúc chạy để cả đường `/api` trên web `:3720` cũng đi về API lab `:3710`. Khi tách frontend, bỏ hardcode và kiểm tra trực tiếp cổng web, không chỉ kiểm tra qua nginx.
- Bản nền còn route/module của ứng dụng cũ; việc đã khởi chạy riêng không có nghĩa đã phân tách bề mặt API. Claude cần kiểm kê và thu hẹp theo từng vai trò triển khai.
- Web hiện chạy một bản build riêng cho lab; chưa dựng ba tên miền hay ba frontend hoàn chỉnh. Nếu cần thêm process/cổng, chọn cổng trống và unit mới của lab sau khi kiểm tra; không tái sử dụng cổng của Prod/UAT chính.
- Timer Git tự đẩy hiện tại theo dõi repo nguồn chính, **chưa cấu hình chụp worktree lab**. Các file mới trong worktree chưa tự có trên GitHub. Chỉ commit/push nhánh thử khi chủ sản phẩm yêu cầu; không merge về nhánh hiện hành trong bước thử này.

Mẫu unit và nginx của riêng lab được lưu trong `deploy/systemd/` và `deploy/nginx/network-lab.conf` tại worktree lab để Claude tra cứu; chúng không chứa giá trị secret. Các helper và tài liệu bàn giao ban đầu chưa commit.

## 6. Thứ tự Claude nên thực hiện

### Bước 1 — kiểm kê trước khi di chuyển

Đọc `AGENTS.md`, `CLAUDE.md`, phương án V2, `docs/DOISOAT_TACH_RIENG.md`, `docs/HANDOFF.md`, `docs/CODE_REVIEW.md`. Những tài liệu cũ mô tả hợp đồng HUB hiện hành; trong thử nghiệm, thay đầu mối nghiệp vụ bằng Admin một cách có kiểm soát, không tự sửa quy tắc tiền, VAT, lịch chi và phân quyền.

Lập bảng route hiện tại: ai gọi, đọc/ghi gì, dùng Postgres hay SQLite, sẽ thuộc Admin/HUB/Partner/Đối soát. Đặc biệt xem `backend/cmd/api/main.go`, `backend/server/server.go`, `partner_api.go`, `partner_sync.go`, `commission_recompute.go`, `frontend/nuxt.config.ts`, middleware host và proxy. Không coi tên file trong tài liệu là đầy đủ cho cây source sau này.

### Bước 2 — chứng minh một nghiệp vụ chạy xuyên suốt

Dùng dữ liệu tự tạo có nhãn thử: một dự án, một chiến dịch, một Publisher. Cho HUB gọi Admin để tạo link; tiếp nhận một đơn mô phỏng; đọc đơn đúng Publisher; cập nhật trạng thái mô phỏng và kiểm tra hoa hồng theo quy tắc hiện có. Gửi lại cùng sự kiện phải không nhân đôi đơn hay tiền.

Chưa viết lại toàn hệ thống cùng lúc. Có thể giữ package hiện có phía backend Admin ở giai đoạn đầu; ưu tiên ranh giới API rõ và một nơi ghi nghiệp vụ thay vì nhân bản ba monolith.

### Bước 3 — tách cổng Partner và tải đọc

Tạo DB/role riêng cho báo cáo Partner trong phạm vi lab; Admin ghi outbox cùng transaction nghiệp vụ, worker chuyển sự kiện có retry vào DB báo cáo. Consumer xử lý idempotent và có vị trí tiếp tục. Partner chỉ đọc bản sao đã lọc; không cấp thẳng quyền SQL hoặc mật khẩu Admin cho đối tác.

API key phải có tenant/đối tác/scope/chiến dịch và thời hạn theo thiết kế được thống nhất. Áp dụng phân trang, giới hạn tải, nhật ký sử dụng, thu hồi khóa, thời điểm dữ liệu cập nhật gần nhất. Cần xử lý cả đổi Publisher, thu hồi quyền, xóa/ẩn dữ liệu; chỉ đồng bộ theo `updated_at` của đơn sẽ dễ bỏ sót thay đổi quan hệ và quyền.

### Bước 4 — tiếp tục ranh giới tài chính

Đối soát giữ dữ liệu kế toán riêng theo lộ trình hiện có. Lệnh chi được duyệt gọi nghiệp vụ Admin bằng định danh idempotency; retry không được chi hai lần. Một nguồn tính hoa hồng/ví, ghi lịch sử người thực hiện và thời điểm. Không làm lại công thức thuế hay mở quyền vượt nhánh trong lúc tách ứng dụng.

### Bước 5 — báo cáo kết quả thử

Ghi rõ phần đã chạy, phần mới là thiết kế, URL và phiên bản của từng app thực sự đã dựng; commit dùng build; test đã chạy và giới hạn; sơ đồ sau thay đổi; điểm còn phụ thuộc monolith; cách dừng/khôi phục. Chủ sản phẩm xem lab trước, chưa tự chuyển traffic thật hoặc triển khai Prod.

## 7. Tiêu chí nghiệm thu thử nghiệm

1. HUB không có khóa đối tác hoặc kết nối trực tiếp DB nghiệp vụ; vẫn thực hiện được hành trình Publisher đã chọn qua API Admin.
2. Phân quyền dữ liệu được kiểm tra ở backend: Publisher không thấy đơn người khác; AM/TL/HOD không vượt phạm vi; Partner key không đọc ngoài scope, kể cả sau khi đổi quyền.
3. Gửi đơn trùng, cập nhật trạng thái lặp và retry ghi nhận chi không nhân tiền. Quy tắc tính tiền khớp trước/sau khi tách.
4. Partner đọc báo cáo từ DB riêng; đo bằng truy vấn/nhật ký rằng lượt kéo báo cáo không tạo lượt truy vấn nghiệp vụ tương ứng về Admin/HUB. Worker lỗi rồi chạy lại không mất sự kiện.
5. Postback/tracking thật vẫn giữ nguyên URL và đích hiện hành trong suốt thử nghiệm. Chỉ mock trên lab.
6. Build ghi commit sạch và phiên bản; kiểm tra trực tiếp proxy web về đúng API lab; không có secret thật trong artifact/log/Git.
7. Prod và UAT chính còn trả 200, build không bị thay bởi thử nghiệm. Giới hạn tài nguyên lab vẫn còn.

## 8. Kiểm chứng bàn giao ban đầu

- Đã build binary Go và web từ commit nền sạch; binary ghi `vcs.modified=false`.
- Đã đăng nhập thật qua HTTPS bằng tài khoản tổng hợp của lab; tenant đúng, danh sách đơn rỗng, trình duyệt chỉ gọi API host lab.
- Kiểm tra web trực tiếp `:3720/api/v1/app/release` trả phiên bản lab; đường console/internal/Zalo bị chặn tại host lab.
- Test Go hẹp `TestStatementVATIntegerAmounts` chạy qua helper trên cấu hình test riêng và đạt. Không coi đây là kiểm chứng toàn bộ nghiệp vụ tài chính.
- Đã chạy hết quy trình deploy riêng từ commit sạch, kết thúc `0.1.0-uat.2`, API/web 200. Kiểm tra chín cổng API/web hiện hữu: vẫn 200, mã build web giữ nguyên so với trước khi dựng lab.
- Lịch sử deploy, phiên bản và kết quả mới nhất xem manifest runtime; tài liệu này là bàn giao, không thay thế trạng thái kiểm tra hiện thời.

## 9. Câu giao việc ngắn cho Claude

> Mở `/opt/3rdvn-worktrees/network-lab`, đọc `AGENTS.md` và `docs/NETWORK-LAB-CLAUDE.md`. Làm thử phương án V2: Admin giữ nghiệp vụ; HUB chỉ là cổng thành viên gọi API Admin; Partner cung cấp API từ DB báo cáo riêng. Bắt đầu bằng kiểm kê route và một luồng tạo link → đơn mô phỏng → hoa hồng → báo cáo Partner. Chỉ làm trong Network Lab, không đụng UAT chính/Prod, không đổi URL postback thật, không commit khi chưa được yêu cầu. Dùng helper riêng để kiểm tra/deploy và báo lại phần nào đã chạy thật.
