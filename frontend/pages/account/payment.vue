<script setup lang="ts">
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useAccount } from "~/composables/useAccount"

// Bank account and personal tax code — the step right after eKYC, and editable here later.
// Since 1 July 2025 a person's tax code is their 12-digit CCCD number, so it is filled in from the card.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { form, pending, load, save } = useAccount()
const tenant = useTenantStore()
const route = useRoute()
const required = computed(() => route.query.required === "1")
const busy = ref(false)
onMounted(async () => {
  try {
    await load()
    if (!form.tax_code && /^\d{12}$/.test(form.id_number)) form.tax_code = form.id_number
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tải được") })
  }
})
const bankOK = computed(() => Boolean(form.bank_name && /^\d{6,20}$/.test(form.bank_account_number.trim()) && form.bank_account_name.trim()))
const taxOK = computed(() => /^(\d{10}|\d{12}|\d{13})$/.test(form.tax_code.trim()))
async function submit() {
  if (required.value && !(bankOK.value && taxOK.value)) {
    toast({ tone: "error", title: "Hãy điền đủ ngân hàng, số tài khoản, chủ tài khoản và mã số thuế" })
    return
  }
  busy.value = true
  try {
    await save()
    toast({ tone: "success", title: "Đã lưu thông tin thanh toán" })
    if (required.value) {
      await tenant.load(true)
      await navigateTo("/dashboard")
    }
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Tài khoản" title="Thông tin thanh toán" description="Tài khoản nhận hoa hồng và mã số thuế cá nhân." />
    <p v-if="required" class="nova-card pay-required"><b>Bước 2/2:</b> định danh xong rồi, giờ bổ sung tài khoản ngân hàng nhận hoa hồng và mã số thuế cá nhân.</p>
    <AccountNav v-else />
    <LoadingState v-if="pending" />
    <form v-else class="nova-card nova-form" @submit.prevent="submit">
      <Field label="Ngân hàng"><BankSelect v-model="form.bank_name" /></Field>
      <Field label="Số tài khoản"><Input v-model="form.bank_account_number" inputmode="numeric" maxlength="20" /></Field>
      <Field label="Chủ tài khoản"><Input v-model="form.bank_account_name" placeholder="VIẾT HOA KHÔNG DẤU" @blur="form.bank_account_name = form.bank_account_name.toUpperCase()" /></Field>
      <Field label="Mã số thuế cá nhân"><Input v-model="form.tax_code" inputmode="numeric" maxlength="13" /></Field>
      <p class="pay-note">Từ 01/07/2025, mã số thuế cá nhân là số CCCD 12 số; hệ thống đã điền sẵn từ thẻ của bạn. Nếu bạn có mã số thuế 10 số cũ, có thể nhập mã đó.</p>
      <button class="btn btn--primary settings-save" type="submit" :disabled="busy">{{ required ? "Lưu và vào hệ thống" : "Lưu" }}</button>
    </form>
  </div>
</template>
<style scoped>
.settings-save { align-self: flex-start; width: auto; }
.pay-required { margin: 0; padding: 12px 16px; border-left: 4px solid #d97706; font-size: .92rem; }
.pay-note { margin: 0; font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle)); }
</style>
