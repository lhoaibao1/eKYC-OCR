<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { AlertTriangle, Download, PenLine } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { downloadFile } from "~/lib/download"
import { errorMessage } from "~/lib/feedback"
import { formatStamp } from "~/lib/format/date"
import { toast } from "~/stores/toast"

// Hợp đồng dịch vụ in the app (owner, 2026-10-11): where the member's contract stands and the contract itself.
// Signing is not here: "Ký hợp đồng" opens the contract site (econtract.…) with a one-time link, like eKYC.
// Only members the admin asked to sign have a contract at all.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const phone = usePhone()
type PartyB = { name: string; date_of_birth: string; id_number: string; id_issue_date: string; id_issue_place: string; address: string; phone: string; account_name: string; account_number: string; bank: string; branch: string; tax_code: string }
type Contract = { id?: string; version?: number; status: "none" | "requested" | "signed" | "approved" | "void" | "cancelled"; number?: string; party_b?: PartyB; missing?: string[]; signed_at?: string; signed_email?: string; ip?: string; device?: string; digest?: string; approved_at?: string; company_signed?: boolean; company_signer?: string; close_reason?: string }
const contract = useQuery({ queryKey: ["/api/v1/tenant/contract", false], queryFn: () => api<{ data: Contract }>("/api/v1/tenant/contract") })
const c = computed(() => contract.data.value?.data)
const has = computed(() => !!c.value && c.value.status !== "none")
const missing = computed(() => c.value?.missing ?? [])
const label: Record<string, [string, string]> = {
  requested: ["Chờ bạn ký", "warn"], signed: ["Đã ký · chờ công ty duyệt", "info"], approved: ["Đã duyệt", "ok"],
  void: ["Đã hủy", "bad"], cancelled: ["Đã hủy yêu cầu", "bad"],
}
const dmy = (v?: string) => (v && /^\d{4}-\d{2}-\d{2}$/.test(v) ? v.split("-").reverse().join("/") : v || "")
const rows = computed<[string, string][]>(() => {
  const b = c.value?.party_b
  if (!b) return []
  return [
    ["Họ và tên", b.name.toUpperCase()], ["Ngày sinh", dmy(b.date_of_birth)], ["Số CCCD", b.id_number], ["Ngày cấp", dmy(b.id_issue_date)],
    ["Nơi cấp", b.id_issue_place], ["Địa chỉ thường trú", b.address], ["Điện thoại", b.phone], ["Chủ tài khoản", b.account_name.toUpperCase()],
    ["Số tài khoản", b.account_number], ["Ngân hàng", b.bank], ["Chi nhánh", b.branch], ["Mã số thuế", b.tax_code || "Không có"],
  ]
})
const proof = computed<[string, string][]>(() => {
  const x = c.value
  if (!x?.signed_at) return []
  const out: [string, string][] = [["Ký lúc", formatStamp(x.signed_at)], ["Xác thực", `OTP email ${x.signed_email ?? ""}`], ["IP", x.ip ?? ""], ["Thiết bị", x.device ?? ""], ["Mã toàn vẹn", x.digest ? `${x.digest.slice(0, 6)}…${x.digest.slice(-6)}` : ""]]
  if (x.approved_at) out.push(["Công ty duyệt", formatStamp(x.approved_at)])
  if (x.company_signer) out.push(["Chữ ký số", x.company_signer])
  return out
})
const docVersion = computed(() => [c.value?.id, c.value?.status, JSON.stringify(c.value?.party_b ?? {})].join("|"))
const going = ref(false)
async function goSign() {
  going.value = true
  try {
    const res = await api<{ data: { url: string } }>("/api/v1/tenant/contract/handoff", { method: "POST" })
    window.location.assign(res.data.url)
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không mở được trang ký") })
    going.value = false
  }
}
async function download(signedCopy = false) {
  try {
    await downloadFile(`/api/v1/tenant/contract/file${signedCopy ? "?signed=1" : ""}`, "hop-dong.docx")
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tải được hợp đồng") })
  }
}
</script>
<template>
  <div :class="phone ? 'mx-page' : 'grid gap-4'">
    <MxHero v-if="phone" title="Hợp đồng" sub="Hợp đồng dịch vụ của bạn" fallback="/account" />
    <template v-else>
      <PageHeader eyebrow="Tài khoản" title="Hợp đồng dịch vụ" description="Xem hợp đồng và ký điện tử ở trang ký riêng (mã OTP gửi về email)." />
      <AccountNav />
    </template>
    <p v-if="contract.data.value && !has" class="kc__off">Bạn chưa có hợp đồng nào cần ký.</p>
    <div v-if="c && has" class="kc-layout" :class="{ 'mx-body': phone }">
      <ContractViewer v-if="!phone" class="kc-doc" src="/api/v1/tenant/contract/file" :version="docVersion" />
      <div class="kc" :class="{ 'kc--side': !phone }">
        <section class="kc__card kc__head">
          <div><small>Số hợp đồng</small><b>{{ c.number || "Chưa có (cần số CCCD)" }}<span v-if="(c.version ?? 1) > 1"> · lần {{ c.version }}</span></b></div>
          <span class="kc__pill" :class="`kc__pill--${label[c.status]?.[1]}`">{{ label[c.status]?.[0] }}</span>
          <p class="kc__note">
            <template v-if="c.status === 'requested'">Bấm Ký hợp đồng để mở trang ký. Chưa ký thì chưa rút được tiền.</template>
            <template v-else-if="c.status === 'signed'">Bạn đã ký. Công ty sẽ ký số để duyệt.</template>
            <template v-else-if="c.status === 'approved'">Hợp đồng đã có chữ ký số của công ty.</template>
            <template v-else>{{ c.close_reason }}</template>
          </p>
        </section>
        <div v-if="c.status === 'requested' && missing.length" class="kc__alert">
          <AlertTriangle :size="20" />
          <span>Hồ sơ còn thiếu <b>{{ missing.join(", ") }}</b>. Bổ sung ở <NuxtLink to="/account">Thông tin cá nhân</NuxtLink>, <NuxtLink to="/account/identity">Định danh</NuxtLink> hoặc <NuxtLink to="/account/payment">Thanh toán</NuxtLink> rồi ký.</span>
        </div>
        <section v-if="proof.length" class="kc__card">
          <b class="kc__title">Chữ ký</b>
          <dl class="kc__rows"><div v-for="[k, v] in proof" :key="k"><dt>{{ k }}</dt><dd>{{ v }}</dd></div></dl>
        </section>
        <section class="kc__card">
          <div class="kc__title"><b>Bên B · thông tin của bạn</b><NuxtLink v-if="c.status === 'requested'" to="/account">Sửa hồ sơ</NuxtLink></div>
          <small class="kc__sub">{{ c.signed_at ? "Đúng như lúc bạn ký" : "Lấy tự động từ hồ sơ và định danh" }}</small>
          <dl class="kc__rows"><div v-for="[k, v] in rows" :key="k"><dt>{{ k }}</dt><dd :class="{ 'kc__miss': !v }">{{ v || "Chưa có" }}</dd></div></dl>
        </section>
        <div class="kc__actions" :class="{ 'kc__actions--bar': phone && c.status === 'requested' }">
          <Button v-if="c.status === 'requested'" type="button" class="kc__go" :disabled="going || missing.length > 0 || !c.number" @click="goSign"><PenLine :size="18" /> Ký hợp đồng</Button>
          <Button v-if="c.status === 'approved' && c.company_signed" type="button" class="kc__go" @click="download(true)"><Download :size="18" /> Tải bản đã duyệt</Button>
          <Button v-if="!(phone && c.status === 'requested')" type="button" variant="outline" class="kc__go" @click="download()"><Download :size="18" /> Tải hợp đồng (.docx)</Button>
        </div>
      </div>
      <ContractViewer v-if="phone" class="kc-doc" src="/api/v1/tenant/contract/file" :version="docVersion" />
    </div>
  </div>
