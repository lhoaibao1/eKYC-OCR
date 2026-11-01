import { h } from "vue"
import { dayKey } from "~/lib/format/date"
import { statusBadge } from "~/lib/affiliate/present"

// Every column the member table can show. The Admin picks which ones and their order under
// Cài đặt → Cột hiển thị (saved per unit); the list API sends all of these fields.
export type MemberColumn = { key: string; label: string; cell?: (row: Record<string, unknown>) => unknown }

export const kycLabels: Record<string, { label: string; tone: string }> = {
  none: { label: "Chưa định danh", tone: "#6b7280" },
  pending: { label: "Chờ phê duyệt định danh", tone: "#d97706" },
  approved: { label: "Đã phê duyệt", tone: "#16a34a" },
  rejected: { label: "Cần chụp lại", tone: "#dc2626" },
  exempt: { label: "Miễn định danh", tone: "#0284c7" },
}

const mono = (v: unknown) => (v ? h("span", { style: "font-family: ui-monospace, monospace; font-weight: 600" }, String(v)) : "—")
const vnDay = (v: unknown) => (dayKey(v) ? dayKey(v).split("-").reverse().join("/") : "—")
const text = (v: unknown) => (v === undefined || v === null || v === "" ? "—" : String(v))

export const memberColumns: MemberColumn[] = [
  { key: "rd_code", label: "Mã NV", cell: (r) => mono(r.rd_code) },
  { key: "uid_code", label: "UID", cell: (r) => mono(r.uid_code) },
  { key: "name", label: "Họ tên" },
  { key: "phone", label: "Số điện thoại" },
  { key: "email", label: "Email" },
  { key: "id_number", label: "CCCD" },
  { key: "role", label: "Vai trò" },
  { key: "manager_name", label: "Quản lý trực tiếp" },
  { key: "team_lead_name", label: "TeamLead" },
  { key: "am_name", label: "AM" },
  { key: "hod_name", label: "HOD" },
  { key: "team", label: "Team" },
  { key: "region", label: "Vùng" },
  { key: "channel", label: "Kênh" },
  {
    key: "kyc_status",
    label: "Định danh",
    cell: (r) => {
      const k = kycLabels[String(r.kyc_status ?? "none")] ?? kycLabels.none!
      return h("span", { style: `color:${k.tone};font-weight:600;white-space:nowrap` }, k.label)
    },
  },
  { key: "status", label: "Trạng thái", cell: (r) => statusBadge(r.status) },
  { key: "date_of_birth", label: "Ngày sinh", cell: (r) => vnDay(r.date_of_birth) },
  { key: "id_issue_date", label: "Ngày cấp CCCD", cell: (r) => vnDay(r.id_issue_date) },
  { key: "id_issue_place", label: "Nơi cấp" },
  { key: "address", label: "Địa chỉ" },
  { key: "tax_code", label: "Mã số thuế" },
  { key: "bank_name", label: "Ngân hàng" },
  { key: "bank_account_number", label: "Số tài khoản" },
  { key: "bank_account_name", label: "Chủ tài khoản" },
  { key: "created_at", label: "Ngày tham gia", cell: (r) => vnDay(r.created_at) },
]

export const memberColumnByKey = new Map(memberColumns.map((c) => [c.key, c]))
export const cellText = text
