// Shared bits of the phone app look (assets/mobile-app.css), also copied into the Zalo Mini App.

const palettes: [string, string][] = [
  ["#7B4DFF", "#FF4D8D"], ["#2F7BFF", "#5B3DF5"], ["#00A870", "#0B7A5C"], ["#FF8A00", "#FF4D8D"],
  ["#00A8B5", "#2F7BFF"], ["#F04461", "#FF8A00"], ["#5B3DF5", "#00A8B5"],
]

/** A steady colour pair for a name (same campaign → same colours everywhere). */
export function coverColors(name: string): [string, string] {
  let h = 0
  for (const c of name || "?") h = (h * 31 + c.charCodeAt(0)) >>> 0
  return palettes[h % palettes.length]!
}

/** Two letters for a campaign's logo tile: the capitals of its first word when it has two ("VPBank" → "VP"),
 *  else the first letters of the first two words. */
export function initials(name: string): string {
  const first = (name || "?").trim().split(/[\s\-·]+/)[0] ?? "?"
  const caps = [...first].filter((c) => /\p{Lu}|\d/u.test(c)).join("")
  if (caps.length >= 2) return caps.slice(0, 2)
  const words = (name || "?").trim().split(/[\s\-·]+/).filter(Boolean)
  return ((words[0]?.[0] ?? "?") + (words[1]?.[0] ?? first[1] ?? "")).toUpperCase()
}

/** A person's two letters: first word and last word ("Nguyễn Văn An" → "NA"). */
export function personInitials(name: string): string {
  const words = (name || "?").trim().split(/\s+/).filter(Boolean)
  return ((words[0]?.[0] ?? "?") + (words.length > 1 ? words[words.length - 1]![0] : words[0]?.[1] ?? "")).toUpperCase()
}

export type Tone = "violet" | "orange" | "blue" | "green" | "pink" | "teal" | "red"
export const toneVar = (t: Tone) => ({ color: `var(--mx-${t})`, background: `var(--mx-${t}-t)` })

/** Order / ticket statuses → colour. */
export function statusTone(status: string): Tone {
  switch (status) {
    case "approved": case "paid": case "done": case "success": return "green"
    case "pending": case "new": return "orange"
    case "hold": return "violet"
    case "rejected": case "cancelled": case "failed": return "red"
    default: return "blue"
  }
}

/** Short money for a badge: "Lên đến 450.000 đ / Đơn" → "Đến 450K", "1.200.000 đ" → "1,2tr", "30 %" stays. */
export function shortPay(text: string): string {
  if (/%/.test(text)) return text.replace(/^Lên đến\s*/i, "Đến ").replace(/\s*\/.*$/, "")
  const n = Number((text.match(/[\d.]+/)?.[0] ?? "").replace(/\./g, ""))
  if (!n) return text
  const v = n >= 1_000_000 ? `${(n / 1_000_000).toLocaleString("vi-VN", { maximumFractionDigits: 1 })}tr` : n >= 1000 ? `${Math.round(n / 1000)}K` : String(n)
  return /lên đến|đến/i.test(text) ? `Đến ${v}` : v
}

// Quick time ranges on phone screens (owner, 2026-10-11): always opens on Hôm nay; Hôm qua, 7 ngày, Tháng này.
// `prev` is the period just before, the same length, for the "so với kỳ trước" numbers.
export const quickRanges = [
  { key: "today", label: "Hôm nay" },
  { key: "yesterday", label: "Hôm qua" },
  { key: "7d", label: "7 ngày" },
  { key: "month", label: "Tháng này" },
] as const
export type QuickRange = (typeof quickRanges)[number]["key"]
export function quickWindow(key: QuickRange, now = new Date()) {
  const day = 86_400_000
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  const tomorrow = new Date(today.getTime() + day)
  if (key === "yesterday") {
    const from = new Date(today.getTime() - day)
    return { from, to: today, prevFrom: new Date(from.getTime() - day), prevTo: from, hourly: true }
  }
  if (key === "7d") {
    const from = new Date(today.getTime() - 6 * day)
    return { from, to: tomorrow, prevFrom: new Date(from.getTime() - 7 * day), prevTo: from, hourly: false }
  }
  if (key === "month") {
    const from = new Date(now.getFullYear(), now.getMonth(), 1)
    const prevFrom = new Date(now.getFullYear(), now.getMonth() - 1, 1)
    // Last month up to the same day (or its last day when shorter), so a 10-day month-to-date meets 10 days.
    const prevTo = new Date(Math.min(new Date(now.getFullYear(), now.getMonth() - 1, now.getDate() + 1).getTime(), from.getTime()))
    return { from, to: tomorrow, prevFrom, prevTo, hourly: false }
  }
  return { from: today, to: tomorrow, prevFrom: new Date(today.getTime() - day), prevTo: today, hourly: true }
}
