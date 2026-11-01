import type { ExportExtra } from "~/lib/tableExport"

// Report files carry each order's sales line even when the table does not show it (owner, 2026-10-18): the member's
// RD code, TeamLead, AM, HOD and Team → Vùng → Kênh, read from the member list (member_columns.go). Rows name their
// member by publisher_id; the columns go right after the "Publisher" column.
// `nameHeader` adds the member's name first, for lists that do not show it (Báo mất đơn: who filed the ticket).
export function useLineExport(after = "publisher", nameHeader = "") {
  const names = useNetworkNames()
  return computed<ExportExtra>(() => {
    const byId = new Map(((names.publishers.data.value?.data ?? []) as Record<string, unknown>[]).map((p) => [String(p.id), p]))
    const field = (key: string) => (row: Record<string, unknown>) => String(byId.get(String(row.publisher_id ?? ""))?.[key] ?? "")
    return {
      after,
      columns: [
        ...(nameHeader ? [{ header: nameHeader, value: field("name") }] : []),
        { header: "Mã RD", value: field("rd_code") },
        { header: "TeamLead", value: field("team_lead_name") },
        { header: "AM", value: field("am_name") },
        { header: "HOD", value: field("hod_name") },
        { header: "Team", value: field("team") },
        { header: "Vùng", value: field("region") },
        { header: "Kênh", value: field("channel") },
      ],
    }
  })
}
