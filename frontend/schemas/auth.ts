import { z } from "zod"

export const loginSchema = z.object({
  email: z.string().email(),
  password: z.string().min(12, "Use at least 12 characters"),
})

export const tenantSchema = z.object({
  name: z.string().min(1),
  slug: z.string().regex(/^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$/),
  owner_email: z.string().email(),
  owner_password: z.string().min(12),
  owner_name: z.string().min(1),
  plan_code: z.string().min(1),
  license_status: z.enum(["TRIAL", "ACTIVE", "SUSPENDED", "EXPIRED", "CANCELLED"]),
  brand_name: z.string().optional(),
})
