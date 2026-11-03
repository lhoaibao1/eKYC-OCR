# Bàn giao — tách UAT/Prod và tách App Đối soát (2026-11-03)

Viết cho AI (hoặc người) làm tiếp. Thay bản bàn giao 2026-11-02 của agent rà soát code (việc của họ đã commit, còn
lại nằm ở `CODE_REVIEW.md`). Nhánh `lifecycle/v1.0.1-real-vps`, HEAD `02c306c`, **cây sạch, chưa có tag, chưa deploy gì
lên UAT hay Prod trong phiên này.**

**Đọc theo thứ tự:** `AGENTS.md` mục "QUY TẮC BẮT BUỘC" → `CLAUDE.md` → `docs/DOISOAT_TACH_RIENG.md` (spec, mục 10 là trạng
thái) → file này → `docs/split-scripts-draft/README-split-scripts.md`.

## 0. Bẫy môi trường — đọc trước khi chạy lệnh

- Phiên làm việc trước chạy trên máy phụ `linux29842`, **không phải VPS**. `/home/developer/remote/3RD-CMS` ở đó là ổ
  **sshfs** gắn từ `/opt/3rdvn-affiliate-saas` của VPS Prod. File và commit là của VPS thật, nhưng máy đó không có
  systemd, `/opt/3rdvn-*`, nginx, Go. Kiểm tra bạn đang ở đâu: `hostname; ls /opt; mount | grep 3RD-CMS`.
- Nếu bạn chạy **trên VPS** thì có sẵn Go, `scripts/heavy`, systemd — làm được các việc ở mục 3 mà phiên trước không làm
  được. Nếu bạn chạy ở máy phụ: **không `npm install` / build trong thư mục sshfs** (hàng chục nghìn file nhỏ qua mạng,
  chậm và ghi rác vào ổ Prod). `git archive HEAD | tar -x -C <thư mục local>` rồi build ở đó.
- `git` báo "dubious ownership" khi khác user: dùng `git -c safe.directory=<repo> …`, đừng sửa cấu hình global.
- Không `git reset --hard` / `git clean`; chỉ commit khi chủ sản phẩm cho phép (phiên này được cho phép commit phần mình
  làm; chủ sản phẩm nói "cứ làm miễn an toàn, không hỏi lại" cho việc tách, **không** bao gồm đẩy Prod).
- Còn sót vài mục `commission/frontend/node_modules` trên ổ Prod (đã `.gitignore`): `rm -rf` nó khi tiện.

## 1. Quyết định của chủ sản phẩm (2026-11-03)

1. App Đối soát có **DB riêng**, lấy số liệu từ HUB **qua API**; thư mục code riêng `commission/` (chủ sản phẩm gõ
   "/conmission", spec đang dùng `commission/` — hỏi lại nếu muốn đổi tên, ví dụ `doisoat/`). Cùng repo, không import code HUB.
2. Đăng nhập Đối soát gọi API HUB, **chỉ người được cấp quyền** (`doisoat.access`, mặc định Admin).
3. HUB giữ **lịch chi hoa hồng**, ví, cách tính hoa hồng (`orderEarnings`); màn sửa lịch chi ở Đối soát, sửa qua API.
4. **Lệnh chi**: Kế toán lập → Giám đốc duyệt trên Đối soát → Đối soát gọi HUB đánh dấu đã chi (HUB giữ ví / số dư).
5. Trang **Đối soát chỉ xem trong HUB** (`/doi-soat`) **giữ lại cho thành viên**, tạm thời, chưa có phương án lâu dài.
6. **Mail** đối soát nhân sự: để riêng, chưa đụng.
7. Tách trước, hoàn thiện sau, làm ở UAT. Tách **UAT khỏi Prod**: UAT build từ một commit cụ thể, Prod chỉ nhận bản đã
   qua UAT khi tag khớp commit (đã ghi vào AGENTS.md §1).

## 2. Đã làm (commit)

| Commit | Nội dung |
|---|---|
| `cce4c3a`, `1b1c82e` | `commission/frontend/`: app Nuxt riêng của Đối soát. `nuxt build` OK, `/`, `/bi`, `/auth/reconcile` trả 200 khi chạy thử cục bộ. `typecheck` còn 13 lỗi, đều là bản sao y nguyên từ HUB (BiMemberStatements, BiOrders, BiPayoutPlans, lib/passkey.ts) + `nuxt.config.ts` thiếu `@types/node`. **Chưa** nối vào deploy; vẫn gọi API Đối soát hiện tại qua `DOISOAT_API`. |
| `77734ad`, `db4cc91` | Việc của agent rà soát code: payOS, giới hạn đăng nhập, `safe_go.go` (Supervise/goSafe), `scripts/check`, CI, `CODE_REVIEW.md`. |
| `f29e52a` | `scripts/deploy-uat-v2`, `scripts/promote-uat-v2`, `scripts/test-v2-tree-sha` (**chưa nối, không có quyền chạy, chưa chạy lần nào**). Đã qua 3 lượt soát độc lập; xem README trong `docs/split-scripts-draft/`. |
| `bdaa4aa` | Màn Phát hành chạy được `promote-uat-v2`, **tắt mặc định** (`HUB_PROMOTE_V2=1` mới bật; `TestPromoteV2DefaultOff` chứng minh). Console phải **build lại** (`/opt/3rdvn-uat/console/api`) mới có hiệu lực. |
| `02c306c` | API nội bộ HUB giai đoạn 1: `/internal/doisoat/v1/{ping,users/{id}/access,cases}`, tắt mặc định (cần `HUB_INTERNAL_DOISOAT_TOKEN`), loopback, quyền mới `doisoat.access`. |
| `d941432`, `44733da` | AGENTS.md (rule mới), `config/release.json` (ghi chú 2.1.12 / 2.1.13). |

