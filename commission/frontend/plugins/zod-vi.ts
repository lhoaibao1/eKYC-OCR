import { z } from "zod"

export default defineNuxtPlugin(() => {
  z.setErrorMap((issue, ctx) => {
    if (issue.code === z.ZodIssueCode.invalid_type) {
      if (issue.received === "undefined" || issue.received === "null") return { message: "Bắt buộc nhập" }
      return { message: "Giá trị không hợp lệ" }
    }
    if (issue.code === z.ZodIssueCode.too_small) {
      if (issue.type === "string" && Number(issue.minimum) <= 1) return { message: "Bắt buộc nhập" }
      if (issue.type === "string") return { message: `Tối thiểu ${issue.minimum} ký tự` }
      if (issue.type === "number") return { message: `Giá trị tối thiểu là ${issue.minimum}` }
      return { message: "Giá trị quá nhỏ" }
    }
    if (issue.code === z.ZodIssueCode.too_big) {
      if (issue.type === "string") return { message: `Tối đa ${issue.maximum} ký tự` }
      if (issue.type === "number") return { message: `Giá trị tối đa là ${issue.maximum}` }
      return { message: "Giá trị quá lớn" }
    }
    if (issue.code === z.ZodIssueCode.invalid_string) {
      if (issue.validation === "email") return { message: "Email không hợp lệ" }
      if (issue.validation === "url") return { message: "URL không hợp lệ" }
      if (issue.validation === "uuid") return { message: "Mã không hợp lệ" }
      return { message: "Định dạng không đúng" }
    }
    if (issue.code === z.ZodIssueCode.invalid_enum_value) return { message: "Giá trị không nằm trong danh sách cho phép" }
    if ("message" in issue && issue.message) return { message: String(issue.message) }
    void ctx
    return { message: "Giá trị không hợp lệ" }
  })
})
