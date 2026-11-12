import type { Component } from "vue"
import { Baby, Car, Clapperboard, Coffee, CreditCard, Gamepad2, Gem, Gift, GraduationCap, HeartPulse, House, PawPrint, Plane, Shirt, ShoppingBasket, Smartphone, Sparkles, Tag } from "lucide-vue-next"
import { formatMinor } from "~/lib/format/money"

// One commission level. Percent is kept in bps (245 = 2,45 %), money in đồng, so later bonus rules can use them.
// from_minor / to_minor (owner, 2026-11-07, Mời CTV): the order-value range of a tier, only on the Mời CTV campaign
// (offer.referral); 0 / 0 everywhere else, to_minor = 0 = no upper limit.
export type OfferRate = { label: string; channel: "" | "web" | "app"; kind: "percent" | "fixed"; rate_bps: number; amount_minor: number; from_minor?: number; to_minor?: number; note: string }
export type OfferArt = { url: string; thumb: string }
export type OfferContent = {
  banner_url: string
  thumb_url?: string
  banners?: OfferArt[]
  category: string
  badge: string
  settlement_cycle: string
  payment_schedule: string
  commission_rates: OfferRate[]
  sections: Record<string, string>
  labels?: { text: string; url: string }[] // extra chips in the hero meta row, optionally linked
  highlights?: string[] // the catalog card's tags, chosen by the admin: hot | featured | top_pay | new
  effect?: string // the effect drawn inside the card: "" | fireworks | confetti
  referral?: boolean // read-only: this is the Mời CTV campaign, its table rows are order-value tiers
}
export type OfferStats = {
  days: number
  clicks: number
  conversions: number
  approved: number
  cvr: number | null
  epc_minor: number | null
  approval_rate: number | null
}

export const offerSections = [
  { key: "intro", label: "Giới thiệu chung" },
  { key: "commission_policy", label: "Chính sách hoa hồng" },
  { key: "conditions", label: "Điều kiện ghi nhận" },
  { key: "cookies", label: "Chính sách Cookies" },
  { key: "cancel_reasons", label: "Lý do hủy" },
  { key: "traffic_rules", label: "Quy định về traffic" },
] as const

type Side = { model?: string; fixed_minor?: number; rate_bps?: number }

const percent = new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 2 })

/** The publisher payout as the catalog shows it: "2,45 %", "50.000 ₫" or "Theo bậc". */
export function offerPayout(commission: unknown): string {
  const side = (commission as { publisher?: Side } | null)?.publisher
  if (!side || typeof side !== "object") return "Chưa đặt"
  if (side.model === "percent") return `${percent.format((Number(side.rate_bps) || 0) / 100)} %`
  if (side.model === "fixed") return formatMinor(side.fixed_minor ?? 0)
  if (side.model === "tier") return "Theo bậc"
  return "Chưa đặt"
}

/**
 * The headline commission. The levels an admin typed on the offer page win (one level → its value, several →
 * "Lên đến" the highest); without levels it is the payout configured on the campaign.
 */
export function offerHeadline(commission: unknown, rates?: OfferRate[] | null): { text: string; unit: string } {
  const list = (rates ?? []).filter((r) => (r.kind === "percent" ? r.rate_bps > 0 : r.amount_minor > 0))
  if (list.length) {
    const pcts = list.filter((r) => r.kind === "percent")
    const fixed = list.filter((r) => r.kind === "fixed")
    const top = (xs: OfferRate[]) => xs.reduce((a, b) => ((b.kind === "percent" ? b.rate_bps : b.amount_minor) > (a.kind === "percent" ? a.rate_bps : a.amount_minor) ? b : a))
    const parts = [pcts.length ? rateValue(top(pcts)) : "", fixed.length ? rateValue(top(fixed)) : ""].filter(Boolean)
    const many = list.length > 1 && new Set(list.map(rateValue)).size > 1
    return { text: (many ? "Lên đến " : "") + parts.join(" · "), unit: !pcts.length ? " / Đơn" : "" }
  }
  const model = (commission as { publisher?: { model?: string } } | null)?.publisher?.model
  return { text: offerPayout(commission), unit: model === "tier" || offerPayout(commission) === "Chưa đặt" ? "" : " / Đơn" }
}

