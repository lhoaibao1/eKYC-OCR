/** Display copy only. API values, paths, and identifiers stay English. */

const STATUS: Record<string, string> = {
  active: "Đang hoạt động",
  inactive: "Ngừng hoạt động",
  pending: "Chờ xử lý",
  approved: "Đã duyệt",
  rejected: "Từ chối",
  disabled: "Đã tắt",
  enabled: "Đang bật",
  paid: "Đã trả",
  hold: "Tạm giữ",
  cancelled: "Đã hủy",
  canceled: "Đã hủy",
  invited: "Đã mời",
  paused: "Tạm dừng",
  open: "Mở",
  approval: "Cần duyệt",
  accepted: "Đã nhận",
  configured: "Đã nối",
  unconfigured: "Chưa nối",
  error: "Lỗi",
  earning: "Ghi nhận",
  clawback: "Thu hồi",
  adjustment: "Điều chỉnh",
  payout: "Chi trả",
  fixed: "Cố định",
  percent: "Phần trăm",
  tier: "Bậc",
  ended: "Đã kết thúc",
  suspended: "Tạm ngưng",
  trial: "Dùng thử",
  expired: "Hết hạn",
  revoked: "Đã thu hồi",
  verified: "Đã xác minh",
  read: "Đã đọc",
  unread: "Chưa đọc",
  settled: "Đã chốt",
  payable: "Có thể chi",
  reversed: "Đã đảo",
  draft: "Nháp",
  archived: "Đã lưu trữ",
  processing: "Đang xử lý",
  failed: "Thất bại",
  delivered: "Đã gửi",
  success: "Thành công",
}

const LICENSE: Record<string, string> = {
  TRIAL: "Dùng thử",
  ACTIVE: "Đang hiệu lực",
  SUSPENDED: "Tạm ngưng",
  EXPIRED: "Hết hạn",
  CANCELLED: "Đã hủy",
}

export function statusLabel(status: unknown): string {
  const raw = String(status ?? "")
  if (!raw || raw === "—") return "—"
  if (LICENSE[raw]) return LICENSE[raw]
  return STATUS[raw.toLowerCase()] ?? raw.replaceAll("_", " ")
}

const MODULES: Record<string, string> = {
  dashboard: "Tổng quan",
  advertisers: "Nhà quảng cáo",
  projects: "Dự án",
  campaigns: "Chiến dịch",
  publishers: "Publisher",
  tracking: "Link theo dõi",
  clicks: "Lượt click",
  conversions: "Chuyển đổi",
  postback: "Postback",
  finance: "Tài chính",
  payments: "Thanh toán",
  reports: "Báo cáo",
  notifications: "Thông báo",
  settings: "Cài đặt",
  white_label: "Thương hiệu",
  deeplink: "Deeplink",
  utm: "UTM",
  leads: "Lead",
  api: "API",
  advanced_rbac: "Phân quyền nâng cao",
  fraud: "Gian lận",
  custom_domain: "Tên miền riêng",
  audit: "Nhật ký",
}

export function moduleLabel(module: string): string {
  return MODULES[module] ?? module
}

/** Display name only. Stored plan name wins unless it is the English seed label. */
export function planLabel(code: string, name?: string): string {
  const stored = (name || "").trim()
  if (code === "network" && (stored === "" || stored === "network" || stored === "Network")) return "Mạng lưới"
  return stored || code
}

