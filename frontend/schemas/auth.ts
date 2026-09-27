import { z } from "zod"

const loginEmail = z
  .string()
  .trim()
  .min(3, "Email không hợp lệ")
  .refine((value) => /^[^\s@]+@[^\s@]+$/.test(value), "Email không hợp lệ")

export const loginSchema = z.object({
  email: loginEmail,
  password: z.string().min(12, "Mật khẩu tối thiểu 12 ký tự"),
})

export const tenantSchema = z.object({
  name: z.string().min(1),
  slug: z.string().regex(/^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$/, "Mã đường dẫn chỉ gồm chữ thường, số và dấu gạch"),
  owner_email: z.string().email(),
  owner_password: z.string().min(12, "Mật khẩu tối thiểu 12 ký tự"),
  owner_name: z.string().min(1),
  plan_code: z.string().min(1),
  license_status: z.enum(["TRIAL", "ACTIVE", "SUSPENDED", "EXPIRED", "CANCELLED"]),
  brand_name: z.string().optional(),
})
