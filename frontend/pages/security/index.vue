<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ShieldCheck } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Settings → Security: the unit's rules for 2-step sign-in and session length (admins), and each person's own
// set-up of the authenticator app. 2-step is OFF until an admin switches it on here.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const route = useRoute()
const tenant = useTenantStore()
const { can } = useAccess()
const manage = computed(() => can("settings.manage"))
const client = useQueryClient()
const key = ["/api/v1/tenant/twofa-settings"]
type TwofaSettings = { mode: string; issuer: string; account: string; default_issuer: string }
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: TwofaSettings }>("/api/v1/tenant/twofa-settings") })
const mode = ref("off")
// How accounts appear inside the authenticator app.
const issuer = ref("")
const account = ref("name")
watch(() => query.data.value?.data, (v) => {
  if (!v) return
  mode.value = v.mode
  issuer.value = v.issuer
  account.value = v.account || "name"
}, { immediate: true })
const accountOptions = [
  { value: "name", label: "Tên người dùng (Nguyễn Văn A)" },
  { value: "code", label: "Mã nhân viên (RD26001)" },
  { value: "email", label: "Email" },
  { value: "app", label: "Chỉ tên ứng dụng" },
]
const shownIssuer = computed(() => issuer.value.trim() || query.data.value?.data.default_issuer || "3RDHub Vietnam")
const shownAccount = computed(() => ({ name: "Nguyễn Văn A", code: "RD26001", email: "nguyenvana@3rd-vn.io.vn", app: shownIssuer.value } as Record<string, string>)[account.value])
const changed = computed(() => {
  const d = query.data.value?.data
  return !!d && (mode.value !== d.mode || issuer.value !== d.issuer || account.value !== (d.account || "name"))
})
const saving = ref(false)
const modes = [
  { value: "off", label: "Tắt", text: "Không ai bị hỏi mã, không ai thấy phần thiết lập. Đây là mặc định." },
  { value: "optional", label: "Tùy chọn", text: "Ai muốn thì tự bật cho tài khoản của mình." },
  { value: "admins", label: "Bắt buộc với quản trị viên", text: "Quản trị viên phải bật ở lần vào tiếp theo; người khác tùy chọn." },
  { value: "all", label: "Bắt buộc với mọi người", text: "Ai chưa bật sẽ bị chuyển tới đây ở lần vào tiếp theo." },
]
async function save() {
  saving.value = true
  try {
    client.setQueryData(key, await api("/api/v1/tenant/twofa-settings", { method: "PUT", body: { mode: mode.value, issuer: issuer.value, account: account.value } }))
    await tenant.load(true)
    toast({ tone: "success", title: "Đã lưu cấu hình xác thực 2 lớp" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}
const phone = usePhone() // concept M8 (2026-10-11)
</script>
<template>
  <div :class="phone ? 'mx-page' : 'grid gap-4'">
    <MxHero v-if="phone" title="Bảo mật 2 lớp" sub="Mã 6 số từ ứng dụng xác thực" fallback="/account" />
    <PageHeader v-else eyebrow="Hệ thống" title="Bảo mật đăng nhập" :description="manage ? 'Xác thực 2 lớp và thời hạn đăng nhập.' : 'Thiết lập xác thực 2 lớp cho tài khoản của bạn.'" />
    <div :class="phone ? 'mx-body' : 'contents'">

    <p v-if="route.query.required" class="sc-required" role="alert">Đơn vị yêu cầu xác thực 2 lớp. Hãy thiết lập bên dưới để tiếp tục sử dụng.</p>

    <section v-if="manage" :class="phone ? 'mx-card sc' : 'nova-card sc'">
      <h2><ShieldCheck :size="18" /> Xác thực 2 lớp (cho cả đơn vị)</h2>
      <p class="sc-hint">Ngoài mật khẩu, đăng nhập cần thêm mã 6 số từ ứng dụng trên điện thoại (Google Authenticator, Microsoft Authenticator, Authy…). Không cần cấu hình gì thêm trên máy chủ, cũng không tốn phí SMS.</p>
      <label v-for="m in modes" :key="m.value" class="sc-mode" :class="{ 'is-on': mode === m.value }">
        <input v-model="mode" type="radio" name="twofa" :value="m.value" :disabled="!manage" />
        <span><b>{{ m.label }}</b><small>{{ m.text }}</small></span>
      </label>
      <div class="sc-label">
        <h3>Hiển thị trong ứng dụng xác thực</h3>
        <div class="sc-label__grid">
          <Field label="Tên ứng dụng"><Input v-model="issuer" maxlength="40" :placeholder="query.data.value?.data.default_issuer || '3RDHub Vietnam'" :disabled="!manage" /></Field>
          <Field label="Dòng tài khoản"><Select v-model="account" :options="accountOptions" placeholder="" :disabled="!manage" /></Field>
        </div>
        <div class="sc-otp" aria-label="Xem trước trong Google Authenticator">
          <span class="sc-otp__icon">{{ shownIssuer.slice(0, 1) }}</span>
          <span class="sc-otp__text"><b>{{ shownIssuer }}</b><small>{{ shownAccount }}</small><em>123 456</em></span>
        </div>
        <p class="sc-hint">Áp dụng cho lần thiết lập mới. Ai đã thêm từ trước muốn đổi tên thì tắt rồi bật lại xác thực 2 lớp (hoặc đổi tên ngay trong app).</p>
      </div>
      <div v-if="manage"><Button type="button" :disabled="saving || !changed" @click="save">Lưu</Button></div>
      <p v-else class="sc-hint">Chỉ người có quyền quản lý cài đặt mới đổi được.</p>
      <details class="sc-guide">
        <summary>Cách triển khai</summary>
        <ol>
          <li>Chọn chế độ ở trên rồi bấm <b>Lưu</b>. Khi đang <b>Tắt</b>, mọi thứ hoạt động như cũ.</li>
          <li>Mỗi người tự thiết lập một lần ở phần "Tài khoản của tôi" bên dưới: cài app xác thực, quét mã QR, nhập mã 6 số, lưu 8 mã khôi phục.</li>
          <li>Từ đó mỗi lần đăng nhập bằng mật khẩu sẽ hỏi thêm mã. Đăng nhập Google / Microsoft / Zalo dùng bước xác thực của chính nhà cung cấp nên không hỏi mã này.</li>
          <li>Ai mất điện thoại và mã khôi phục: vào trang thành viên bấm <b>Tắt 2 lớp</b> để họ thiết lập lại.</li>
          <li>Nên thử bằng tài khoản của bạn trước, giữ phiên đăng nhập của bạn mở, rồi mới chọn "Bắt buộc".</li>
        </ol>
      </details>
    </section>

    <TwoFactorPanel v-if="query.data.value && query.data.value.data.mode !== 'off'" />
    <p v-else class="sc-hint">Xác thực 2 lớp đang tắt nên chưa có gì để thiết lập.</p>

    <SessionSettingsCard v-if="manage" />
    </div>
  </div>
</template>
<style scoped>
.sc { display: grid; gap: 10px; }
.contents { display: contents; }
.sc h2 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 1rem; font-weight: 600; }
.sc-hint { margin: 0; font-size: .88rem; color: var(--hub-muted, var(--color-body-subtle)); }
.sc-required { margin: 0; padding: 10px 12px; border-radius: 10px; background: rgba(217, 119, 6, .1); color: #b45309; font-size: .9rem; }
.sc-mode { display: flex; gap: 10px; align-items: flex-start; padding: 10px 12px; border: 1px solid var(--color-border-default); border-radius: 10px; cursor: pointer; }
.sc-mode.is-on { border-color: var(--hub-accent, #6d4aff); }
.sc-mode input { margin-top: 3px; accent-color: var(--hub-accent, #6d4aff); }
.sc-mode span { display: grid; gap: 2px; font-size: .92rem; }
.sc-mode small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .82rem; }
.sc-guide { font-size: .9rem; }
.sc-guide summary { cursor: pointer; font-weight: 600; }
.sc-guide ol { margin: 8px 0 0; padding-left: 20px; display: grid; gap: 6px; line-height: 1.5; }
.sc-label { display: grid; gap: 10px; padding-top: 10px; border-top: 1px solid var(--color-border-default); }
.sc-label h3 { margin: 0; font-size: .95rem; font-weight: 600; color: inherit; }
.sc-label__grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 12px; max-width: 640px; }
.sc-otp { display: flex; align-items: center; gap: 12px; max-width: 360px; padding: 12px 14px; border-radius: 14px; background: color-mix(in srgb, currentColor 5%, transparent); }
.sc-otp__icon { display: grid; place-items: center; flex: none; width: 36px; height: 36px; border-radius: 50%; background: var(--hub-accent, #6d4aff); color: #fff; font-weight: 700; }
.sc-otp__text { display: grid; gap: 1px; min-width: 0; }
.sc-otp__text b { font-size: .92rem; }
.sc-otp__text small { color: var(--hub-muted, var(--color-body-subtle)); font-size: .8rem; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.sc-otp__text em { font-style: normal; font-size: 1.35rem; letter-spacing: .06em; color: var(--hub-accent, #6d4aff); font-weight: 600; }
</style>
