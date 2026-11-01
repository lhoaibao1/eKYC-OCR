export type StatusApplication = { updated: number; unchanged: number; blocked: number; failed: number; details: string[] }
export function statusApplicationMessage(result?: StatusApplication) {
  if (!result) return 'Đã lưu cấu hình trạng thái'
  return `Đã áp dụng cho ${result.updated} lead; ${result.unchanged} không đổi${result.blocked ? `; ${result.blocked} đơn đã chốt cần kiểm tra` : ''}${result.failed ? `; ${result.failed} lỗi cần xử lý` : ''}`
}
