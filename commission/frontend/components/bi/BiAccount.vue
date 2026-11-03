<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { Fingerprint, ScanFace, Trash2 } from "lucide-vue-next"
import { deviceBiometric, devicePasskey, finishRegister, passkeyCancelled, passkeyError, passkeySupported, prepareRegister, rememberPasskey, type Prepared } from "~/lib/passkey"

// Cài đặt → Bảo mật & đăng nhập of the Đối soát app (owner, 2026-11-01: "phải setup trong cài đặt chứ … Tài khoản của
// tôi làm gì t đâu có cần"): passkey (Face ID / Touch ID / vân tay) first, then the password.
const session = useSessionStore()
const client = useQueryClient()
const account = useQuery({ queryKey: ["/api/v1/tenant/account"], queryFn: () => api<{ data: { has_password?: boolean } }>("/api/v1/tenant/account") })
const hasPassword = computed(() => account.data.value?.data.has_password !== false)
const form = reactive({ current: "", next: "", again: "" })
const busy = ref(false)
async function save() {
  if (form.next.length < 8) return toast({ tone: "error", title: "Mật khẩu mới phải từ 8 ký tự" })
  if (form.next !== form.again) return toast({ tone: "error", title: "Mật khẩu nhập lại không khớp" })
  busy.value = true
  try {
    const was = hasPassword.value
    await api("/api/v1/tenant/account/password", { method: "POST", body: { current_password: form.current, new_password: form.next } })
    Object.assign(form, { current: "", next: "", again: "" })
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/account"] })
    toast({ tone: "success", title: was ? "Đã đổi mật khẩu" : "Đã đặt mật khẩu" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đổi được mật khẩu") })
  } finally {
    busy.value = false
  }
}

// Đăng nhập bằng Face ID / Touch ID / vân tay (owner, 2026-11-01): turned on per device, like a banking app.
type Passkey = { id: string; name: string; created_at: number; last_used_at: number }
const passkeys = useQuery({ queryKey: ["/api/v1/tenant/account/passkeys"], queryFn: () => api<{ data: Passkey[] }>("/api/v1/tenant/account/passkeys") })
const bio = ref(deviceBiometric()), supported = ref(false), mine = ref("")
onMounted(async () => { bio.value = deviceBiometric(); mine.value = devicePasskey(); supported.value = await passkeySupported() })
const thisOn = computed(() => !!mine.value && (passkeys.data.value?.data ?? []).some((p) => p.id === mine.value))
const pkPass = ref(""), pkBusy = ref(false)
const when = (sec: number) => (sec ? new Date(sec * 1000).toLocaleString("vi-VN", { dateStyle: "short", timeStyle: "short" }) : "Chưa dùng")
// Two taps, because Safari on iPhone opens Face ID only straight from a tap: "Tiếp tục" checks the password and
// prepares the device's challenge, then "Chạm để bật Face ID" opens Face ID with nothing awaited before it.
const prepared = ref<Prepared | null>(null)
async function prepare() {
  pkBusy.value = true
  try {
    prepared.value = await prepareRegister(pkPass.value)
    pkPass.value = ""
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không kiểm tra được mật khẩu") })
  } finally {
    pkBusy.value = false
  }
}
function turnOn() {
  const prep = prepared.value
  if (!prep || pkBusy.value) return
  pkBusy.value = true
  finishRegister(prep, `${bio.value.device} · ${bio.value.label}`)
    .then(async (id) => {
      mine.value = id
      prepared.value = null
      await client.invalidateQueries({ queryKey: ["/api/v1/tenant/account/passkeys"] })
      toast({ tone: "success", title: `Đã bật đăng nhập bằng ${bio.value.label}`, description: "Lần sau bấm nút trên trang đăng nhập, không cần mật khẩu." })
    })
    .catch((err) => {
      prepared.value = null // the challenge is spent or stale: start again from the password
      if (!passkeyCancelled(err)) toast({ tone: "error", title: err instanceof DOMException ? passkeyError(err, bio.value) : errorMessage(err, passkeyError(err, bio.value)) })
    })
    .finally(() => { pkBusy.value = false })
}
async function removeKey(p: Passkey) {
  if (!(await askConfirm({ kind: "delete", title: `Tắt đăng nhập bằng ${p.name}?`, body: "Thiết bị đó sẽ phải đăng nhập lại bằng mật khẩu.", ok: "Tắt" }))) return
  try {
    await api(`/api/v1/tenant/account/passkeys/${encodeURIComponent(p.id)}`, { method: "DELETE" })
    if (p.id === mine.value) { rememberPasskey(""); mine.value = "" }
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/account/passkeys"] })
    toast({ tone: "success", title: `Đã tắt ${p.name}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tắt được") })
  }
}
</script>

<template>
  <div class="bi-split pk-stack">
    <section class="v">
      <header class="v-h"><h4>Đăng nhập bằng {{ bio.label }} (passkey)</h4><small class="bi-muted">{{ session.user?.email }}</small></header>
      <p class="bi-muted">Như app ngân hàng: bật trên thiết bị này, lần sau bấm “Đăng nhập bằng {{ bio.label }}” là vào, không cần email và mật khẩu. Khóa nằm trong thiết bị, hệ thống chỉ giữ phần công khai để kiểm tra.</p>
      <p v-if="!supported" class="bi-notice">Thiết bị hoặc trình duyệt này chưa cho web dùng {{ bio.label }}. Hãy mở bằng Safari / Chrome trên máy có Face ID, Touch ID hoặc vân tay.</p>
      <p v-else-if="thisOn" class="pk-ok"><component :is="bio.kind === 'faceid' || bio.kind === 'hello' ? ScanFace : Fingerprint" :size="18" /> Đã bật trên {{ bio.device }} này</p>
      <div v-else-if="prepared" class="pk-on pk-ready">
        <button type="button" class="pk-tap" :disabled="pkBusy" @click="turnOn"><component :is="bio.kind === 'faceid' || bio.kind === 'hello' ? ScanFace : Fingerprint" :size="28" /><span>Chạm để bật {{ bio.label }}</span></button>
        <button type="button" class="ghost-btn" :disabled="pkBusy" @click="prepared = null">Hủy</button>
      </div>
      <form v-else class="pk-on" @submit.prevent="prepare">
        <input v-if="hasPassword" v-model="pkPass" type="password" autocomplete="current-password" placeholder="Nhập mật khẩu để xác nhận" aria-label="Mật khẩu xác nhận" />
        <button type="submit" class="pay-btn" :disabled="pkBusy || (hasPassword && !pkPass)"><component :is="bio.kind === 'faceid' || bio.kind === 'hello' ? ScanFace : Fingerprint" :size="16" /> Bật {{ bio.label }} trên {{ bio.device }} này</button>
      </form>
      <table v-if="passkeys.data.value?.data.length" class="v-table pk-list">
        <thead><tr><th>Thiết bị</th><th>Ngày bật</th><th>Dùng gần nhất</th><th /></tr></thead>
        <tbody><tr v-for="p in passkeys.data.value?.data" :key="p.id"><td>{{ p.name }}<small v-if="p.id === mine" class="pk-this">Thiết bị này</small></td><td>{{ when(p.created_at) }}</td><td>{{ when(p.last_used_at) }}</td><td class="n"><button type="button" class="ghost-btn" @click="removeKey(p)"><Trash2 :size="14" /> Tắt</button></td></tr></tbody>
      </table>
    </section>
    <section class="v">
      <header class="v-h"><h4>{{ hasPassword ? "Đổi mật khẩu" : "Đặt mật khẩu" }}</h4><button type="button" class="pay-btn" :disabled="busy || !form.next || (hasPassword && !form.current)" @click="save">Lưu mật khẩu</button></header>
      <form class="frm" autocomplete="on" @submit.prevent="save">
        <input type="email" :value="session.user?.email" autocomplete="username" hidden />
        <label v-if="hasPassword">Mật khẩu hiện tại<input v-model="form.current" type="password" autocomplete="current-password" /></label>
        <label>Mật khẩu mới<input v-model="form.next" type="password" autocomplete="new-password" minlength="8" /></label>
        <label>Nhập lại mật khẩu mới<input v-model="form.again" type="password" autocomplete="new-password" /></label>
      </form>
      <p class="bi-muted">Mật khẩu dùng chung cho tài khoản 3RDHub Vietnam của bạn.</p>
    </section>
  </div>
</template>

<style scoped>
.acc { display: grid; grid-template-columns: 160px 1fr; gap: 10px 16px; margin: 0; font-size: 13px; }
.acc dt { color: #605E5C; }
.acc dd { margin: 0; color: #252423; font-weight: 600; }
.pk-stack{display:grid;gap:12px}.pk-tap{display:inline-flex;align-items:center;gap:12px;min-height:52px;padding:10px 22px;border:0;border-radius:2px;background:#118DFF;color:#fff;font:600 15px "Segoe UI",Arial,sans-serif;cursor:pointer;animation:pk-glow 1.6s ease-in-out infinite}.pk-tap:disabled{opacity:.6;animation:none}@keyframes pk-glow{0%,100%{box-shadow:0 0 0 0 #118DFF66}50%{box-shadow:0 0 0 8px #118DFF00}}.pk-on{display:flex;gap:10px;align-items:center;margin:12px 0}.pk-on input{width:260px;height:32px;padding:0 10px;border:1px solid #8a8886;border-radius:2px}.pk-ok{display:flex;align-items:center;gap:8px;margin:12px 0;color:#107C10;font-weight:600}.pk-list{margin-top:12px}.pk-this{margin-left:8px;padding:1px 6px;border-radius:2px;background:#DEECF9;color:#004578;font-size:11px}
</style>
