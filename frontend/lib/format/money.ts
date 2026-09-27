export function formatMinor(value: unknown): string {
  const amount = typeof value === "number" ? value : Number(value)
  if (!Number.isFinite(amount)) return ""
  return new Intl.NumberFormat("vi-VN", { style: "currency", currency: "VND", maximumFractionDigits: 0 }).format(amount)
}
