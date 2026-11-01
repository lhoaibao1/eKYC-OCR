// Helpers of the "VIP Aurora" phone app (assets/aurora.css, owner 2026-10-24).
import { initials } from "~/lib/mx"

// The bright tile pairs of the design (FE orange-red, VPBank green-cyan, VietCredit pink-violet, VND blue-violet …),
// picked by the campaign's name so a campaign always has the same one.
const tilePairs: [string, string][] = [["#FF7A2F", "#FF3D57"], ["#12D18E", "#22D3EE"], ["#FF5CAA", "#7C5CFF"], ["#4C8BFF", "#7C5CFF"], ["#FFC857", "#FF8A3D"], ["#2DD4BF", "#4C8BFF"]]
// The deep pairs behind a campaign without an uploaded picture.
const artPairs: [string, string][] = [["#C2410C", "#7C2D12"], ["#15803D", "#0B4F2A"], ["#BE185D", "#6B21A8"], ["#1D4ED8", "#312E81"], ["#B45309", "#78350F"], ["#0F766E", "#134E4A"]]
function pick<T>(list: T[], name: string): T {
  let h = 0
  for (const ch of name.toLocaleLowerCase("vi")) h = (h * 31 + ch.charCodeAt(0)) >>> 0
  return list[h % list.length]!
}
// Known partners keep the colours the design gave them.
function known(name: string) {
  const n = name.toLocaleLowerCase("vi")
  if (n.includes("fe credit") || n.includes("fe ")) return 0
  if (n.includes("vpbank")) return 1
  if (n.includes("vietcredit") || n.includes("tinvay")) return 2
  if (n.includes("vnd")) return 3
  return -1
}
export function tileColors(name: string): { "--c1": string; "--c2": string } {
  const k = known(name)
  const [c1, c2] = k >= 0 ? tilePairs[k]! : pick(tilePairs, name)
  return { "--c1": c1, "--c2": c2 }
}
export function artColors(name: string): { "--c1": string; "--c2": string } {
  const k = known(name)
  const [c1, c2] = k >= 0 ? artPairs[k]! : pick(artPairs, name)
  return { "--c1": c1, "--c2": c2 }
}
export function tileText(name: string) {
  const n = name.toLocaleLowerCase("vi")
  if (n.includes("fe credit")) return "FE"
  if (n.includes("vpbank")) return "VP"
  if (n.includes("vietcredit")) return "VC"
  return initials(name)
}

// Status colours on the dark ground: the unit's chosen colour (Cài đặt → Trạng thái đơn) in its bright form, else the
// money state's.
const bright: Record<string, string> = { blue: "#9DB8FF", sky: "#7DD3FC", teal: "#2DD4BF", green: "#4ADE9B", amber: "#FFC857", orange: "#FFB86B", red: "#FF7A8A", pink: "#FF8FC7", violet: "#C4B5FD", indigo: "#A5B4FC", gray: "#B4B2C8" }
const baseBright: Record<string, string> = { pending: "#9DB8FF", hold: "#2DD4BF", approved: "#4ADE9B", paid: "#4ADE9B", rejected: "#FF7A8A", cancelled: "#FF7A8A" }
export function statusTone(colorName: string | undefined, base: string) {
  return bright[colorName ?? ""] ?? baseBright[base] ?? "#9DB8FF"
}

const two = (n: number) => String(n).padStart(2, "0")
export function shortStamp(iso?: unknown) {
  if (!iso) return ""
  const d = new Date(String(iso))
  return Number.isNaN(d.getTime()) ? "" : `${two(d.getDate())}/${two(d.getMonth() + 1)} ${two(d.getHours())}:${two(d.getMinutes())}`
}
export function longStamp(iso?: unknown) {
  if (!iso) return "—"
  const d = new Date(String(iso))
  return Number.isNaN(d.getTime()) ? "—" : `${two(d.getDate())}/${two(d.getMonth() + 1)}/${d.getFullYear()} ${two(d.getHours())}:${two(d.getMinutes())}`
}
export const vnd = (n: unknown) => `${new Intl.NumberFormat("vi-VN").format(Math.round(Number(n) || 0))} đ`
export const shortMoney = (n: number) => (Math.abs(n) >= 1e9 ? `${(n / 1e9).toLocaleString("vi-VN", { maximumFractionDigits: 1 })} tỷ` : Math.abs(n) >= 1e6 ? `${(n / 1e6).toLocaleString("vi-VN", { maximumFractionDigits: 1 })} tr` : vnd(n))