export function offerDate(value: unknown): string {
  if (typeof value !== "string" || !value) return ""
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ""
  return new Intl.DateTimeFormat("vi-VN", { day: "2-digit", month: "2-digit", year: "numeric" }).format(date)
}

export function offerPeriod(row: Record<string, unknown>): string {
  const from = offerDate(row.starts_at) || offerDate(row.created_at)
  const to = offerDate(row.ends_at) || "Nay"
  return from ? `${from} - ${to}` : ""
}

export function formatCount(value: unknown): string {
  return new Intl.NumberFormat("vi-VN").format(Number(value) || 0)
}

export function blankOffer(): OfferContent {
  return { banner_url: "", category: "", badge: "", settlement_cycle: "", payment_schedule: "", commission_rates: [], sections: {}, labels: [], highlights: [], effect: "" }
}

export type Industry = { id: string; name: string; icon: string }

// Icons an admin can pick for an industry. The key is what the API stores.
export const industryIcons: { key: string; label: string; icon: Component }[] = [
  { key: "basket", label: "Mua sắm", icon: ShoppingBasket },
  { key: "gem", label: "KOC/KOL", icon: Gem },
  { key: "coffee", label: "Ăn uống", icon: Coffee },
  { key: "card", label: "Tài chính", icon: CreditCard },
  { key: "film", label: "Giải trí", icon: Clapperboard },
  { key: "plane", label: "Du lịch", icon: Plane },
  { key: "game", label: "Game", icon: Gamepad2 },
  { key: "school", label: "Giáo dục", icon: GraduationCap },
  { key: "beauty", label: "Làm đẹp", icon: Sparkles },
  { key: "shirt", label: "Thời trang", icon: Shirt },
  { key: "health", label: "Sức khỏe", icon: HeartPulse },
  { key: "phone", label: "Công nghệ", icon: Smartphone },
  { key: "home", label: "Nhà cửa", icon: House },
  { key: "car", label: "Xe cộ", icon: Car },
  { key: "gift", label: "Quà tặng", icon: Gift },
  { key: "baby", label: "Mẹ và bé", icon: Baby },
  { key: "pet", label: "Thú cưng", icon: PawPrint },
  { key: "tag", label: "Khác", icon: Tag },
]
export function industryIcon(key: string): Component {
  return industryIcons.find((item) => item.key === key)?.icon ?? Tag
}

const fold = (name: string) => name.trim().toLocaleLowerCase("vi")
export function sameCategory(a: string, b: string) {
  return fold(a) === fold(b)
}

export const rateChannels = [
  { value: "", label: "Tất cả" },
  { value: "web", label: "Web" },
  { value: "app", label: "App" },
]

export function rateValue(rate: OfferRate): string {
  return rate.kind === "percent" ? `${percent.format(rate.rate_bps / 100)} %` : formatMinor(rate.amount_minor)
}

// Editor rows keep what the admin types; toRate turns it into the stored shape or explains what is wrong.
// from / to are only used on the Mời CTV campaign (referral): the invitee's first disbursed order value range.
export type RateDraft = { label: string; channel: OfferRate["channel"]; kind: OfferRate["kind"]; value: string; from: string; to: string; note: string }

const grouped = new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 0 })
export function rateDraft(rate?: OfferRate): RateDraft {
  if (!rate) return { label: "", channel: "", kind: "percent", value: "", from: "", to: "", note: "" }
  return {
    label: rate.label,
    channel: rate.channel,
    kind: rate.kind,
    value: rate.kind === "percent" ? percent.format(rate.rate_bps / 100) : grouped.format(rate.amount_minor),
    from: rate.from_minor ? grouped.format(rate.from_minor) : "",
    to: rate.to_minor ? grouped.format(rate.to_minor) : "",
    note: rate.note,
  }
}

