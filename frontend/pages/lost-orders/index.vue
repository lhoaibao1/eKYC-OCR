<script setup lang="ts">
import { h } from "vue"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Plus } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { can } = useAccess()
const client = useQueryClient()
// Steps: 3RD tiếp nhận → ADV xác nhận → Ghi nhận thành công, or Từ chối. The advertiser's answer (ADV xác nhận /
// từ chối) needs "Xử lý báo mất đơn" — the role Advertiser, on its own campaigns; recording needs the admin.
const admin = computed(() => can("settings.manage"))
const answer = computed(() => admin.value || can("lost_orders.manage"))
async function advance(row: Record<string, unknown>, status: string, label: string) {
  const note = window.prompt(`${label} phiếu ${row.code}? Ghi chú (không bắt buộc):`, "")
  if (note === null) return
  try {
    await api(`/api/v1/lost-orders/${row.id}`, { method: "PUT", body: { status, note } })
    await client.invalidateQueries({ queryKey: ["/api/v1/lost-orders"] })
    toast({ tone: "success", title: `Đã ${label.toLowerCase()} phiếu ${row.code}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không cập nhật được phiếu") })
  }
}
function actions(row: Record<string, unknown>) {
  const out: [string, string][] = []
  if (row.status === "received" && answer.value) out.push(["adv_confirmed", "Xác nhận"], ["rejected", "Từ chối"])
  if (row.status === "adv_confirmed" && admin.value) out.push(["recorded", "Ghi nhận"], ["rejected", "Từ chối"])
  return h("span", { class: "lost-acts" }, out.map(([s, l]) => h("button", { type: "button", class: s === "rejected" ? "lost-no" : "lost-ok", onClick: () => advance(row, s, l) }, l)))
}
const columns = computed(() => [
  { accessorKey: "code", header: "Mã phiếu" },
  { accessorKey: "order_code", header: "Mã đơn" },
  { accessorKey: "campaign_name", header: "Chiến dịch" },
  { accessorKey: "customer_phone", header: "SĐT" },
  { accessorKey: "occurred_at", header: "Ngày phát sinh", cell: (info: { getValue: () => unknown }) => String(info.getValue() || "").split("-").reverse().join("/") || "—" },
  { accessorKey: "sale_amount", header: "Số tiền", cell: (info: { getValue: () => unknown }) => (Number(info.getValue()) ? formatMinor(Number(info.getValue())) : "—") },
  { accessorKey: "status_label", header: "Trạng thái" },
  ...(answer.value ? [{ id: "actions", header: "", enableSorting: false, cell: (info: { row: { original: Record<string, unknown> } }) => actions(info.row.original) }] : []),
])
// Tạo phiếu (owner, 2026-10-08: "Báo mất đơn mà k cho tạo?"): anyone who sees the report files a ticket for an
// order the partner did not record; it starts at "3RD tiếp nhận" and the admins / advertiser take it from there.
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/campaigns") })
const campaignOptions = computed(() => (campaigns.data.value?.data ?? []).map((c) => ({ value: c.name, label: c.name })))
const blank = () => ({ campaign_name: "", order_code: "", customer_phone: "", occurred_at: "", sale_amount: null as number | null, description: "" })
const form = reactive(blank())
const createOpen = ref(false)
const saving = ref(false)
const formError = ref("")
function startCreate() {
  Object.assign(form, blank())
  formError.value = ""
  createOpen.value = true
}
async function submit() {
  formError.value = ""
  if (!form.campaign_name) return (formError.value = "Chọn chiến dịch")
  if (!form.order_code.trim()) return (formError.value = "Nhập mã đơn")
  saving.value = true
  try {
    const res = await api<{ data: { code: string } }>("/api/v1/lost-orders", { method: "POST", body: { ...form, sale_amount: form.sale_amount ?? 0 } })
    await client.invalidateQueries({ queryKey: ["/api/v1/lost-orders"] })
    toast({ tone: "success", title: `Đã gửi phiếu ${res.data.code}` })
    createOpen.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không gửi được phiếu")
  } finally {
    saving.value = false
  }
}
const statuses = [
  { label: "3RD tiếp nhận", value: "received" },
  { label: "ADV xác nhận", value: "adv_confirmed" },
  { label: "Ghi nhận thành công", value: "recorded" },
  { label: "Đã từ chối", value: "rejected" },
]
</script>
<template>
  <div>
  <RecordPage title="Báo mất đơn" module="leads" path="/api/v1/lost-orders" :columns="columns" search :status-options="statuses" date-field="created_at" description="Báo đơn khách đã làm nhưng đối tác chưa ghi nhận. Phiếu đi qua: 3RD tiếp nhận → ADV xác nhận → Ghi nhận thành công.">
    <template #actions>
      <Button v-if="can('leads.read')" type="button" @click="startCreate"><Plus :size="15" /> Tạo phiếu</Button>
    </template>
  </RecordPage>
  <FormDialog v-if="createOpen" :open="createOpen" title="Báo mất đơn" description="Điền thông tin đơn bị thiếu. Phiếu được gửi tới bộ phận xử lý và Advertiser." @update:open="(v) => (createOpen = v)">
    <form class="lost-form" @submit.prevent="submit">
      <Field label="Chiến dịch *"><Select v-model="form.campaign_name" :options="campaignOptions" searchable placeholder="Chọn chiến dịch" /></Field>
      <Field label="Mã đơn / mã hồ sơ *"><Input v-model="form.order_code" placeholder="Mã đơn bên đối tác" /></Field>
      <Field label="SĐT khách hàng"><Input v-model="form.customer_phone" inputmode="tel" placeholder="09xxxxxxxx" /></Field>
      <Field label="Ngày phát sinh"><Input v-model="form.occurred_at" type="date" /></Field>
      <Field label="Giá trị đơn"><RateInput v-model="form.sale_amount" kind="fixed" placeholder="Không bắt buộc" /></Field>
      <Field label="Mô tả" class="lost-wide"><Textarea v-model="form.description" rows="3" placeholder="Khách làm lúc nào, qua link nào, đối tác báo gì…" /></Field>
      <p v-if="formError" class="lost-err lost-wide">{{ formError }}</p>
      <div class="lost-foot lost-wide">
        <Button type="button" variant="outline" :disabled="saving" @click="createOpen = false">Hủy</Button>
        <Button type="submit" :disabled="saving">Gửi phiếu</Button>
      </div>
    </form>
  </FormDialog>
  </div>
</template>
<style scoped>
:deep(.lost-acts) { display: inline-flex; gap: 6px; }
:deep(.lost-acts button) { padding: 3px 10px; border-radius: 999px; border: 1px solid currentColor; background: transparent; font: inherit; font-size: .8rem; cursor: pointer; }
:deep(.lost-ok) { color: #15803d; }
:deep(.lost-no) { color: #dc2626; }
.lost-form { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.lost-wide { grid-column: 1 / -1; }
.lost-err { margin: 0; color: #dc2626; font-size: .88rem; }
.lost-foot { display: flex; justify-content: flex-end; gap: 8px; }
@media (max-width: 600px) { .lost-form { grid-template-columns: 1fr; } }
</style>
