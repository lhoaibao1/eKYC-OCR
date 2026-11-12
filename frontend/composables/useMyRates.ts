import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { offerHeadline, type OfferRate } from "~/lib/affiliate/offer"

export type SplitRate = { kind: "fixed" | "percent"; amount: number }

// The signed-in member's own rate on each campaign their manager line prices (owner, 2026-10-07: a member sees the
// rate set for them, not the campaign's price). Campaigns not in the map keep their usual price.
export function useMyRates() {
  // campaign id → level → rate ("" = the campaign has no levels).
  const query = useQuery({
    queryKey: ["/api/v1/my-rates"],
    queryFn: () => api<{ data: Record<string, Record<string, SplitRate>> }>("/api/v1/my-rates"),
    staleTime: 60_000,
  })
  const mine = (campaign: unknown): Record<string, SplitRate> | undefined => query.data.value?.data?.[String(campaign ?? "")]
  const row = (label: string, r: SplitRate, base?: OfferRate): OfferRate => ({ label, channel: base?.channel ?? "", kind: r.kind, rate_bps: r.kind === "percent" ? r.amount : 0, amount_minor: r.kind === "fixed" ? r.amount : 0, from_minor: base?.from_minor ?? 0, to_minor: base?.to_minor ?? 0, note: "" })

  // The offer's commission table for this member: their own rate per level (TinVay High / Medium / Low), or the
  // campaign's table when the split does not reach them.
  function ratesFor(campaign: unknown, rates?: OfferRate[] | null): OfferRate[] {
    const m = mine(campaign)
    if (!m) return rates ?? []
    const levels = Object.keys(m).filter(Boolean)
    if (!levels.length && m[""]) return [row("Mức của bạn", m[""])]
    return (rates ?? []).flatMap((base) => (m[base.label] ? [row(base.label, m[base.label]!, base)] : []))
  }

  function headline(campaign: unknown, commission: unknown, rates?: OfferRate[] | null): { text: string; unit: string } {
    const m = mine(campaign)
    if (m && Object.values(m).every((r) => r.amount === 0)) return { text: "Chưa được chia", unit: "" }
    return offerHeadline(commission, ratesFor(campaign, rates))
  }

  return { query, mine, ratesFor, headline }
}
