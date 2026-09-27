import { format, isValid, parseISO } from "date-fns"
import { vi } from "date-fns/locale"

export function dayKey(value: unknown): string {
  if (typeof value !== "string" || value.length === 0) return ""
  if (/^\d{4}-\d{2}-\d{2}$/.test(value)) return value
  const date = parseISO(value)
  if (!isValid(date)) return ""
  return format(date, "yyyy-MM-dd")
}

export function formatDay(value: unknown): string {
  const key = dayKey(value)
  if (!key) return ""
  const [year, month, day] = key.split("-").map(Number)
  const date = new Date(year!, month! - 1, day)
  return format(date, "dd MMM yyyy", { locale: vi })
}

export function formatStamp(value: unknown): string {
  if (typeof value !== "string" || value.length === 0) return ""
  if (/^\d{4}-\d{2}-\d{2}$/.test(value)) return formatDay(value)
  const date = parseISO(value)
  if (!isValid(date)) return value
  return format(date, "dd MMM yyyy HH:mm", { locale: vi })
}

export function formatMonth(value: Date): string {
  return format(value, "MMMM yyyy", { locale: vi })
}
