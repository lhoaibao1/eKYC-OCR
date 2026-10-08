// Short numbers for charts and KPI cards: 238,75k · 3,05 tr · 1,2 tỷ (vi-VN decimal comma).
const fmt = (n: number, digits: number) => new Intl.NumberFormat("vi-VN", { maximumFractionDigits: digits }).format(n)

export function compactNumber(value: number): string {
  const n = Number(value) || 0
  const a = Math.abs(n)
  if (a < 1000) return fmt(n, a < 10 && a % 1 ? 1 : 0)
  if (a < 1e6) return `${fmt(n / 1e3, 2)}k`
  if (a < 1e9) return `${fmt(n / 1e6, 2)} tr`
  return `${fmt(n / 1e9, 2)} tỷ`
}

export function compactMoney(value: number): string {
  return `${compactNumber(value)} đ`
}

export type ChartFormat = "count" | "money" | "percent"

/** Full value for tooltips. */
export function chartValue(value: number, format: ChartFormat): string {
  const n = Number(value) || 0
  if (format === "money") return `${fmt(Math.round(n), 0)} đ`
  if (format === "percent") return `${fmt(n, 1)}%`
  return fmt(n, 0)
}

/** Short value for axes and legends. */
export function chartShort(value: number, format: ChartFormat): string {
  if (format === "money") return compactMoney(value)
  if (format === "percent") return `${fmt(value, 1)}%`
  return compactNumber(value)
}

/** A round top for the y axis and its ticks (0 … max in `count` steps). */
export function niceTicks(max: number, count = 5): number[] {
  if (!(max > 0)) return [0, 1]
  const raw = max / count
  const pow = 10 ** Math.floor(Math.log10(raw))
  const step = [1, 2, 2.5, 5, 10].map((m) => m * pow).find((s) => s >= raw) ?? 10 * pow
  const ticks: number[] = []
  for (let v = 0; v <= max + step * 0.001; v += step) ticks.push(v)
  if (ticks[ticks.length - 1]! < max) ticks.push(ticks[ticks.length - 1]! + step)
  return ticks
}

/** Bucket labels: "16:00" for hours (the day number at midnight), "08/10" for days. */
export function bucketLabel(iso: string, hourly: boolean, long = false): string {
  const d = new Date(iso)
  const parts = new Intl.DateTimeFormat("vi-VN", { timeZone: "Asia/Ho_Chi_Minh", hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit", year: "numeric", hourCycle: "h23" }).formatToParts(d)
  const get = (t: string) => parts.find((p) => p.type === t)?.value ?? ""
  if (long) return hourly ? `${get("hour")}:00 · ${get("day")}/${get("month")}/${get("year")}` : `${get("day")}/${get("month")}/${get("year")}`
  if (hourly) return get("hour") === "00" ? `${Number(get("day"))}/${Number(get("month"))}` : `${get("hour")}:00`
  return `${get("day")}/${get("month")}`
}

export const chartColors = ["#2f6fed", "#f5a524", "#e5487a", "#7c4dff", "#2bb3a3", "#8a94a6"]

export const statusColors: Record<string, string> = {
  approved: "#2f6fed",
  paid: "#2bb3a3",
  hold: "#7c4dff",
  pending: "#f5a524",
  rejected: "#e5487a",
  cancelled: "#8a94a6",
}
