// Partner link builder: the link the partner gives us, plus the parameters we add so each click can be traced
// (our click id, sub ids) and attributed (UTM). The server fills {click_id}, {sub1}… on every click and drops a
// parameter left empty. Parameters are kept as text so the partner's own encoding is not touched.

export type LinkParam = { name: string; value: string } // value: one of linkValues
export const linkValues = [
  { value: "click_id", label: "Mã click (để đối soát đơn)" },
  { value: "publisher_id", label: "Mã Publisher" },
  { value: "sub1", label: "Sub1" },
  { value: "sub2", label: "Sub2" },
  { value: "sub3", label: "Sub3" },
  { value: "sub4", label: "Sub4" },
  { value: "sub5", label: "Sub5" },
  { value: "campaign_id", label: "Mã chiến dịch" },
]
export const utmKeys = ["utm_source", "utm_medium", "utm_campaign", "utm_content", "utm_term"]
export const clickParamHints = ["aff_sub", "sub_id", "click_id", "transaction_id", "aff_click_id", "subid"]

const placeholder = /^\{([a-z0-9_]+)\}$/

function splitUrl(raw: string) {
  const [noFrag, ...frag] = raw.split("#")
  const q = noFrag!.indexOf("?")
  return { path: q < 0 ? noFrag! : noFrag!.slice(0, q), parts: q < 0 ? [] : noFrag!.slice(q + 1).split("&").filter(Boolean), frag: frag.length ? `#${frag.join("#")}` : "" }
}
const keyOf = (part: string) => part.split("=")[0]!

/** Assemble the stored link template. */
export function buildLink(partner: string, params: LinkParam[], utm: boolean): string {
  const raw = partner.trim()
  if (!raw) return ""
  const { path, parts, frag } = splitUrl(raw)
  const ours = params.filter((p) => p.name.trim() && p.value)
  const taken = new Set([...ours.map((p) => p.name.trim()), ...(utm ? utmKeys : [])])
  const kept = parts.filter((p) => !taken.has(keyOf(p)))
  const added = [...ours.map((p) => `${encodeURIComponent(p.name.trim())}={${p.value}}`), ...(utm ? utmKeys.map((k) => `${k}={${k}}`) : [])]
  const all = [...kept, ...added]
  return path + (all.length ? `?${all.join("&")}` : "") + frag
}

/** Split a stored template back into the partner link, our parameters and the UTM switch. */
export function parseLink(template: string): { partner: string; params: LinkParam[]; utm: boolean } {
  if (!template) return { partner: "", params: [], utm: true }
  const { path, parts, frag } = splitUrl(template)
  const params: LinkParam[] = []
  const kept: string[] = []
  let utmSeen = 0
  for (const part of parts) {
    const [k, v = ""] = [keyOf(part), part.slice(keyOf(part).length + 1)]
    const m = v.match(placeholder)
    if (m && utmKeys.includes(m[1]!) && k === m[1]) utmSeen++
    else if (m && linkValues.some((x) => x.value === m[1])) params.push({ name: decodeURIComponent(k), value: m[1]! })
    else kept.push(part)
  }
  return { partner: path + (kept.length ? `?${kept.join("&")}` : "") + frag, params, utm: utmSeen > 0 }
}

/** What the partner receives for one sample click. */
export function sampleLink(template: string): string {
  const sample: Record<string, string> = {
    click_id: "ck_7f3a9b21", publisher_id: "pub_1024", campaign_id: "cmp_88", sub1: "", sub2: "", sub3: "", sub4: "", sub5: "",
    utm_source: "facebook", utm_medium: "cpc", utm_campaign: "", utm_content: "", utm_term: "",
  }
  const { path, parts, frag } = splitUrl(template)
  const kept = parts.flatMap((part) => {
    const v = part.slice(keyOf(part).length + 1)
    const m = v.match(placeholder)
    if (m && m[1]! in sample) return sample[m[1]!] ? [`${keyOf(part)}=${encodeURIComponent(sample[m[1]!]!)}`] : []
    return [part]
  })
  return path + (kept.length ? `?${kept.join("&")}` : "") + frag
}
