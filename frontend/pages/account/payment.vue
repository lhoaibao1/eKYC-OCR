<script setup lang="ts">
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useAccount } from "~/composables/useAccount"

// Bank account and personal tax code — the step right after eKYC, and editable here later.
// Since 1 July 2025 a person's tax code is their 12-digit CCCD number, so it is filled in from the card.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { form, pending, load, save, consentBank } = useAccount()
// Bank details are sensitive data (Nghị định 356, owner 2026-11-15): new or changed ones need the unticked box below.
const saved = reactive({ bank: "", number: "", name: "" })
const bankChanged = computed(() => Boolean(form.bank_account_number.trim()) && (form.bank_name !== saved.bank || form.bank_account_number.trim() !== saved.number || form.bank_account_name.trim() !== saved.name))
const askConsent = computed(() => Boolean(form.consent_bank_needed) && bankChanged.value)
const tenant = useTenantStore()
const route = useRoute()
const required = computed(() => route.query.required === "1")
const busy = ref(false)
const phone = usePhone() // concept M3 (2026-10-11)
onMounted(async () => {
  try {
    await load()
    Object.assign(saved, { bank: form.bank_name, number: form.bank_account_number, name: form.bank_account_name })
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
  if (askConsent.value && !consentBank.value) {
    toast({ tone: "error", title: "Hãy đánh dấu đồng ý xử lý thông tin tài khoản ngân hàng" })
    return
  }
  busy.value = true
  try {
    await save()
    Object.assign(saved, { bank: form.bank_name, number: form.bank_account_number, name: form.bank_account_name })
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
  <div :class="phone ? 'mx-page mx-page--bar' : 'grid gap-4'">
    <MxHero v-if="phone" title="Tài khoản ngân hàng" sub="Nhận hoa hồng và mã số thuế" fallback="/account" />
    <PageHeader v-else eyebrow="Tài khoản" title="Thông tin thanh toán" description="Tài khoản nhận hoa hồng và mã số thuế cá nhân." />
    <div :class="phone ? 'mx-body' : 'contents'">
    <p v-if="required" :class="phone ? 'mx-alert' : 'nova-card pay-required'"><b>Bước 2/2:</b> định danh xong rồi, giờ bổ sung tài khoản ngân hàng nhận hoa hồng và mã số thuế cá nhân.</p>
    <AccountNav v-else-if="!phone" />
    <LoadingState v-if="pending" />
    <form v-else :class="phone ? 'mx-card mx-form' : 'nova-card nova-form'" @submit.prevent="submit">
      <Field label="Ngân hàng"><BankSelect v-model="form.bank_name" /></Field>
      <Field label="Số tài khoản"><Input v-model="form.bank_account_number" inputmode="numeric" maxlength="20" /></Field>
      <Field label="Chủ tài khoản"><Input v-model="form.bank_account_name" placeholder="VIẾT HOA KHÔNG DẤU" @blur="form.bank_account_name = form.bank_account_name.toUpperCase()" /></Field>
      <Field label="Mã số thuế cá nhân"><Input v-model="form.tax_code" inputmode="numeric" maxlength="13" /></Field>
      <label v-if="askConsent" class="pay-consent">
        <input v-model="consentBank" type="checkbox" />
        <span>Tôi đồng ý để công ty xử lý <b>thông tin tài khoản ngân hàng</b> (tên ngân hàng, số tài khoản, chủ tài khoản) — là <b>dữ liệu cá nhân nhạy cảm</b> — để chi trả hoa hồng và khấu trừ, kê khai thuế, theo <NuxtLink to="/privacy" target="_blank">Chính sách bảo vệ dữ liệu cá nhân</NuxtLink>.</span>
      </label>
      <p class="pay-note">Từ 01/07/2025, mã số thuế cá nhân là số CCCD 12 số; hệ thống đã điền sẵn từ thẻ của bạn. Nếu bạn có mã số thuế 10 số cũ, có thể nhập mã đó.</p>
      <div v-if="phone" class="mx-actionbar"><button class="mx-btn" type="submit" :disabled="busy">{{ required ? "Lưu và vào hệ thống" : "Lưu thay đổi" }}</button></div>
      <button v-else class="btn btn--primary settings-save" type="submit" :disabled="busy">{{ required ? "Lưu và vào hệ thống" : "Lưu" }}</button>
    </form>
    <p v-if="phone && !pending" class="mx-alert">Đổi tài khoản nhận tiền khi đang có yêu cầu rút chờ chuyển: yêu cầu đó vẫn chuyển về tài khoản cũ.</p>
    </div>
  </div>
</template>
<style scoped>
.pay-consent { display: flex; gap: 10px; align-items: flex-start; padding: 12px; border: 1px solid var(--border, rgba(127, 140, 170, .35)); border-radius: 12px; font-size: 13px; line-height: 1.55; cursor: pointer; }
.pay-consent input { flex: none; width: 18px; height: 18px; margin-top: 2px; }
.pay-consent a { text-decoration: underline; }
.contents { display: contents; }
.settings-save { align-self: flex-start; width: auto; }
.pay-required { margin: 0; padding: 12px 16px; border-left: 4px solid #d97706; font-size: .92rem; }
.pay-note { margin: 0; font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle)); }
</style>
