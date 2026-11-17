import { baseStatusLabels } from "~/composables/useOrderStatuses"
import { day, full } from "~/lib/bi"

// One case (conversion) as GET /reconcile/conversions and /reconcile/search return it, and the fields its detail
// popup (BiCaseDetail) shows — shared by the Conversion and Tìm kiếm pages.
export type Conv = {
  id: string; order: string; campaign_code: string; campaign_name: string; project_name: string; partner: string; sale_name: string; sale_code?: string
  status: string; biz_status?: string; sale_amount: number; advertiser_payout: number; publisher_commission: number
  created_at: string; approved_at?: string; updated_at: string; source?: string
  lead: Record<string, string>; params?: Record<string, string>; manual: boolean; manual_note?: string
  // Tìm kiếm only (owner, 2026-11-16): managers above the sale (nearest first), the commission level, who earns what.
  line?: CasePerson[]; level?: string; split?: CasePerson[]
}
export type CasePerson = { name: string; role: string; amount?: number }
// "TeamLead Nguyễn A · AM Trần B"
export const lineText = (line?: CasePerson[]) => (line?.length ? line.map((p) => `${p.role ? p.role + " " : ""}${p.name}`).join(" · ") : "—")
export type LeadCol = { key: string; label: string }
export type CaseField = { label: string; value: string; group?: "lead" | "param" }

export const STATUS_OPTS = ["pending", "hold", "approved", "paid", "rejected", "cancelled"].map((v) => ({ value: v, label: v === "paid" ? "Đã giải ngân" : baseStatusLabels[v]?.split(" (")[0] ?? v }))
const SOURCES: Record<string, string> = { manual: "Thêm thủ công", landing: "Landing page", accesstrade: "Đồng bộ ACCESSTRADE", json: "Đồng bộ API" }
export const when = (iso?: string) => (iso ? day(iso) : "—")

export function caseFields(c: Conv, cols: LeadCol[], statusName: string): CaseField[] {
  const base: CaseField[] = [
    { label: "Chiến dịch", value: `${c.campaign_code} — ${c.campaign_name}` }, { label: "Dự án", value: c.project_name },
    { label: "Trạng thái lead", value: statusName }, { label: "Giải ngân", value: `${full(c.sale_amount)} đ` },
    { label: "Ngày tạo", value: when(c.created_at) }, { label: "Ngày giải ngân", value: when(c.approved_at) },
    { label: "Cập nhật lần cuối", value: c.updated_at ? new Date(c.updated_at).toLocaleString("vi-VN") : "—" },
    { label: "Nguồn", value: c.manual ? "Thêm thủ công" : SOURCES[c.source ?? ""] ?? (c.source || "Postback / đồng bộ") },
    { label: "Sale", value: c.sale_name ? (c.sale_code ? `${c.sale_name} · ${c.sale_code}` : c.sale_name) : "" },
    { label: "Hoa hồng phải chi", value: `${full(c.publisher_commission)} đ` },
    { label: "Đối tác", value: c.partner }, { label: "Đối tác phải trả", value: `${full(c.advertiser_payout)} đ` },
  ]
  if (c.manual) base.push({ label: "Lý do thêm thủ công", value: c.manual_note || "—" })
  const lead = cols.map((f) => ({ label: f.label, value: c.lead[f.key] ?? "", group: "lead" as const }))
  const shown = new Set(cols.map((f) => f.key))
  const extra = Object.entries(c.params ?? {}).filter(([k]) => !shown.has(k) && !k.startsWith("manual") && k !== "sync_source").map(([k, v]) => ({ label: k, value: v, group: "param" as const }))
  return [...base, ...lead, ...extra]
}
