<script setup lang="ts">
import { useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Xử lý lead (owner, 2026-10-03): someone with the permission "Xử lý lead" — e.g. a user with the role Advertiser,
// on their own projects — sets a lead's status from the unit's list (Cài đặt → Trạng thái đơn), with a note.
const open = defineModel<boolean>("open", { default: false })
const props = defineProps<{ lead: Record<string, unknown> | null }>()
const orderStatuses = useOrderStatuses()
const client = useQueryClient()
const status = ref("")
const note = ref("")
const saving = ref(false)
watch(open, (v) => {
  if (!v) return
  status.value = String(props.lead?.biz_status ?? "")
  note.value = ""
})
async function save() {
  if (!props.lead || !status.value) return toast({ tone: "error", title: "Chọn trạng thái" })
  saving.value = true
  try {
    await api(`/api/v1/leads/${props.lead.id}/status`, { method: "PUT", body: { status: status.value, note: note.value } })
    for (const k of ["/api/v1/leads", "/api/v1/conversions", "/api/v1/reports"]) await client.invalidateQueries({ queryKey: [k] })
    toast({ tone: "success", title: "Đã cập nhật lead" })
    open.value = false
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không cập nhật được lead") })
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <FormDialog v-model:open="open" title="Xử lý lead" :description="String(lead?.partner_order_id || lead?.external_order_id || '')" :dirty="Boolean(note) || status !== String(lead?.biz_status ?? '')">
    <form class="lpd" @submit.prevent="save">
      <Field label="Trạng thái"><Select v-model="status" :options="orderStatuses.options.value" placeholder="Chọn trạng thái" /></Field>
      <Field label="Ghi chú (không bắt buộc)"><Textarea v-model="note" rows="3" maxlength="500" placeholder="VD: khách hẹn gọi lại, sai số điện thoại…" /></Field>
      <p class="lpd__hint">Duyệt thì Publisher được ghi hoa hồng theo cấu hình chiến dịch; đơn đã duyệt hoặc đã trả không đổi ngược được.</p>
      <div class="lpd__foot"><Button type="submit" :disabled="saving || !status">{{ saving ? "Đang lưu…" : "Lưu" }}</Button></div>
    </form>
  </FormDialog>
</template>
<style scoped>
.lpd { display: grid; gap: 12px; }
.lpd__hint { margin: 0; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.lpd__foot { display: flex; justify-content: flex-end; }
</style>
