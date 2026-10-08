<script setup lang="ts">
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { useAccount } from "~/composables/useAccount"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { form, pending, load, save } = useAccount()
const busy = ref(false)
onMounted(() => { load().catch((err) => toast({ tone: "error", title: errorMessage(err, "Không tải được") })) })
async function submit() {
  busy.value = true
  try {
    await save()
    toast({ tone: "success", title: form.contract_signed ? "Đã ghi nhận xác nhận" : "Đã lưu ghi chú" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Tài khoản" title="Hợp đồng điện tử" description="Xác nhận thông tin định danh để lập hợp đồng. Chưa nối nhà cung cấp ký số." />
    <AccountNav />
    <LoadingState v-if="pending" />
    <form v-else class="nova-card nova-form" @submit.prevent="submit">
      <p class="nova-pagehead__desc">{{ form.display_name }} · {{ form.id_number || "chưa có CCCD" }} · {{ form.address || "chưa có địa chỉ" }}</p>
      <label class="flex items-center gap-2">
        <input v-model="form.contract_signed" type="checkbox" />
        Tôi xác nhận thông tin định danh là đúng để lập hợp đồng
      </label>
      <Field label="Ghi chú"><Input v-model="form.contract_note" /></Field>
      <button class="btn btn--primary settings-save" type="submit" :disabled="busy">Lưu</button>
    </form>
  </div>
</template>
<style scoped>
.settings-save { align-self: flex-start; width: auto; }
</style>