Kiểm chứng đã chạy (máy phụ, Go 1.26.10): `gofmt`, `go build ./backend/server/ ./backend/cmd/api/`, `go vet`, test
`InternalDoisoat|PromoteV2|ConsoleV2` đều pass. **Chưa chạy:** mọi thứ cần DB (câu SQL của `/cases`, `/users/{id}/access`),
mọi script v2, mọi thứ cần systemd.

Trạng thái môi trường lúc 2026-11-03 04:55 UTC (ghi lại từ AGENTS.md, **chưa kiểm lại**): Prod HUB desktop 2.1.13 / PWA
2.1.12; Đối soát Prod 1.0.18; UAT HUB 2.1.14-uat.1 (build từ cây bẩn của agent rà soát — **trước** khi các thay đổi đó
được commit, nên chưa truy được về commit); Đối soát UAT 1.0.18-uat.2.

## 3. Việc tiếp theo, theo thứ tự (cần VPS)

1. **Kiểm tra `HUB_ENV` / `HUB_ROLE` của mọi service**, không in secret. Với mỗi unit `3rdvn-*.service`:
   `systemctl show -p Environment <unit> | tr ' ' '\n' | grep -E '^(Environment=)?(HUB_ENV|HUB_ROLE)='`, và chắc chắn nhất
   là `tr '\0' '\n' < /proc/$(systemctl show -p MainPID --value <unit>)/environ | grep -E '^(HUB_ENV|HUB_ROLE)='`.
   Mong đợi: mọi UAT có `HUB_ENV=uat`; Đối soát có `HUB_ROLE=doisoat`; Prod có thể **chưa đặt gì**. Không `cat` `.env`.
2. **Mặc định an toàn cho `HUB_ENV`** (hiện thiếu `HUB_ENV=uat` thì UAT gửi mail / Zalo / chi tiền thật). Làm **2 bản phát
   hành**, không đổi cùng lúc: (a) đặt `HUB_ENV=prod` cho Prod trước (drop-in), restart, xác nhận log; thêm kiểm tra khi khởi
   động từ chối chạy nếu tên DB có "uat" mà `HUB_ENV` ≠ `uat` (và ngược lại), gom cả 2 chỗ đọc `HUB_ENV` trực tiếp
   (`ember_studio.go:28`, `ember_voice.go:68`) vào một chỗ; (b) rồi mới đổi mặc định "không đặt" → chặn gửi ra ngoài.
   Thiết kế chi tiết nằm trong lịch sử phiên (kiểu `Env()` trả `prod|uat|unknown`, `HUB_PROD_DB` tùy chọn); viết lại nếu cần.
3. **Kiểm tra Đối soát UAT dùng DB nào.** Bảng trong CLAUDE.md ghi "UAT data", nhưng `deploy-doisoat-uat` không kiểm tra
   tên DB như `uat-refresh` (bắt buộc `hub_uat`). Nếu nó trỏ vào DB Prod thì nó ghi được vào bảng tiền Prod.
4. ~~Chạy thử `deploy-uat-v2`~~ **Đã chạy 2026-11-03** (Claude trên VPS): UAT = **2.1.14-uat.2**, commit `c232cbe`, có
   `.release.json`; thử quay lại bản cũ (giả health lỗi) đạt. Sửa 2 lỗi của script (worktree không có dấu commit → dùng
   `git clone --shared`; `git clean -e '!node_modules'` phá node_modules → dời ra rồi dời về). Phát hiện
   `frontend/components/data/` chưa từng có trong git → đã thêm. Chi tiết: README trong `docs/split-scripts-draft/`.
   Từ giờ **đừng chạy `scripts/deploy-uat` cũ xen vào** (không có khóa chung); bản cũ build cây đang sửa, không có dấu commit.
5. Khi 4 chạy tốt: rebuild console, đặt `HUB_PROMOTE_V2=1` **chỉ khi chủ sản phẩm đồng ý**, thử một lượt promote trên môi
   trường thử. Việc **đẩy Prod thật** chỉ khi chủ sản phẩm bấm nút hoặc nói "đẩy prod".
