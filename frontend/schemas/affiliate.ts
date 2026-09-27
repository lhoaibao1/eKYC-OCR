import { z } from "zod"

const slug = z.string().regex(/^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$/, "Mã đường dẫn chỉ gồm chữ thường, số và dấu gạch")
const minor = z.coerce.number().int().nonnegative()
const bps = z.coerce.number().int().min(0).max(10000)

export const advertiserSchema = z.object({
  name: z.string().min(1),
})

export const projectSchema = z.object({
  advertiser_id: z.string().uuid(),
  name: z.string().min(1),
})

export const publisherSchema = z.object({
  name: z.string().min(1),
  email: z.string().email(),
  group_code: z.string().optional(),
  postback_url: z.string().url().optional().or(z.literal("")),
})

export const publisherStatusSchema = z.object({
  id: z.string().uuid(),
  name: z.string().min(1),
  status: z.enum(["pending", "approved", "disabled"]),
  group_code: z.string().optional(),
})

export const campaignSchema = z.object({
  project_id: z.string().uuid(),
  name: z.string().min(1),
  slug,
  destination_url: z.string().url(),
  eligibility: z.enum(["open", "approval"]),
  advertiser_model: z.enum(["fixed", "percent"]),
  advertiser_fixed_minor: minor,
  advertiser_rate_bps: bps,
  publisher_model: z.enum(["fixed", "percent"]),
  publisher_fixed_minor: minor,
  publisher_rate_bps: bps,
})

export const membershipSchema = z.object({
  campaign_id: z.string().uuid(),
  publisher_id: z.string().uuid(),
  status: z.enum(["invited", "pending", "approved", "rejected", "disabled"]),
})

export const trackingSchema = z.object({
  campaign_id: z.string().uuid(),
  publisher_id: z.string().uuid(),
  sub1: z.string().optional(),
  sub2: z.string().optional(),
  sub3: z.string().optional(),
  utm_source: z.string().optional(),
  utm_medium: z.string().optional(),
  utm_campaign: z.string().optional(),
  utm_content: z.string().optional(),
  utm_term: z.string().optional(),
})

export const payoutSchema = z.object({
  publisher_id: z.string().uuid(),
  idempotency_key: z.string().min(8).max(80),
})

export const adjustmentSchema = z.object({
  publisher_id: z.string().uuid(),
  amount: z.coerce.number().int(),
  reason: z.string().min(1),
  idempotency_key: z.string().min(8),
})

export const licenseSchema = z.object({
  tenant_id: z.string().uuid(),
  plan_code: z.string().min(1),
  status: z.enum(["TRIAL", "ACTIVE", "SUSPENDED", "EXPIRED", "CANCELLED"]),
})

export function side(model: "fixed" | "percent", fixedMinor: number, rateBps: number) {
  if (model === "fixed") return { model, fixed_minor: fixedMinor }
  return { model, rate_bps: rateBps }
}
