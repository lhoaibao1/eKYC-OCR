// HUB's postback macros (Tích hợp API, 2026-10-19), with what each carries. order_id and status are what a partner
// cannot do without; sub1 is how it matches the order to its own click.
export type MacroInfo = { key: string; label: string; need?: boolean; advise?: boolean }
export const partnerMacroInfo: MacroInfo[] = [
  { key: "order_id", label: "Mã đơn / mã lead", need: true },
  { key: "status", label: "Trạng thái đơn (pending, approved, rejected…)", need: true },
  { key: "sub1", label: "Mã click / mã riêng đối tác gắn vào link (sub1)", advise: true },
  { key: "sale_amount", label: "Giá trị đơn (đồng)", advise: true },
  { key: "commission", label: "Hoa hồng của đối tác (đồng)", advise: true },
  { key: "event", label: "Sự kiện: new (đơn mới) / status (đổi trạng thái)" },
  { key: "conversion_id", label: "Mã đơn trong HUB (duy nhất)" },
  { key: "campaign_code", label: "Mã chiến dịch" },
  { key: "campaign_name", label: "Tên chiến dịch" },
  { key: "campaign_id", label: "ID chiến dịch trong HUB" },
  { key: "click_id", label: "Mã lượt bấm HUB (clk_…)" },
  { key: "sub2", label: "sub2" }, { key: "sub3", label: "sub3" }, { key: "sub4", label: "sub4" }, { key: "sub5", label: "sub5" },
  { key: "utm_source", label: "utm_source đối tác gắn vào link" }, { key: "utm_medium", label: "utm_medium" },
  { key: "utm_campaign", label: "utm_campaign" }, { key: "utm_content", label: "utm_content" }, { key: "utm_term", label: "utm_term" },
  { key: "member_code", label: "Pub ID" },
  { key: "created_at", label: "Thời điểm đơn phát sinh (RFC3339)" },
  { key: "updated_at", label: "Lần đổi gần nhất (RFC3339)" },
]

/** For each macro written in a GET link, the query parameter that carries it ("" when the macro sits in the path). */
export function mappedMacros(link: string): { found: Map<string, string>; unknown: string[] } {
  const found = new Map<string, string>()
  const unknown: string[] = []
  const known = new Set(partnerMacroInfo.map((m) => m.key))
  const query = link.includes("?") ? link.slice(link.indexOf("?") + 1) : ""
  const params = query.split("&").filter(Boolean).map((p) => [p.split("=")[0] ?? "", p.slice(p.indexOf("=") + 1)] as const)
  for (const m of link.matchAll(/\{([^{}]*)\}/g)) {
    const key = m[1] ?? ""
    if (!known.has(key)) {
      if (!unknown.includes(key)) unknown.push(key)
      continue
    }
    const param = params.find(([, v]) => v.includes(`{${key}}`))?.[0] ?? ""
    found.set(key, param)
  }
  return { found, unknown }
}