6. Đưa **systemd + nginx của UAT và Đối soát vào `deploy/`** (hiện chỉ có trên VPS, không versioned).
7. Bật API nội bộ (nếu tiếp tục giai đoạn 1): **thứ tự bắt buộc** — (i) nginx `location /internal/ { return 404; }` cho mọi host
   public (app, uat-app, doisoat); (ii) rồi mới đặt `HUB_INTERNAL_DOISOAT_TOKEN` (mỗi môi trường một token, trong `secrets/`);
   (iii) thử `/ping`, `/cases`, `/users/{id}/access` từ VPS trên **UAT** (câu SQL chưa chạy lần nào).
8. Giai đoạn 1 còn lại (xem `docs/DOISOAT_TACH_RIENG.md` §5, §10): các lệnh ghi — gán case, sửa ngày duyệt, chốt biên bản
   (thay `UPDATE earnings SET due_on`), giữ chỗ / nhả / đánh dấu đã chi yêu cầu rút (**sửa luôn lỗi chi hai lần #3 và lệnh
   chi không nguyên tử #1 trong CODE_REVIEW**), `earnings/quote`, `payout-plans`, `members`, `commission-table`, `catalog`,
   webhook sự kiện, `Idempotency-Key`. Rồi giai đoạn 2–3: backend `commission/` + DB riêng (`doisoat`, `doisoat_uat`) —
   tạo DB trên VPS cần chủ sản phẩm đồng ý.
9. Các việc cũ còn mở (AGENTS.md "Bàn giao 2026-11-03" §2.1–2.2): **8 phiếu chi tự động sai** chưa hủy (script
   `/opt/3rdvn-doisoat/prod-fix-2026-11-01/cancel-auto-slips.sql`, dòng `slips to cancel` phải = 8, **chủ sản phẩm tự chạy**,
   AI không ghi DB Prod); **hoa hồng SFINANCE vẫn 1,5%** sau HUB 2.1.12, chưa rõ vì sao (xem `RunPricingCatchUp`, và
   hoa hồng bị khóa `settled` bởi 8 phiếu trên); banner Prod cần chủ sản phẩm up lại ảnh và bấm Lưu.

## 4. Lỗi / điểm cần nhớ

- **VAT số âm lệch:** `frontend/lib/biMoney.ts` (`Math.floor`) và `statementVAT` (`backend/server/finance_accounting.go`, phép
  chia cắt về 0) làm tròn khác nhau khi số tiền âm. Ví dụ -15.000 với 10%: JS ra -2.500, đúng phải -1.500. Số dương khớp.
  Chỉ ảnh hưởng nếu số tính VAT có thể âm (điều chỉnh trừ). Chưa hỏi chủ sản phẩm, chưa sửa. Sửa phải qua một file test
  vector chung cho Go và JS.
- **Mặc định `HUB_ENV` không an toàn** (mục 3.2) và **Đối soát Prod/UAT chung tên miền**, phân biệt bằng cookie `hub_env=uat`.
- **`config/release.json` bị mỗi lần đẩy Prod sửa lại** trong cây repo → cây luôn bẩn; kế hoạch là chuyển trạng thái phát
  hành ra ngoài repo (`RELEASE_STATE_DIR`, backend còn đọc `config/release.json` tương đối — `app_release.go`).
- Rollback của cả hai script v2 **không hoàn tác thay đổi DB** mà API mới tự chạy khi khởi động (`ensure…`).
- Còn 13 lỗi typecheck của `commission/frontend`, `UpdateGate` / `useReleases` vẫn chọn kênh mobile/desktop theo `usePhone`
  (Đối soát nên cố định "desktop"); `commission/frontend` còn mang vài file giao diện điện thoại của HUB (`usePhone`, `mascot`).
- Test HUB chạy chỉ trên DB `_test` (`unset DATABASE_URL`), xem CLAUDE.md. Test mới của phiên này không cần DB.
- Công cụ Go tạm của phiên trước nằm ở thư mục scratchpad của phiên đó và sẽ mất; trên VPS dùng Go có sẵn.

## 5. Câu hỏi còn mở cho chủ sản phẩm

1. Tên thư mục: `commission/` (đang dùng), `conmission/` (như đã gõ) hay `doisoat/`? Trong HUB đã có nhiều thứ tên "commission"
   (Khoán / Chia) nên `doisoat/` dễ phân biệt hơn.
2. Thông báo `ds.*`: chỉ trong app Đối soát, hay cả trong HUB?
3. VAT số âm: biên bản có bao giờ có số tính VAT âm không?
4. Khi nào chuyển Prod ra khỏi cây source sang `/opt/3rdvn-prod` (cần khung giờ tạm ngưng vài phút)?
5. Có cho đặt `HUB_ENV=prod` cho Prod và bật `HUB_PROMOTE_V2` không (sau khi thử UAT)?
