import { dayKey } from "~/lib/format/date"

export type ListFilters = {
  q: string
  status: string
  from: string
  to: string
  campaign: string
  project: string
  publisher: string
  advertiser: string
}

export function matchRow(row: Record<string, unknown>, filters: ListFilters, dateField?: string): boolean {
  if (filters.q) {
    const needle = filters.q.toLowerCase()
    const hay = Object.values(row)
      .filter((value) => typeof value === "string" || typeof value === "number")
      .join(" ")
      .toLowerCase()
    if (!hay.includes(needle)) return false
  }
  // Orders carry the unit's own status in status_key (Cài đặt → Trạng thái đơn); other lists use status.
  if (filters.status && String(row.status_key ?? row.status ?? "") !== filters.status && String(row.status ?? "") !== filters.status) return false
  if (filters.campaign && String(row.campaign_id ?? "") !== filters.campaign) return false
  if (filters.project && String(row.project_id ?? "") !== filters.project) return false
  if (filters.publisher && String(row.publisher_id ?? "") !== filters.publisher) return false
  if (filters.advertiser && String(row.advertiser_id ?? "") !== filters.advertiser) return false
  if (dateField && (filters.from || filters.to)) {
    const key = dayKey(row[dateField])
    if (!key) return false
    if (filters.from && key < filters.from) return false
    if (filters.to && key > filters.to) return false
  }
  return true
}
