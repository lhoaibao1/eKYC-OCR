import { z } from "zod"

const loginEmail = z
  .string()
  .trim()
  .min(3, "Email không hợp lệ")
  .refine((value) => /^[^\s@]+@[^\s@]+$/.test(value), "Email không hợp lệ")

export const loginSchema = z.object({
  email: loginEmail,
  password: z.string().min(8, "Mật khẩu tối thiểu 8 ký tự"),
})

export const tenantSchema = z.object({
  name: z.string().min(1),
  slug: z.string().regex(/^[a-z0-9](?:[a-z0-9-]{0,38}[a-z0-9])?$/, "Mã đường dẫn chỉ gồm chữ thường, số và dấu gạch"),
  owner_email: z.string().email(),
  owner_password: z.string().min(8, "Mật khẩu tối thiểu 8 ký tự"),
  owner_name: z.string().min(1),
  plan_code: z.string().min(1),
  license_status: z.enum(["TRIAL", "ACTIVE", "SUSPENDED", "EXPIRED", "CANCELLED"]),
  brand_name: z.string().optional(),
})

export const signupSchema = z
  .object({
    display_name: z.string().trim().min(1, "Hãy nhập họ tên").max(100, "Tối đa 100 ký tự"),
    phone: z
      .string()
      .trim()
      .min(1, "Hãy nhập số điện thoại")
      .refine((v) => /^(\+?84|0)[1-9]\d{8}$/.test(v.replace(/[\s.\-()]/g, "")), "Số điện thoại không hợp lệ"),
    email: loginEmail.refine((value) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value), "Email không hợp lệ"),
    password: z.string().min(8, "Mật khẩu tối thiểu 8 ký tự").max(200, "Mật khẩu tối đa 200 ký tự"),
    confirm: z.string(),
    referral_code: z.string().max(16),
  })
  .refine((v) => v.password === v.confirm, { path: ["confirm"], message: "Mật khẩu nhập lại không khớp" })