// Whole đồng typed with or without dots; "" → 0, malformed → NaN.
function money(raw: string): number {
  const digits = raw.trim().replace(/[.\s₫đ,]/gi, "")
  if (!digits) return 0
  return /^\d+$/.test(digits) ? Number(digits) : NaN
}

export function toRate(draft: RateDraft, referral = false): { rate?: OfferRate; error?: string } {
  const label = draft.label.trim()
  const raw = draft.value.trim()
  if (!label && !raw && !(referral && (draft.from.trim() || draft.to.trim()))) return {}
  if (!label) return { error: "Nhập tên phân loại" }
  if (referral) {
    const amount = money(raw)
    if (!Number.isFinite(amount) || amount <= 0) return { error: "Nhập số tiền lớn hơn 0" }
    const from = money(draft.from)
    const to = money(draft.to)
    if (!Number.isFinite(from) || from < 1) return { error: "Nhập giá trị đơn từ (lớn hơn 0)" }
    if (!Number.isFinite(to)) return { error: "Giá trị đơn đến không hợp lệ" }
    if (to && to < from) return { error: "Đơn đến phải lớn hơn hoặc bằng đơn từ" }
    return { rate: { label, channel: "", kind: "fixed", rate_bps: 0, amount_minor: amount, from_minor: from, to_minor: to, note: draft.note.trim() } }
  }
  if (draft.kind === "percent") {
    const n = Number(raw.replace(/\s|%/g, "").replace(",", "."))
    if (!Number.isFinite(n) || n <= 0 || n > 100) return { error: "Phần trăm phải lớn hơn 0 và tối đa 100" }
    const bps = Math.round(n * 100)
    if (Math.abs(bps - n * 100) > 1e-6) return { error: "Tối đa 2 chữ số sau dấu phẩy" }
    return { rate: { label, channel: draft.channel, kind: "percent", rate_bps: bps, amount_minor: 0, from_minor: 0, to_minor: 0, note: draft.note.trim() } }
  }
  const n = money(raw)
  if (!Number.isFinite(n) || n <= 0) return { error: "Nhập số tiền lớn hơn 0" }
  return { rate: { label, channel: draft.channel, kind: "fixed", rate_bps: 0, amount_minor: n, from_minor: 0, to_minor: 0, note: draft.note.trim() } }
}

/**
 * Mời CTV table checks across rows (the server checks the same and sorts by from): labels unique, only the highest
 * tier open-ended, ranges not overlapping. One message per row ("" = fine); rows without a rate are skipped.
 */
export function referralTableErrors(rates: (OfferRate | undefined)[]): string[] {
  const errors = rates.map(() => "")
  const fold = (t: string) => t.trim().toLocaleLowerCase("vi")
  const seen = new Map<string, number>()
  rates.forEach((r, i) => {
    if (!r) return
    const key = fold(r.label)
    if (seen.has(key)) errors[i] = "Tên phân loại bị trùng"
    else seen.set(key, i)
  })
  const order = rates.map((r, i) => ({ r, i })).filter((x): x is { r: OfferRate; i: number } => !!x.r).sort((a, b) => (a.r.from_minor ?? 0) - (b.r.from_minor ?? 0))
  order.forEach(({ r, i }, k) => {
    if (errors[i]) return
    const next = order[k + 1]
    if (!next) return
    if (!r.to_minor) errors[i] = "Chỉ bậc cao nhất được để trống “Đơn đến”"
    else if ((next.r.from_minor ?? 0) <= r.to_minor) errors[next.i] = `Khoảng giá trị chồng lên bậc “${r.label}”`
  })
  return errors
}

/** "Đơn 1.000.000–5.000.000 đ", or "Đơn từ 5.000.001 đ" for the open top tier ("" when the row has no range). */
export function rateRange(rate: OfferRate): string {
  const from = rate.from_minor ?? 0
  const to = rate.to_minor ?? 0
  if (!from && !to) return ""
  return to ? `Đơn ${grouped.format(from)}–${grouped.format(to)} đ` : `Đơn từ ${grouped.format(from)} đ`
}
