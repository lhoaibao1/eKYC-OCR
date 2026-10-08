<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useAccount } from "~/composables/useAccount"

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
const vn = (iso?: string) => (iso ? iso.slice(0, 10).split("-").reverse().join("/") : "—")
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Tài khoản" title="Thông tin định danh" :description="ekycOn ? 'Lấy từ CCCD qua eKYC; dùng khi lập hợp đồng và trả hoa hồng.' : 'Thông tin trên CCCD; dùng khi lập hợp đồng và trả hoa hồng.'" />
    <p v-if="required" class="nova-card id-required">Bạn cần <b>định danh</b> trước khi dùng hệ thống{{ ekycOn ? ": chụp 2 mặt CCCD gắn chip và xác thực khuôn mặt trên trang eKYC." : ": điền thông tin trên CCCD của bạn bên dưới." }}</p>
    <AccountNav v-else />
    <template v-if="!ekycOn">
      <LoadingState v-if="pending" />
      <form v-else class="nova-card nova-form" @submit.prevent="saveManual">
        <p class="id-muted">Nhập đúng như trên CCCD của bạn. Thông tin dùng để lập hợp đồng và trả hoa hồng.</p>
        <Field label="Số CCCD"><Input v-model="form.id_number" inputmode="numeric" maxlength="12" /></Field>
        <Field label="Ngày sinh"><Input v-model="form.date_of_birth" type="date" /></Field>
        <Field label="Ngày cấp"><Input v-model="form.id_issue_date" type="date" /></Field>
        <Field label="Nơi cấp"><IssuePlaceSelect v-model="form.id_issue_place" /></Field>
        <Field label="Địa chỉ thường trú"><AddressPicker v-model="form.address" /></Field>
        <button class="btn btn--primary id-save" type="submit" :disabled="busy">{{ required ? "Lưu và tiếp tục" : "Lưu" }}</button>
      </form>
    </template>
    <EkycLauncher v-else />
    <section v-if="ekycOn && a && a.id_number" class="nova-card id-data">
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
</template>
<style scoped>
.id-required { margin: 0; padding: 12px 16px; border-left: 4px solid #d97706; font-size: .92rem; }
.id-data { display: grid; gap: 10px; }
.id-data h2 { margin: 0; font-size: 1rem; font-weight: 600; }
.id-data dl { display: grid; grid-template-columns: 130px minmax(0, 1fr); gap: 8px 12px; margin: 0; font-size: .92rem; }
.id-data dt { color: var(--hub-muted, var(--color-body-subtle)); }
.id-data dd { margin: 0; font-weight: 500; }
.id-link { margin-left: 8px; font-size: .8rem; color: var(--hub-accent, var(--color-brand)); }
.id-save { align-self: flex-start; width: auto; }
.id-muted { margin: 0; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
</style>