const API_MESSAGE: Record<string, string> = {
  "invalid credentials": "Email hoặc mật khẩu không đúng.",
  "sign in required": "Bạn cần đăng nhập để tiếp tục.",
  tenant_required: "Hãy chọn doanh nghiệp trước khi tiếp tục.",
  "no license": "Doanh nghiệp chưa có giấy phép.",
  "module is not licensed": "Module này chưa có trong giấy phép.",
  "missing permission": "Bạn không có quyền thực hiện thao tác này.",
  "invalid json": "Dữ liệu gửi lên không đúng định dạng.",
  "invalid id": "Mã không hợp lệ.",
  "invalid status": "Trạng thái không hợp lệ.",
  "invalid integration status": "Trạng thái kết nối không hợp lệ.",
  "invalid membership status": "Trạng thái tham gia chiến dịch không hợp lệ.",
  "invalid campaign status": "Trạng thái chiến dịch không hợp lệ.",
  "invalid eligibility": "Điều kiện tham gia không hợp lệ.",
  "invalid commission": "Cấu hình hoa hồng không hợp lệ.",
  "invalid cap": "Giới hạn chuyển đổi không hợp lệ.",
  "invalid member id": "Mã thành viên không hợp lệ.",
  "invalid api credentials": "API Key hoặc Secret không đúng.",
  "invalid payload": "Dữ liệu gửi lên không hợp lệ.",
  "invalid postback payload": "Dữ liệu Postback không hợp lệ.",
  "invalid postback token": "Token Postback không đúng.",
  "tenant not found": "Không tìm thấy doanh nghiệp.",
  "domain not found": "Không tìm thấy tên miền.",
  "api license not found": "Không tìm thấy API License.",
  "campaign not found": "Không tìm thấy chiến dịch.",
  "project not found": "Không tìm thấy dự án.",
  "publisher not found": "Không tìm thấy Publisher.",
  "tracking link not found": "Không tìm thấy link theo dõi.",
  "campaign is not active": "Chiến dịch không đang hoạt động.",
  "not a member of this tenant": "Tài khoản không thuộc doanh nghiệp này.",
  "tenant is suspended": "Doanh nghiệp đang bị tạm ngưng.",
  "already a member": "Người này đã là thành viên.",
  "role name exists": "Tên vai trò đã tồn tại.",
  "member not found": "Không tìm thấy thành viên.",
  "cannot remove the last protected admin": "Không thể gỡ quản trị viên được bảo vệ cuối cùng.",
  "unknown permission": "Quyền không tồn tại.",
  "publisher is not approved in this tenant": "Publisher chưa được duyệt trong doanh nghiệp này.",
  "publisher is not approved for this campaign": "Publisher chưa được duyệt cho chiến dịch này.",
  "tracking is not licensed": "Theo dõi chưa có trong giấy phép.",
  "postback is not licensed": "Postback chưa có trong giấy phép.",
  "approved conversion requires a publisher": "Chuyển đổi đã duyệt phải gắn với một Publisher.",
  "publisher_id is required": "Cần chọn Publisher.",
  "Idempotency-Key is required": "Cần mã Idempotency-Key.",
  "idempotency key was used with a different total": "Mã này đã dùng với một số tiền khác.",
  "no payable earnings": "Không có hoa hồng đủ điều kiện thanh toán.",
  "server total does not match the requested amount": "Tổng trên máy chủ không khớp số tiền yêu cầu.",
  "publisher_id, amount, reason, and idempotency_key are required": "Cần Publisher, số tiền, lý do và mã idempotency.",
  "status must be active or inactive": "Trạng thái chỉ được là đang hoạt động hoặc ngừng hoạt động.",
  "status must be active or suspended": "Trạng thái chỉ được là đang hoạt động hoặc tạm ngưng.",
  "status must be active or revoked": "Trạng thái chỉ được là đang hoạt động hoặc đã thu hồi.",
  "tenant_id is required": "Cần chọn doanh nghiệp.",
  "tenant_id and title are required": "Cần doanh nghiệp và tiêu đề.",
  "hostname already exists": "Tên miền này đã tồn tại.",
  "kind must be subdomain or custom": "Loại tên miền phải là subdomain hoặc tên miền riêng.",
  "version must be SemVer without build metadata": "Version phải là SemVer, không có hậu tố build.",
  "invalid channel": "Kênh phát hành không hợp lệ.",
  "only a draft can be edited": "Chỉ bản nháp mới sửa được.",
  "invalid release transition": "Không chuyển được trạng thái này.",
  "partner channel cannot publish a pre-release": "Kênh PARTNER không phát hành bản -rc.",
  "version already exists on this channel": "Version này đã có trên kênh đó.",
  "release not found": "Không tìm thấy bản phát hành.",
  "unknown module": "Module không tồn tại.",
  "domain must be a hostname": "Domain phải là tên miền, không phải địa chỉ IP.",
  "invalid instance transition": "Không chuyển được trạng thái máy cài này.",
  "installation cannot choose this channel": "Máy cài không được tự chọn kênh nội bộ.",
  "instance already registered": "API License này đã gắn với một máy cài.",
  "domain already registered": "Domain này đang gắn với một máy cài đang hoạt động.",
  "instance not found": "Không tìm thấy máy cài.",
  "license not found": "Không tìm thấy bản quyền.",
  "license does not match api license": "Bản quyền không thuộc API License này.",
  "api license is not active": "API License không còn hiệu lực.",
  "instance is not active": "Máy cài không đang hoạt động.",
  "instance is revoked": "Máy cài đã bị thu hồi.",
  "license_id, api_license_id, domain, and current_version are required": "Cần bản quyền, API License, domain và version.",
  "license_id, domain, and current_version are required": "Cần bản quyền, domain và version.",
  "current_version is required": "Cần version hiện tại.",
  "domain is required": "Cần domain.",
  "missing control-plane permission": "Bạn không có quyền trên 3RDVN CONTROL.",
  "signing key is not configured": "Chưa cấu hình khóa ký phát hành.",
  "artifact already attached": "Bản phát hành này đã có gói. Muốn đổi nội dung thì tạo version mới.",
  "retired release cannot take an artifact": "Bản đã rút không nhận gói.",
  "artifact is too large": "Gói vượt quá dung lượng cho phép.",
  "file is required": "Cần chọn file gói.",
  "archive is unsafe": "Gói không an toàn hoặc tên file không hợp lệ.",
  "package version does not match the release": "Version trong gói không khớp bản phát hành.",
  "artifact not found": "Chưa có gói cho bản phát hành này.",
  "no update is available": "Không có bản cập nhật.",
  "release is not eligible": "Bản này không được phép tải.",
  "checksum mismatch": "Gói không còn nguyên vẹn.",
  "signature mismatch": "Chữ ký gói không hợp lệ.",
  "update execution is not configured": "Máy này chưa bật thực thi cập nhật.",
}

export function localizeMessage(message: string): string {
  const trimmed = message.trim()
  if (!trimmed) return "Có lỗi xảy ra."
  if (API_MESSAGE[trimmed]) return API_MESSAGE[trimmed]
  if (trimmed.startsWith("unknown permission")) return "Quyền không tồn tại."
  if (/[àáạảãăằắặẳẵâầấậẩẫèéẹẻẽêềếệểễìíịỉĩòóọỏõôồốộổỗơờớợởỡùúụủũưừứựửữỳýỵỷỹđ]/i.test(trimmed)) return trimmed
  return `Có lỗi xảy ra (${trimmed}).`
}
