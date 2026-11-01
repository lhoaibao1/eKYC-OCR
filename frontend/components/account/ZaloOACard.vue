<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { CheckCircle2, CircleAlert, Copy, Link2, MessageCircle } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Settings → Zalo OA: the unit's Official Account (backend/server/zalo_oa.go). The app's ID and secret key come from
// developers.zalo.me; "Kết nối OA" opens Zalo's permission page and Zalo brings the admin back here (?oa=…).
// The secret is write-only.
type View = { app_id: string; has_secret: boolean; connected: boolean; oa_id: string; oa_name: string; followers: number; expires_at: number; connected_at: number; last_error: string; callback_url: string; uat: boolean; has_share_key: boolean; share_hint: string; share_at: number; token_url: string; share_key?: string }
const client = useQueryClient()
const key = ["/api/v1/tenant/zalo-oa"]
const query = useQuery({ queryKey: key, queryFn: () => api<{ data: View }>("/api/v1/tenant/zalo-oa") })
const v = computed(() => query.data.value?.data)
const appId = ref("")
const secret = ref("")
watch(() => v.value?.app_id, (a) => { appId.value = a ?? "" }, { immediate: true })
const busy = ref(false)

const route = useRoute()
const router = useRouter()
onMounted(() => {
  const r = String(route.query.oa || "")
  if (!r) return
  const msg: Record<string, [string, string]> = {
    ok: ["success", "Đã kết nối Zalo OA"],
    denied: ["error", "Chưa cấp quyền trên Zalo"],
    expired: ["error", "Lượt kết nối đã hết hạn, bấm Kết nối OA lại"],
    failed: ["error", "Zalo không cấp được token, xem lỗi trong thẻ Zalo OA"],
  }
  const [tone, title] = msg[r] ?? ["error", "Kết nối OA không thành công"]
  toast({ tone: tone as "success" | "error", title })
  router.replace({ query: { ...route.query, oa: undefined }, hash: route.hash })
})