</template>
<style scoped>
.kc-layout { display: grid; gap: 14px; }
.kc__off { margin: 0; padding: 16px; border-radius: 16px; background: var(--hub-card, #fff); color: var(--hub-muted, #6b6880); }
.kc { display: grid; gap: 12px; align-content: start; }
@media (min-width: 1024px) {
  .kc-layout:not(.mx-body) { grid-template-columns: minmax(0, 1fr) 360px; align-items: start; }
  .kc--side { position: sticky; top: 16px; max-height: calc(100vh - 32px); overflow: auto; }
}
.kc__card { display: flex; flex-direction: column; padding: 14px 16px; border-radius: 20px; background: var(--hub-card, #fff); box-shadow: 0 1px 2px rgba(22,19,43,.04), 0 8px 24px rgba(22,19,43,.06); }
.kc__head { display: grid; grid-template-columns: 1fr auto; align-items: center; gap: 4px 12px; }
.kc__head small { font-size: .75rem; color: var(--hub-muted, #6b6880); }
.kc__head b { display: block; font-size: 1.05rem; font-weight: 800; }
.kc__head b span { color: var(--hub-accent, #6d4aff); }
.kc__note { grid-column: 1 / -1; margin: 6px 0 0; font-size: .8rem; color: var(--hub-muted, #6b6880); }
.kc__pill { height: 26px; padding: 0 11px; border-radius: 999px; display: inline-flex; align-items: center; font-size: .75rem; font-weight: 700; white-space: nowrap; }
.kc__pill--warn { background: #fff4df; color: #b26a00; }
.kc__pill--info { background: #f0ecff; color: #6d4aff; }
.kc__pill--ok { background: #e6f6ef; color: #0f8a5f; }
.kc__pill--bad { background: #fdecef; color: #c23b4e; }
.kc__alert { display: flex; gap: 10px; padding: 12px 14px; border-radius: 16px; background: #fdecef; color: #c23b4e; font-size: .82rem; line-height: 1.45; }
.kc__alert :deep(svg) { flex-shrink: 0; }
.kc__alert a { color: inherit; font-weight: 700; }
.kc__title { display: flex; justify-content: space-between; align-items: baseline; gap: 8px; }
.kc__title a { font-size: .8rem; font-weight: 700; color: var(--hub-accent, #6d4aff); text-decoration: none; }
.kc__sub { font-size: .75rem; color: var(--hub-soft, #9a97ad); margin: 2px 0 6px; }
.kc__rows { margin: 0; }
.kc__rows div { display: flex; justify-content: space-between; gap: 12px; padding: 9px 0; border-top: 1px solid var(--hub-line, #eeebf5); }
.kc__rows div:first-child { border-top: 0; }
.kc__rows dt { font-size: .8rem; color: var(--hub-muted, #6b6880); flex-shrink: 0; }
.kc__rows dd { margin: 0; font-size: .85rem; font-weight: 700; text-align: right; word-break: break-word; }
.kc__miss { color: #c23b4e; }
.kc__actions { display: grid; gap: 10px; }
.kc__actions--bar { position: fixed; z-index: 30; left: 12px; right: 12px; bottom: calc(env(safe-area-inset-bottom) + 90px); padding: 10px; border-radius: 20px; background: var(--hub-card, #fff); box-shadow: 0 -6px 24px rgba(22,19,43,.14); }
.kc-layout.mx-body { padding-bottom: 120px; }
.kc__go { height: 50px; gap: 8px; font-weight: 800; }
</style>
