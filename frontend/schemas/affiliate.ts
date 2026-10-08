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
  name: z.string().trim().min(1, "Hãy nhập họ tên"),
  email: z.string().trim().email("Email không hợp lệ"),
  // Only the account itself is required; identity comes from eKYC, bank and tax from the member later.
  phone: z.string().trim().regex(/^(\+?84|0)[1-9][0-9 .]{8,12}$/, "Số điện thoại không hợp lệ").optional().or(z.literal("")),
  role_id: z.string().uuid("Hãy chọn vai trò"),
  manager_id: z.string().optional().or(z.literal("")),
  advertiser_id: z.string().optional().or(z.literal("")), // role Advertiser: the partner company they belong to
  // Employee code from the old system, kept so partner orders that carry it are assigned to this person.
  member_code: z.string().trim().toUpperCase().regex(/^RD[0-9]{5,8}$/, "Mã NV dạng RD + 5 đến 8 số, vd. RD260147").optional().or(z.literal("")),
  password: z.string().max(200).refine((v) => v === "" || v.length >= 8, "Mật khẩu tối thiểu 8 ký tự").optional().or(z.literal("")),
  id_number: z.string().regex(/^[0-9]{9}$|^[0-9]{12}$/, "CCCD 12 số hoặc CMND 9 số").optional().or(z.literal("")),
  date_of_birth: z.string().optional().or(z.literal("")),
  id_issue_date: z.string().optional().or(z.literal("")),
  id_issue_place: z.string().optional().or(z.literal("")),
  address: z.string().optional().or(z.literal("")),
  tax_code: z.string().optional().or(z.literal("")),
  bank_name: z.string().optional().or(z.literal("")),
  bank_account_number: z.string().optional().or(z.literal("")),
  bank_account_name: z.string().optional().or(z.literal("")),
  group_code: z.string().optional(),
  postback_url: z.string().optional().or(z.literal("")),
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
  content: z.string().optional().or(z.literal("")),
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
  campaign_id: z.string({ required_error: "Chọn chiến dịch" }).uuid("Chọn chiến dịch"),
  // Only Admin / Sale Admin make a link for someone else; everyone else's links are their own (owner, 2026-10-03).
  publisher_id: z.string().optional().or(z.literal("")),
  name: z.string().max(60, "Tên link tối đa 60 ký tự").optional().or(z.literal("")),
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