async function run(fn: () => Promise<{ data: View }>, done: string) {
  busy.value = true
  try {
    client.setQueryData(key, await fn())
    toast({ tone: "success", title: done })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thực hiện được") })
  } finally {
    busy.value = false
  }
}
const save = () => run(async () => {
  const out = await api<{ data: View }>("/api/v1/tenant/zalo-oa", { method: "PUT", body: { app_id: appId.value.trim(), secret: secret.value.trim() } })
  secret.value = ""
  return out
}, "Đã lưu ứng dụng Zalo")
const check = () => run(() => api<{ data: View }>("/api/v1/tenant/zalo-oa/check", { method: "POST" }), "OA đang hoạt động")
async function connect() {
  busy.value = true
  try {
    const res = await api<{ data: { url: string } }>("/api/v1/tenant/zalo-oa/connect", { method: "POST" })
    window.location.href = res.data.url
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không mở được trang cấp quyền") })
    busy.value = false
  }
}
async function disconnect() {
  if (!(await askConfirm({ kind: "danger", title: "Ngắt kết nối Zalo OA? Hệ thống sẽ không gửi được gì qua OA cho tới khi kết nối lại.", ok: "Ngắt kết nối" }))) return
  await run(() => api<{ data: View }>("/api/v1/tenant/zalo-oa/connection", { method: "DELETE" }), "Đã ngắt kết nối OA")
}
// Dùng chung OA: the website's key, shown once.
const shareKey = ref("")
async function makeShareKey() {
  if (v.value?.has_share_key && !(await askConfirm({ kind: "key", title: "Tạo khóa mới cho web dùng chung OA? Khóa cũ ngừng hoạt động ngay, web phải dán khóa mới.", ok: "Tạo khóa mới" }))) return
  busy.value = true
  try {
    const res = await api<{ data: View }>("/api/v1/tenant/zalo-oa/share-key", { method: "POST" })
    shareKey.value = res.data.share_key || ""
    const { share_key: _, ...rest } = res.data
    client.setQueryData(key, { data: rest })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tạo được khóa") })
  } finally {
    busy.value = false
  }
}
async function revokeShareKey() {
  if (!(await askConfirm({ kind: "danger", title: "Thu hồi khóa? Web đang dùng chung OA sẽ không lấy được token nữa.", ok: "Thu hồi" }))) return
  shareKey.value = ""
  await run(() => api<{ data: View }>("/api/v1/tenant/zalo-oa/share-key", { method: "DELETE" }), "Đã thu hồi khóa")
}
async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast({ tone: "success", title: "Đã chép" })
  } catch {
    toast({ tone: "error", title: "Không chép được, hãy bôi đen và chép tay" })
  }
}
async function copyCallback() {
  try {
    await navigator.clipboard.writeText(v.value?.callback_url || "")
    toast({ tone: "success", title: "Đã chép địa chỉ" })
  } catch {
    toast({ tone: "error", title: "Không chép được, hãy bôi đen và chép tay" })
  }
}
const until = computed(() => (v.value?.expires_at ? new Date(v.value.expires_at * 1000).toLocaleString("vi-VN", { hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit" }) : ""))
</script>
<template>
  <section id="zalo-oa" class="nova-card zb">
    <header class="zb__head">
      <span class="zb__icon"><MessageCircle :size="20" /></span>
      <div>
        <h2>Zalo OA (Official Account)</h2>
        <p>Kết nối Official Account của đơn vị để hệ thống gửi tin qua OA. Lấy ID ứng dụng và khóa bí mật trong developers.zalo.me.</p>
      </div>
    </header>
    <p v-if="v?.connected" class="zb__status zb__status--ok">
      <CheckCircle2 :size="15" />
      <span><b>{{ v.oa_name || "OA" }}</b> <template v-if="v.oa_id">({{ v.oa_id }})</template> · đã kết nối<template v-if="v.followers"> · {{ v.followers.toLocaleString("vi-VN") }} người quan tâm</template><template v-if="until"> · token đến {{ until }}, tự gia hạn</template></span>
    </p>
    <p v-else-if="v?.has_secret" class="zb__status"><CircleAlert :size="15" /><span>Đã lưu ứng dụng, chưa kết nối OA. Bấm <b>Kết nối OA</b> và cấp quyền bằng tài khoản quản trị OA.</span></p>
    <p v-if="v?.last_error" class="zb__warn">Lỗi gần nhất từ Zalo: {{ v.last_error }}</p>
    <p v-if="v?.uat" class="zb__warn">Đây là UAT: Zalo chỉ trả kết quả về Prod, nên kết nối OA làm trên app.3rdvn.io.vn.</p>
    <div class="zb__grid">
      <Field label="ID ứng dụng (App ID)"><Input v-model="appId" inputmode="numeric" spellcheck="false" placeholder="Dãy số trong developers.zalo.me" /></Field>
      <Field label="Khóa bí mật (Secret Key)"><Input v-model="secret" type="password" autocomplete="new-password" :placeholder="v?.has_secret ? 'Đã lưu. Để trống nếu giữ nguyên' : 'Dán khóa bí mật của ứng dụng'" /></Field>
    </div>
    <details class="zb__how" :open="!v?.connected">
      <summary>Cấu hình trên developers.zalo.me</summary>
      <ol>
        <li>Mở ứng dụng → <b>Official Account</b> → <b>Thiết lập đường dẫn yêu cầu cấp quyền</b>.</li>
        <li>Ô <b>Official Account Callback Url</b> dán địa chỉ dưới rồi bấm Cập nhật. Code Challenge và State để trống.
          <span class="oa__cb"><code>{{ v?.callback_url }}</code><button type="button" class="oa__copy" aria-label="Chép địa chỉ" @click="copyCallback"><Copy :size="14" /></button></span></li>
        <li>Chỉ tích quyền cần dùng: <b>Gửi tin nhắn</b>, <b>Quản lý thông tin OA</b>. ZNS (gửi tin qua số điện thoại) chỉ khi cần.</li>
        <li>Lưu ID ứng dụng và khóa bí mật ở trên, bấm <b>Kết nối OA</b>, đăng nhập Zalo của quản trị OA và bấm Cho phép.</li>
      </ol>
    </details>
    <div v-if="v?.connected" class="oa__share">
      <b>Cho web khác dùng chung OA</b>
      <p>Trang như 3rdhubvietnam.tech dùng khóa này để lấy token OA đang chạy rồi tự gửi tin qua Zalo. Web chỉ nhận token, không nhận khóa bí mật ứng dụng, nên việc gia hạn vẫn do hệ thống này lo.</p>
      <span class="oa__cb"><code>GET {{ v.token_url }}</code><button type="button" class="oa__copy" aria-label="Chép địa chỉ" @click="copyText(v.token_url)"><Copy :size="14" /></button></span>
      <div v-if="shareKey" class="oa__key">
        <b>Khóa mới — chỉ hiện một lần, chép ngay:</b>
        <span class="oa__cb"><code>{{ shareKey }}</code><button type="button" class="oa__copy" aria-label="Chép khóa" @click="copyText(shareKey)"><Copy :size="14" /></button></span>
      </div>
      <p v-else-if="v.has_share_key">Đang dùng khóa kết thúc bằng <b>…{{ v.share_hint }}</b>.</p>
      <div class="zb__acts">
        <Button type="button" variant="secondary" :disabled="busy" @click="makeShareKey">{{ v.has_share_key ? "Tạo khóa mới" : "Tạo khóa" }}</Button>
        <Button v-if="v.has_share_key" type="button" variant="ghost" :disabled="busy" @click="revokeShareKey">Thu hồi khóa</Button>
      </div>
    </div>
    <div class="zb__acts">
      <Button type="button" variant="secondary" :disabled="busy" @click="save">Lưu</Button>
      <Button type="button" :disabled="busy || !v?.has_secret || v?.uat" @click="connect"><Link2 :size="15" /> {{ v?.connected ? "Kết nối lại" : "Kết nối OA" }}</Button>
      <Button v-if="v?.connected" type="button" variant="secondary" :disabled="busy" @click="check">Kiểm tra</Button>
      <Button v-if="v?.connected" type="button" variant="ghost" :disabled="busy" @click="disconnect">Ngắt kết nối</Button>
    </div>
  </section>
</template>
<style scoped>
.zb { display: grid; gap: 12px; }
.zb__head { display: flex; gap: 14px; align-items: flex-start; }
.zb__head h2 { margin: 0; font-size: 1.1rem; font-weight: 600; color: inherit; }
.zb__head p { margin: 4px 0 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .86rem; line-height: 1.5; }
.zb__icon { display: grid; place-items: center; flex: none; width: 44px; height: 44px; border-radius: 12px; color: #0068ff; background: rgba(0, 104, 255, .1); }
.zb__status { display: flex; gap: 8px; align-items: center; margin: 0; padding: 8px 12px; border-radius: 10px; font-size: .86rem; background: rgba(217, 119, 6, .08); color: #b45309; }
.zb__status--ok { background: rgba(22, 163, 74, .1); color: #15803d; }
.zb__status :deep(svg) { display: inline-block !important; flex: none; }
.zb__grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 12px; }
.zb__warn { margin: 0; padding: 8px 12px; border-radius: 10px; background: rgba(217, 119, 6, .08); color: #b45309; font-size: .86rem; overflow-wrap: anywhere; }
.zb__how { padding: 10px 14px; border: 1px dashed var(--color-border-default); border-radius: 12px; font-size: .88rem; }
.zb__how summary { cursor: pointer; font-weight: 600; }
.zb__how ol { margin: 8px 0 0; padding-left: 20px; display: grid; gap: 6px; line-height: 1.5; }
.oa__cb { display: flex; align-items: center; gap: 6px; margin-top: 6px; }
.oa__cb code { flex: 1; min-width: 0; padding: 6px 10px; border-radius: 8px; background: rgba(0, 104, 255, .08); font-size: .8rem; overflow-wrap: anywhere; }
.oa__copy { display: grid; place-items: center; width: 30px; height: 30px; border: 1px solid var(--color-border-default); border-radius: 8px; background: transparent; color: inherit; cursor: pointer; }
.oa__share { display: grid; gap: 8px; padding: 12px 14px; border: 1px solid var(--color-border-default); border-radius: 12px; font-size: .88rem; }
.oa__share p { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); }
.oa__key { display: grid; gap: 6px; padding: 10px; border-radius: 10px; border: 1px solid rgba(217, 119, 6, .4); background: rgba(217, 119, 6, .06); }
.zb__acts { display: flex; flex-wrap: wrap; gap: 8px; }
@media (max-width: 640px) { .zb__grid { grid-template-columns: minmax(0, 1fr); } }
</style>
