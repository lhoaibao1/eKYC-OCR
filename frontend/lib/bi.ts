// Shared by the Đối soát report on doisoat.3rdvn.io.vn (pages/bi.vue, components/bi/*): its numbers and dates.

export type PartnerState = "paid" | "partial" | "unpaid"
export type BiRow = {
  id: string; disbursed_at?: string | null; project_id: string; project_name: string; sale_id?: string|null; order: string; campaign_code: string; campaign_name: string; partner: string; partner_id?: string | null
  approved_at: string; month: string; sale_amount: number; partner_state: PartnerState
  partner_owed?: number; partner_got?: number; partner_left?: number
  sale_name: string; tl_name?: string; am_name?: string; mine_total: number; mine_paid: number; mine_ready: number; mine_later: number
  status?:string; biz_status?:string; status_label?:string; status_color?:string; mine_unpaid?: number; commission_state?: "paid" | "partial" | "unpaid" | "none"
  /** Admin only: the whole commission by who gets it (owner, 2026-11-16). */
  level?: string; pub_bonus?: number; tl_bonus?: number; am_bonus?: number; hod_bonus?: number; other_bonus?: number; bonus_total?: number
}
export type ReconcileProject={id:string;name:string;partner:string;status:string;approved_count:number}
export type ReconcileCampaign={id:string;project_id:string;code:string;name:string;approved_count:number}
export type ReconcileData={campaigns:ReconcileCampaign[];period:"all"|"months";projects:ReconcileProject[];generated_at:string;role:"admin"|"am"|"tl"|"member";can_make_orders?:boolean;can_approve_orders?:boolean;can_manage:boolean;can_assign:boolean;from:string;to:string;rows:BiRow[]}
export type BiFile = { id: string; name: string; mime: string; size: number }

/** 2,71 Tỷ · 94,73 Tr · 12,5 N — the report's short money. */
export function short(n: number) {
  const a = Math.abs(n)
  if (a >= 1e9) return `${(n / 1e9).toLocaleString("vi-VN", { maximumFractionDigits: 2 })} Tỷ`
  if (a >= 1e6) return `${(n / 1e6).toLocaleString("vi-VN", { maximumFractionDigits: 2 })} Tr`
  if (a >= 1e3) return `${(n / 1e3).toLocaleString("vi-VN", { maximumFractionDigits: 1 })} N`
  return Math.round(n).toLocaleString("vi-VN")
}
export const full = (n: number) => Math.round(n).toLocaleString("vi-VN")
export const monthLabel = (m: string) => `Th${Number(m.slice(5))}/${m.slice(0, 4)}`
export const day = (s: string) => new Date(s).toLocaleDateString("vi-VN", { day: "2-digit", month: "2-digit", year: "numeric" })
/** Today in Vietnam, yyyy-mm-dd (for date inputs). */
export const today = () => new Intl.DateTimeFormat("en-CA", { timeZone: "Asia/Ho_Chi_Minh" }).format(new Date())
/** "1.250.000" typed by hand → 1250000. */
export const digits = (v: string) => Number(String(v).replace(/\D/g, "")) || 0

/** Saves a table as .xlsx through the API's export (the same one the HUB's tables use). */
export async function saveXlsx(name: string, columns: string[], rows: (string | number)[][]) {
  const res = await fetch("/api/v1/export.xlsx", {
    method: "POST", credentials: "include", headers: { "content-type": "application/json" }, body: JSON.stringify({ name, columns, rows }),
  })
  if (!res.ok) throw new Error((await res.json().catch(() => ({})))?.error?.message || "Không xuất được file")
  const file = /filename="([^"]+)"/.exec(res.headers.get("content-disposition") ?? "")?.[1] ?? `${name}.xlsx`
  const a = document.createElement("a")
  a.href = URL.createObjectURL(await res.blob())
  a.download = file
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}

/** Uploads one file (chứng từ) to a receipt or a statement. */
export async function uploadFinanceFile(kind: "receipt" | "statement" | "order", owner: string, file: File) {
  const body = new FormData()
  body.set("file", file)
  const res = await fetch(`/api/v1/tenant/finance/files?kind=${kind}&owner=${owner}`, { method: "POST", credentials: "include", body })
  if (!res.ok) throw new Error((await res.json().catch(() => ({})))?.error?.message || "Không tải được file")
}
export const fileUrl = (id: string) => `/api/v1/tenant/finance/files/${id}`

/** 1250000 → "Một triệu hai trăm năm mươi nghìn đồng" (số tiền bằng chữ on UNC). */
export function vnMoneyWords(value: number) {
  const n = Math.round(Math.abs(value))
  if (n === 0) return "Không đồng"
  const d = ["không", "một", "hai", "ba", "bốn", "năm", "sáu", "bảy", "tám", "chín"]
  const scale = ["", "nghìn", "triệu", "tỷ", "nghìn tỷ", "triệu tỷ"]
  const read3 = (x: number, full: boolean) => {
    const h = Math.floor(x / 100), t = Math.floor((x % 100) / 10), u = x % 10
    const out: string[] = []
    if (full || h > 0) out.push(d[h]!, "trăm")
    if (t === 0 && u > 0 && (full || h > 0)) out.push("linh", d[u]!)
    else if (t === 1) out.push("mười", ...(u === 5 ? ["lăm"] : u > 0 ? [d[u]!] : []))
    else if (t > 1) out.push(d[t]!, "mươi", ...(u === 1 ? ["mốt"] : u === 4 ? ["tư"] : u === 5 ? ["lăm"] : u > 0 ? [d[u]!] : []))
    else if (u > 0) out.push(d[u]!)
    return out.join(" ")
  }
  const groups: number[] = []
  for (let x = n; x > 0; x = Math.floor(x / 1000)) groups.push(x % 1000)
  const words: string[] = []
  for (let i = groups.length - 1; i >= 0; i--) {
    const g = groups[i]!
    if (g === 0) continue
    words.push(read3(g, i < groups.length - 1), scale[i] ?? "")
  }
  const text = words.filter(Boolean).join(" ").replace(/\s+/g, " ").trim()
  return `${text.charAt(0).toUpperCase()}${text.slice(1)} đồng`
}
