import type { Table } from "@tanstack/vue-table"
import { isVNode, type VNode } from "vue"

// Xuất Excel (owner, 2026-10-08): a table is downloaded as it is on screen — the rows after the filters, in the
// current sort, the columns the person sees. Numbers stay numbers so money can be summed in Excel; dates read
// dd/mm/yyyy HH:mm in Vietnam time; anything else is the text the cell shows (status names, member names…).

const isoDate = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/

function vnStamp(iso: string) {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const p = new Intl.DateTimeFormat("vi-VN", { timeZone: "Asia/Ho_Chi_Minh", day: "2-digit", month: "2-digit", year: "numeric", hour: "2-digit", minute: "2-digit", hourCycle: "h23" }).formatToParts(d)
  const g = (t: string) => p.find((x) => x.type === t)?.value ?? ""
  return `${g("day")}/${g("month")}/${g("year")} ${g("hour")}:${g("minute")}`
}

/** The text a rendered cell shows. */
export function vnodeText(v: unknown): string {
  if (v == null || v === false) return ""
  if (typeof v === "string" || typeof v === "number") return String(v)
  if (Array.isArray(v)) return v.map(vnodeText).filter(Boolean).join(" ")
  if (isVNode(v)) {
    const node = v as VNode
    const kids = node.children
    if (typeof kids === "string") return kids
    if (Array.isArray(kids)) return vnodeText(kids)
    if (kids && typeof kids === "object" && typeof (kids as Record<string, unknown>).default === "function") {
      try {
        return vnodeText(((kids as Record<string, () => unknown>).default)())
      } catch {
        return ""
      }
    }
    return ""
  }
  return ""
}

type Cell = string | number

/** Columns only the file carries (owner, 2026-10-18: "tuy không hiện AM hay TL là ai nhưng xuất file thì vẫn sẽ có
 * đầy đủ"), placed after the column `after` (else at the end); one whose header the table already shows is left out. */
export type ExportExtra = {
  after?: string
  columns: { header: string; value: (row: Record<string, unknown>) => Cell }[]
}

export function tableForExport(table: Table<Record<string, unknown>>, extra?: ExportExtra) {
  const columns = table.getVisibleLeafColumns().filter((c) => typeof c.columnDef.header === "string" && c.columnDef.header !== "")
  const rows: Cell[][] = table.getPrePaginationRowModel().rows.map((row) =>
    columns.map((col) => {
      const cell = row.getAllCells().find((c) => c.column.id === col.id)
      if (!cell) return ""
      const raw = cell.getValue()
      if (typeof raw === "number" && Number.isFinite(raw)) return raw
      if (typeof raw === "string" && isoDate.test(raw)) return vnStamp(raw)
      const render = col.columnDef.cell
      if (typeof render === "function") {
        try {
          const text = vnodeText(render(cell.getContext())).replace(/\s+/g, " ").trim()
          if (text && text !== "—") return text
        } catch {}
      }
      if (raw == null) return ""
      if (typeof raw === "object") return ""
      return String(raw)
    }),
  )
  const headers = columns.map((c) => String(c.columnDef.header))
  const more = (extra?.columns ?? []).filter((c) => !headers.includes(c.header))
  if (!more.length) return { columns: headers, rows }
  const found = extra?.after ? columns.findIndex((c) => c.id === extra.after) : -1
  const at = found >= 0 ? found + 1 : headers.length
  const originals = table.getPrePaginationRowModel().rows.map((row) => row.original)
  return {
    columns: [...headers.slice(0, at), ...more.map((c) => c.header), ...headers.slice(at)],
    rows: rows.map((line, i) => [...line.slice(0, at), ...more.map((c) => c.value(originals[i] ?? {}) ?? ""), ...line.slice(at)]),
  }
}

/** Sends the table to the API and saves the .xlsx it returns. */
export async function downloadTable(name: string, table: Table<Record<string, unknown>>, extra?: ExportExtra) {
  const { columns, rows } = tableForExport(table, extra)
  const res = await fetch("/api/v1/export.xlsx", {
    method: "POST",
    credentials: "include",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ name, columns, rows }),
  })
  if (!res.ok) {
    const payload = await res.json().catch(() => ({}))
    throw new Error(payload?.error?.message || "Không xuất được file")
  }
  const blob = await res.blob()
  const file = /filename="([^"]+)"/.exec(res.headers.get("content-disposition") ?? "")?.[1] ?? "bao-cao.xlsx"
  const url = URL.createObjectURL(blob)
  const a = document.createElement("a")
  a.href = url
  a.download = file
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 2000)
  return rows.length
}
