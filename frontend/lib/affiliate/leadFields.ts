// Standard report fields (Settings → Trường báo cáo) and how a value of each kind is shown in the reports.
export type LeadField = { key: string; label: string; kind: string; mask: boolean }

export const leadFieldKinds = [
  { value: "text", label: "Chữ" },
  { value: "phone", label: "Số điện thoại" },
  { value: "email", label: "Email" },
  { value: "id", label: "Số giấy tờ" },
  { value: "money", label: "Số tiền" },
  { value: "date", label: "Ngày giờ" },
]

// "Tên khách hàng" → "ten_khach_hang"
export function slugKey(label: string): string {
  const s = label
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .replace(/đ/g, "d")
    .replace(/Đ/g, "D")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "")
    .slice(0, 40)
  return /^[a-z]/.test(s) ? s : s ? `f_${s}`.slice(0, 40) : ""
}

export function leadFieldText(kind: string, value: unknown): string {
  const v = value == null ? "" : String(value)
  if (!v) return ""
  if (kind === "money" && /^\d+(\.\d+)?$/.test(v)) return `${new Intl.NumberFormat("vi-VN").format(Number(v))} đ`
  if (kind === "date") {
    const n = /^\d{10,13}$/.test(v) ? Number(v.length === 10 ? Number(v) * 1000 : v) : Date.parse(v)
    if (!Number.isNaN(n)) return new Intl.DateTimeFormat("vi-VN", { dateStyle: "short", timeStyle: "short" }).format(new Date(n))
  }
  return v
}

// Columns for DataTable: one per standard field, read from row.fields.
export function leadFieldColumns(fields: LeadField[]) {
  return fields.map((f) => ({
    id: `lf_${f.key}`,
    header: f.label,
    accessorFn: (row: Record<string, unknown>) => leadFieldText(f.kind, (row.fields as Record<string, string> | undefined)?.[f.key]),
  }))
}
