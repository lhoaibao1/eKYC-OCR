import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Gửi lại email cho một thành viên (backend picks: confirmation link, welcome mail with a new first password, or a
// set-password link for an account already in use).
const sentLabel: Record<string, string> = {
  verify: "Đã gửi lại email xác nhận đăng ký",
  welcome: "Đã gửi lại email tài khoản kèm mật khẩu đầu tiên mới",
  set_password: "Đã gửi email đặt lại mật khẩu",
}
import { askConfirm } from "~/composables/useConfirm"

export async function resendMemberMail(id: string, name: string) {
  if (!(await askConfirm({ kind: "send", title: `Gửi lại email cho ${name}?`, ok: "Gửi lại" }))) return
  try {
    const res = await api<{ data: { sent: string; email: string } }>(`/api/v1/publishers/${id}/resend-mail`, { method: "POST", body: {} })
    toast({ tone: "success", title: `${sentLabel[res.data.sent] ?? "Đã gửi email"} — ${res.data.email}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gửi được email") })
  }
}
