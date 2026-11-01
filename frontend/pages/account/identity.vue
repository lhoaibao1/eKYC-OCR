<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useAccount } from "~/composables/useAccount"
import { ShieldCheck } from "lucide-vue-next"

// eKYC on: identity details come from eKYC only (done on the eKYC site) and are shown here, not edited.
// eKYC off (Cài đặt): the person types them in here.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const tenant = useTenantStore()
const ekycOn = computed(() => tenant.context?.ekyc_enabled !== false)
const { form, pending, load, save } = useAccount()
onMounted(() => { if (!ekycOn.value) load().catch(() => {}) })
const busy = ref(false)
const manualOK = computed(() => /^(\d{9}|\d{12})$/.test(form.id_number.trim()) && Boolean(form.date_of_birth && form.id_issue_date && form.id_issue_place && form.address.split(",").filter((x) => x.trim()).length >= 3))
async function saveManual() {
  if (!manualOK.value) return toast({ tone: "error", title: "Hãy điền đủ CCCD, ngày sinh, ngày cấp, nơi cấp và địa chỉ thường trú" })
  busy.value = true
  try {
    await save()
    await account.refetch()
    toast({ tone: "success", title: "Đã lưu thông tin định danh" })
    if (required.value) {
      await tenant.load(true)
      await navigateTo(tenant.context?.payment_required ? { path: "/account/payment", query: { required: "1" } } : "/dashboard")
    }
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
type Account = { id_number: string; date_of_birth: string; id_issue_date: string; id_issue_place: string; address: string; tax_code: string }
const account = useQuery({ queryKey: ["/api/v1/tenant/account"], queryFn: () => api<{ data: Account }>("/api/v1/tenant/account") })
const a = computed(() => account.data.value?.data)
const route = useRoute()
const required = computed(() => route.query.required === "1")
const phone = usePhone() // concept M2 (2026-10-11)
const vn = (iso?: string) => (iso ? iso.slice(0, 10).split("-").reverse().join("/") : "—")
</script>
<template>
  <div :class="phone ? ['mx-page', { 'mx-page--bar': !ekycOn }] : 'grid gap-4'">
    <MxHero v-if="phone" title="Định danh" sub="Dùng khi lập hợp đồng và trả hoa hồng" fallback="/account" />
    <PageHeader v-else eyebrow="Tài khoản" title="Thông tin định danh" :description="ekycOn ? 'Lấy từ CCCD qua eKYC; dùng khi lập hợp đồng và trả hoa hồng.' : 'Thông tin trên CCCD; dùng khi lập hợp đồng và trả hoa hồng.'" />
    <div :class="phone ? 'mx-body' : 'contents'">
    <p v-if="required" :class="phone ? 'mx-alert' : 'nova-card id-required'">Bạn cần <b>định danh</b> trước khi dùng hệ thống{{ ekycOn ? ": chụp 2 mặt CCCD gắn chip và xác thực khuôn mặt trên trang eKYC." : ": điền thông tin trên CCCD của bạn bên dưới." }}</p>
    <AccountNav v-else-if="!phone" />
    <template v-if="!ekycOn">
      <LoadingState v-if="pending" />
      <form v-else :class="phone ? 'mx-card mx-form' : 'nova-card nova-form'" @submit.prevent="saveManual">
        <p class="id-muted">Nhập đúng như trên CCCD của bạn. Thông tin dùng để lập hợp đồng và trả hoa hồng.</p>
        <Field label="Số CCCD"><Input v-model="form.id_number" inputmode="numeric" maxlength="12" /></Field>
        <Field label="Ngày sinh"><Input v-model="form.date_of_birth" type="date" /></Field>
        <Field label="Ngày cấp"><Input v-model="form.id_issue_date" type="date" /></Field>
        <Field label="Nơi cấp"><IssuePlaceSelect v-model="form.id_issue_place" /></Field>
        <Field label="Địa chỉ thường trú"><AddressPicker v-model="form.address" /></Field>
        <div v-if="phone" class="mx-actionbar"><button class="mx-btn" type="submit" :disabled="busy">{{ required ? "Lưu và tiếp tục" : "Lưu" }}</button></div>
        <button v-else class="btn btn--primary id-save" type="submit" :disabled="busy">{{ required ? "Lưu và tiếp tục" : "Lưu" }}</button>
      </form>
    </template>
    <EkycLauncher v-else />
    <section v-if="phone && ekycOn && a && a.id_number" class="mx-card">
      <div class="mx-status"><span class="id-ok"><ShieldCheck :size="22" /></span><div><b>Đã xác minh qua eKYC</b><small>Thông tin dưới đây lấy từ CCCD của bạn</small></div></div>
    </section>
    <section v-if="ekycOn && a && a.id_number" :class="phone ? 'mx-card id-data id-data--phone' : 'nova-card id-data'">
      <h2>Thông tin đã xác minh</h2>
      <dl>
        <dt>CCCD</dt><dd>{{ a.id_number }}</dd>
        <dt>Ngày sinh</dt><dd>{{ vn(a.date_of_birth) }}</dd>
        <dt>Ngày cấp</dt><dd>{{ vn(a.id_issue_date) }}</dd>
        <dt>Nơi cấp</dt><dd>{{ a.id_issue_place || "—" }}</dd>
        <dt>Thường trú</dt><dd>{{ a.address || "—" }}</dd>
        <dt>Mã số thuế</dt><dd>{{ a.tax_code || "—" }} <NuxtLink to="/account/payment" class="id-link">Sửa ở Thanh toán</NuxtLink></dd>
      </dl>
      <p class="id-muted">Thông tin định danh không sửa tay được. Nếu sai, Admin có thể yêu cầu bạn làm lại eKYC.</p>
    </section>
    </div>
  </div>
</template>
<style scoped>
.id-required { margin: 0; padding: 12px 16px; border-left: 4px solid #d97706; font-size: .92rem; }
.id-data { display: grid; gap: 10px; }
.id-data h2 { margin: 0; font-size: 1rem; font-weight: 600; }
.id-data dl { display: grid; grid-template-columns: 130px minmax(0, 1fr); gap: 8px 12px; margin: 0; font-size: .92rem; }
.id-data dt { color: var(--hub-muted, var(--color-body-subtle)); }
.id-data dd { margin: 0; font-weight: 500; }
.id-link { margin-left: 8px; font-size: .8rem; color: var(--hub-accent, var(--color-brand)); }
.contents { display: contents; }
.id-ok { color: #0f8a5f; background: color-mix(in srgb, #16a34a 14%, transparent); }
.id-data--phone dl { grid-template-columns: auto minmax(0, 1fr); }
.id-data--phone dd { text-align: right; font-weight: 700; }
.id-save { align-self: flex-start; width: auto; }
.id-muted { margin: 0; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
</style>