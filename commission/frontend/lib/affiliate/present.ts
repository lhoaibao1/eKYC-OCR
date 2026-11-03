import { h } from "vue"
import Badge from "~/components/ui/Badge.vue"
import { statusLabel } from "~/lib/copy"
import { formatMinor } from "~/lib/format/money"

export { statusLabel }

export function statusTone(status: string) {
  switch (status.toLowerCase()) {
    case "approved":
    case "active":
    case "accepted":
    case "configured":
    case "earning":
    case "verified":
      return "success" as const
    case "pending":
    case "paused":
    case "hold":
    case "approval":
    case "invited":
    case "unconfigured":
    case "adjustment":
    case "trial":
      return "warning" as const
    case "rejected":
    case "cancelled":
    case "disabled":
    case "inactive":
    case "ended":
    case "clawback":
    case "error":
    case "suspended":
    case "expired":
    case "revoked":
      return "danger" as const
    case "paid":
    case "payout":
    case "open":
    case "percent":
      return "info" as const
    case "fixed":
      return "accent" as const
    default:
      return "neutral" as const
  }
}

export function statusBadge(status: unknown) {
  const raw = String(status ?? "—")
  return h(Badge, { tone: raw === "—" ? "neutral" : statusTone(raw) }, () => statusLabel(raw))
}

type PayoutSide = { model?: string; fixed_minor?: number; rate_bps?: number }

export function payoutModel(commission: unknown, side: "advertiser" | "publisher") {
  const spec = commission as { advertiser?: PayoutSide; publisher?: PayoutSide } | null
  return spec?.[side]?.model || ""
}

export function payoutLabel(commission: unknown, side: "advertiser" | "publisher") {
  const spec = commission as { advertiser?: PayoutSide; publisher?: PayoutSide } | null
  const row = spec?.[side]
  if (!row || typeof row !== "object") return "—"
  if (row.model === "fixed") return `${formatMinor(row.fixed_minor ?? 0)} cố định`
  if (row.model === "percent") return `${(Number(row.rate_bps) || 0) / 100}%`
  if (row.model === "tier") return "Bậc"
  return statusLabel(row.model) || "—"
}

export function payoutBadge(commission: unknown, side: "advertiser" | "publisher") {
  const model = payoutModel(commission, side)
  return h(Badge, { tone: statusTone(model || "neutral") }, () => payoutLabel(commission, side))
}

export function shortId(value: unknown) {
  const text = String(value ?? "")
  if (!text) return "—"
  return text.length > 10 ? `${text.slice(0, 8)}…` : text
}
