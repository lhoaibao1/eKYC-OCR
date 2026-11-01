// Catalog card tags (owner, 2026-10-10): the admin chooses them per campaign in "Sửa nội dung" — nothing is worked
// out by itself. HOT or NỔI BẬT give the card the moving border; HOA HỒNG CAO the gold commission box. The effect
// inside the card (pháo hoa / hoa giấy) is chosen there too (components/campaign/CardEffect.vue).
type Row = Record<string, unknown>
type Marks = { highlights?: unknown; effect?: unknown }
export type TagChip = { key: string; icon: string; label: string; tone: string }
export type CatalogTags = { hot: boolean; featured: boolean; topPay: boolean; fresh: boolean; glow: boolean; effect: string; chips: TagChip[] }

// The tags, in the order they show (owner, 2026-10-23: "sao k có 1 phút lên đơn này kia với tag nó xấu"): soft
// tinted chips, each its own colour.
export const tagChips: TagChip[] = [
  { key: "hot", icon: "🔥", label: "Hot", tone: "#e5484d" },
  { key: "featured", icon: "⭐", label: "Nổi bật", tone: "#d97706" },
  { key: "top_pay", icon: "💰", label: "Hoa hồng cao", tone: "#b7791f" },
  { key: "fast_order", icon: "⚡", label: "1 phút lên đơn", tone: "#7c3aed" },
  { key: "fast_approve", icon: "✅", label: "Duyệt nhanh", tone: "#0f9d76" },
  { key: "fast_pay", icon: "💸", label: "Thanh toán nhanh", tone: "#2563eb" },
  { key: "new", icon: "✨", label: "Mới", tone: "#0891b2" },
]
export const highlightChoices = tagChips.map((t) => ({ value: t.key, label: `${t.icon} ${t.label}` }))
export const effectChoices = [
  { value: "", label: "Không có hiệu ứng" },
  { value: "fireworks", label: "Pháo hoa" },
  { value: "confetti", label: "Hoa giấy" },
]

export function cardTags(row: Row): CatalogTags {
  const offer = (row.offer ?? {}) as Marks
  const h = new Set(Array.isArray(offer.highlights) ? offer.highlights.map(String) : [])
  const t = { hot: h.has("hot"), featured: h.has("featured"), topPay: h.has("top_pay"), fresh: h.has("new"), glow: false, effect: String(offer.effect ?? ""), chips: tagChips.filter((c) => h.has(c.key)) }
  t.glow = t.hot || t.featured
  return t
}

/** The admin's order (Mặc định): placed campaigns first by their number, the rest newest first. */
export function byCatalogOrder(a: Row, b: Row): number {
  const pa = Number(a.position) || 0
  const pb = Number(b.position) || 0
  if (pa && pb) return pa - pb
  if (pa || pb) return pa ? -1 : 1
  return String(b.created_at ?? "").localeCompare(String(a.created_at ?? ""))
}
