import { statusLabel } from "~/lib/copy"

export function options(values: string[]) {
  return values.map((value) => ({ value, label: statusLabel(value) }))
}

export const conversionStatuses = options(["pending", "approved", "hold", "rejected", "paid"])
export const licenseStatuses = options(["TRIAL", "ACTIVE", "SUSPENDED", "EXPIRED", "CANCELLED"])
export const publisherStatuses = options(["pending", "approved", "disabled"])
export const membershipStatuses = options(["invited", "pending", "approved", "rejected", "disabled"])
export const commissionModels = options(["percent", "fixed"])
export const eligibilityOptions = options(["approval", "open"])
export const domainStatuses = options(["pending", "verified", "active", "disabled"])
