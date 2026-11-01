// Tích hợp (owner, 2026-10-19): shared pieces of the integration pages — how healthy a project's connection is, the
// postback link built from the project's partner fields, and "x phút trước".

export type IntegrationRow = {
  project_id: string; project: string; advertiser: string; partner?: string
  campaign_id?: string; campaign?: string; code?: string; campaign_on: boolean; config_file?: string
  postback_link: boolean; postback_ok_7d: number; postback_err_7d: number; postback_test_7d: number
  postback_last_at?: string; postback_last_error?: string
  sync_source?: string; sync_on: boolean; sync_last_run?: string; sync_note?: string
  orders_24h: number; orders_7d: number; last_order_at?: string
}

export type Health = { tone: "ok" | "warn" | "bad" | "idle"; label: string; reasons: string[] }

const minutesSince = (iso?: string) => (iso ? (Date.now() - new Date(iso).getTime()) / 60000 : Infinity)

/** How a project's orders arrive and whether that works, with the reasons in words. */
export function healthOf(r: IntegrationRow): Health {
  const bad: string[] = []
  const warn: string[] = []
  if (r.sync_on) {
    if ((r.sync_note ?? "").startsWith("Lỗi")) bad.push(`API đối tác lỗi: ${r.sync_note!.replace(/^Lỗi gọi API:\s*/, "")}`)
    else if (minutesSince(r.sync_last_run) > 20) bad.push(`Đồng bộ API chưa chạy lại từ ${ago(r.sync_last_run)}`)
    const failed = Number(/(\d+) lỗi/.exec(r.sync_note ?? "")?.[1] ?? 0)
    if (failed > 0) warn.push(`${failed} đơn đồng bộ không nhập được`)
  }
  if (r.postback_err_7d > 0) (r.postback_ok_7d === 0 ? bad : warn).push(`${r.postback_err_7d} postback bị từ chối trong 7 ngày${r.postback_last_error ? `: ${r.postback_last_error}` : ""}`)
  if (!r.campaign_on && r.campaign_id) warn.push("Chiến dịch đang tắt")
  if (!r.campaign_id) warn.push("Dự án chưa có chiến dịch")
  if (bad.length) return { tone: "bad", label: "Lỗi", reasons: [...bad, ...warn] }
  if (!r.sync_on && r.postback_ok_7d === 0 && r.postback_test_7d === 0 && r.orders_7d === 0) {
    return { tone: "idle", label: "Chưa nhận đơn", reasons: ["7 ngày qua không có đơn, postback hay đồng bộ API nào", ...warn] }
  }
  if (warn.length) return { tone: "warn", label: "Cần xem", reasons: warn }
  return { tone: "ok", label: "Ổn", reasons: [] }
}

/** "3 phút trước", "2 giờ trước", "5 ngày trước". */
export function ago(iso?: string) {
  const m = minutesSince(iso)
  if (!Number.isFinite(m)) return "chưa có"
  if (m < 1) return "vừa xong"
  if (m < 60) return `${Math.round(m)} phút trước`
  if (m < 60 * 24) return `${Math.round(m / 60)} giờ trước`
  return `${Math.round(m / 60 / 24)} ngày trước`
}

export const stamp = (iso?: string) => (iso ? new Date(iso).toLocaleString("vi-VN", { timeZone: "Asia/Ho_Chi_Minh", hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit", year: "numeric" }) : "")

export const hubStatusLabel: Record<string, string> = { pending: "Chờ duyệt", approved: "Đã duyệt", rejected: "Từ chối", hold: "Tạm giữ", cancelled: "Hủy", paid: "Đã trả" }

/** The fields HUB reads from a postback, in order, with what they mean. */
export const postbackCore = [
  { key: "click_id", label: "Mã click", need: true, desc: "Mã click 3RDVN gửi sang qua link theo dõi; đối tác trả lại nguyên giá trị để biết đơn của thành viên nào." },
  { key: "external_order_id", label: "Mã đơn / mã lead", need: true, desc: "Mã duy nhất của đơn bên đối tác. Gửi lại cùng mã để cập nhật trạng thái." },
  { key: "status", label: "Trạng thái", need: true, desc: "Trạng thái đơn bên đối tác (xem bảng trạng thái)." },
  { key: "sale_amount", label: "Giá trị đơn", need: false, desc: "Số tiền đơn / khoản vay, đơn vị đồng, số nguyên. Bỏ trống nếu là lead." },
  { key: "advertiser_payout", label: "Hoa hồng đối tác trả", need: false, desc: "Hoa hồng đối tác trả 3RDVN cho đơn này, đơn vị đồng. Bỏ trống thì tính theo hợp đồng." },
]

export type ProjectIntegration = {
  fields: Record<string, string>; status: Record<string, string>; parameters: { name: string; macro: string }[]
  partner?: string; partner_label?: string; builtin_status?: Record<string, string> | null; file?: string
}

/** The postback link to give the partner: HUB's field names, the partner's own macros as values. */
export function postbackLink(base: string, token: string, integ: ProjectIntegration | undefined, clickParam = "") {
  if (!token) return ""
  const parts = new Map<string, string>()
  for (const c of postbackCore) {
    const name = integ?.fields?.[c.key] || (c.key === "click_id" ? clickParam : "")
    if (name) parts.set(c.key, `{${name}}`)
  }
  for (const p of integ?.parameters ?? []) if (p.name && p.macro && !parts.has(p.name)) parts.set(p.name, p.macro)
  const query = [...parts].map(([k, v]) => `${encodeURIComponent(k)}=${v}`).join("&")
  return `${base}/api/v1/postbacks/${token}${query ? `?${query}` : ""}`
}
