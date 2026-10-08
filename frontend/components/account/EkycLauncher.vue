<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { BadgeCheck, CircleAlert, Clock, ExternalLink, IdCard, LoaderCircle, QrCode, Smartphone } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// eKYC runs on its own site. From here the person opens it (a one-time link, 30 minutes) on this device, or scans
// a QR code to do it on their phone, which has the better camera.
type Kyc = { phone_active?: boolean; phone_step?: string; status: "none" | "requested" | "pending" | "approved" | "rejected"; full_name: string; id_number: string; date_of_birth: string; note: string; submitted_at: number }
const busy = ref(false)
const qr = ref("")
const link = ref("")
const waiting = ref(false) // a link is out: check every few seconds whether the phone has sent it
const query = useQuery({
  queryKey: ["/api/v1/tenant/account/kyc"],
  queryFn: () => api<{ data: Kyc }>("/api/v1/tenant/account/kyc"),
  refetchInterval: computed(() => (waiting.value ? 3000 : false)), // one request at a time; paused while the tab is hidden
})
const tenant = useTenantStore()
watch(() => query.data.value?.data, async (now, before) => {
  if (!waiting.value || !before || now?.submitted_at === before.submitted_at) return
  waiting.value = false
  qr.value = ""
  toast({ tone: "success", title: "Đã nhận hồ sơ định danh", description: "Đang chờ phê duyệt định danh." })
  await tenant.load(true) // next: bank account and tax code
  if (tenant.context?.payment_required) await navigateTo({ path: "/account/payment", query: { required: "1" } })
})
const kyc = computed(() => query.data.value?.data)
const statusLabel = { none: "Chưa định danh", requested: "Cần định danh lại", pending: "Chờ phê duyệt định danh", approved: "Phê duyệt tài khoản thành công", rejected: "Cần làm lại" } as const
async function handoff(phone = false) {
  const res = await api<{ data: { url: string } }>("/api/v1/tenant/account/kyc/handoff", { method: "POST", body: phone ? { phone: true } : undefined })
  link.value = res.data.url
  waiting.value = true
  return res.data.url
}
// Cancel the QR code: the link (and a phone session already open) dies, and the buttons come back.
async function cancelPhone() {
  waiting.value = false
  qr.value = ""
  await api("/api/v1/tenant/account/kyc/handoff/cancel", { method: "POST" }).catch(() => {})
}
async function here() {
  busy.value = true
  try {
    window.location.assign(await handoff())
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không mở được eKYC") })
    busy.value = false
  }
}
async function phone() {
  busy.value = true
  try {
    qr.value = await handoff(true)
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tạo được mã QR") })
  } finally {
    busy.value = false
  }
}
const vn = (iso: string) => (iso ? iso.split("-").reverse().join("/") : "—")
// A link is only made while identification is required (not done yet, sent back, or asked again).
const canStart = computed(() => kyc.value && ["none", "requested", "rejected"].includes(kyc.value.status))
</script>
<template>
  <section class="nova-card el">
    <header class="el-head">
      <span class="el-icon"><IdCard :size="22" /></span>
      <div>
        <h2>Xác minh danh tính (eKYC)</h2>
        <p>Chụp 2 mặt CCCD và xác thực khuôn mặt trên trang eKYC riêng. Nên làm trên điện thoại.</p>
      </div>
      <span v-if="kyc" class="el-badge" :class="`el-badge--${kyc.status}`">
        <BadgeCheck v-if="kyc.status === 'approved'" :size="14" /><Clock v-else-if="kyc.status === 'pending'" :size="14" /><CircleAlert v-else :size="14" />
        {{ statusLabel[kyc.status] }}
      </span>
    </header>
    <LoadingState v-if="query.isPending.value" />
    <template v-else-if="kyc">
      <p v-if="kyc.note && ['requested', 'rejected'].includes(kyc.status)" class="el-note">{{ kyc.status === "requested" ? "Quản trị viên yêu cầu định danh lại" : "Chưa được duyệt" }}: {{ kyc.note }}</p>
      <dl v-if="kyc.submitted_at" class="el-data">
        <dt>Họ và tên</dt><dd>{{ kyc.full_name }}</dd>
        <dt>Số CCCD</dt><dd>{{ kyc.id_number }}</dd>
        <dt>Ngày sinh</dt><dd>{{ vn(kyc.date_of_birth) }}</dd>
        <dt>Gửi lúc</dt><dd>{{ new Date(kyc.submitted_at * 1000).toLocaleString("vi-VN") }}</dd>
      </dl>
      <div v-if="canStart && !qr" class="el-actions">
        <Button type="button" :disabled="busy" @click="phone"><QrCode :size="16" /> Làm trên điện thoại (quét QR)</Button>
        <Button type="button" variant="outline" :disabled="busy" @click="here">
          <LoaderCircle v-if="busy" :size="16" class="el-spin" /><ExternalLink v-else :size="16" />
          Làm ngay trên máy này
        </Button>
      </div>
      <PhoneLink v-if="qr" :url="qr" :active="Boolean(kyc.phone_active)" :step="kyc.phone_step ?? ''" :busy="busy" @cancel="cancelPhone" @retry="phone" />
    </template>
  </section>
</template>
<style scoped>
.el { display: grid; gap: 14px; }
.el-head { display: flex; align-items: flex-start; gap: 12px; }
.el-head h2 { margin: 0; font-size: 1.05rem; font-weight: 600; }
.el-head p { margin: 2px 0 0; font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.el-icon { flex: none; display: grid; place-items: center; width: 40px; height: 40px; border-radius: 12px; color: var(--hub-accent, var(--color-brand)); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); }
.el-badge { margin-left: auto; flex: none; display: inline-flex; align-items: center; gap: 5px; padding: 4px 10px; border-radius: 999px; font-size: .78rem; font-weight: 600; background: rgba(107, 114, 128, .12); color: #6b7280; }
.el-badge--pending, .el-badge--requested { background: rgba(217, 119, 6, .13); color: #d97706; }
.el-badge--approved { background: rgba(22, 163, 74, .12); color: #16a34a; }
.el-badge--rejected { background: rgba(220, 38, 38, .12); color: #dc2626; }
.el-note { margin: 0; padding: 10px 12px; border-radius: 10px; background: rgba(217, 119, 6, .08); color: #b45309; font-size: .88rem; }
.el-data { display: grid; grid-template-columns: 110px minmax(0, 1fr); gap: 6px 12px; margin: 0; font-size: .9rem; }
.el-data dt { color: var(--hub-muted, var(--color-body-subtle)); }
.el-data dd { margin: 0; font-weight: 600; }
.el-actions { display: flex; flex-wrap: wrap; gap: 8px; }

.el-muted { font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle)); }
.el-spin { animation: el-spin 1s linear infinite; }
@keyframes el-spin { to { transform: rotate(360deg); } }
</style>
