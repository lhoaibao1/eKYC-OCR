<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Phone } from "lucide-vue-next"
import { formatMinor } from "~/lib/format/money"
import { formatStamp } from "~/lib/format/date"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Xử lý lead (owner, 2026-10-03): someone with the permission "Xử lý lead" — or the person the admin assigned the
// lead to (2026-10-09, internal leads; 2026-10-10: only they and the admin see it) — sets a lead's status from the unit's list (Cài đặt → Trạng thái đơn), with
// a note. The admin also picks who handles it (Phân công); that person then sees the phone and ID number in full.
const open = defineModel<boolean>("open", { default: false })
const props = defineProps<{ lead: Record<string, unknown> | null }>()
const orderStatuses = useOrderStatuses()
const client = useQueryClient()
const status = ref("")
const note = ref("")
const assignee = ref("")
// The order's commission level (Lotte DS NTB / Hiện hữu…): the member is paid at their price for that level.
const level = ref("")
const levelOptions = computed(() => (Array.isArray(props.lead?.levels) ? (props.lead.levels as string[]).map((l) => ({ value: l, label: l })) : []))
const saving = ref(false)
const canAssign = computed(() => props.lead?.can_assign === true)
const canProcess = computed(() => props.lead?.can_process !== false)
// Only people who may process leads can be picked (GET /leads/assignees).
type Assignee = { id: string; name: string }
const members = useQuery({ queryKey: ["/api/v1/leads/assignees"], queryFn: () => api<{ data: Assignee[] }>("/api/v1/leads/assignees"), enabled: canAssign })
const memberOptions = computed(() => [{ value: "", label: "Chưa phân công" }, ...(members.data.value?.data ?? []).map((m) => ({ value: m.id, label: m.name || m.id }))])
watch(open, (v) => {
  if (!v) return
  status.value = String(props.lead?.biz_status ?? "")
  note.value = ""
  assignee.value = String(props.lead?.assignee ?? "")
  level.value = String(props.lead?.level ?? "")
})
// The lead itself, above the controls (owner, 2026-10-10: on a phone the sheet showed no customer at all). Phone and
// ID number come masked from the server unless this person is the admin or the assignee; a full number can be called.
const names = useNetworkNames()
const dob = (v: unknown) => (typeof v === "string" && /^\d{4}-\d{2}-\d{2}$/.test(v) ? v.split("-").reverse().join("/") : String(v ?? ""))
const facts = computed(() => {
  const l = props.lead
  if (!l) return []
  const rows: [string, string][] = [
    ["Khách hàng", String(l.customer_name ?? "")],
    ["Số điện thoại", String(l.customer_phone ?? "")],
    ["Ngày sinh", dob(l.dob)],
    ["CCCD", String(l.id_number ?? "")],
    ["Ngày cấp", dob(l.id_issue_date)],
    ["Nơi cấp", String(l.id_issue_place ?? "")],
    ["Loại khách hàng", String(l.customer_type_label ?? "").replace("Khách hàng ", "")],
    ["Tỉnh / thành", String(l.province ?? "")],
    ["Số tiền vay", l.loan_amount ? formatMinor(l.loan_amount) : ""],
    ["Thời hạn vay", l.loan_term ? `${l.loan_term} tháng` : ""],
    ["Mức hoa hồng", String(l.level ?? "")],
    ["Chiến dịch", String(names.campaign(l.campaign_id) ?? "")],
    ["Thành viên", String(l.member_name ?? "")],
    ["Phân công", String(l.assignee_name ?? "")],
    ["Trạng thái", orderStatuses.label(l.biz_status) || String(l.status ?? "")],
    ["Thời gian", l.created_at ? formatStamp(l.created_at) : ""],
    ["Ghi chú gần nhất", String(l.handled_note ?? "")],
  ]
  return rows.filter(([, v]) => v && v !== "undefined")
})
const callable = computed(() => /^0\d{9}$/.test(String(props.lead?.customer_phone ?? "")))
const statusChanged = computed(() => Boolean(note.value) || status.value !== String(props.lead?.biz_status ?? ""))
const levelChanged = computed(() => canProcess.value && levelOptions.value.length > 0 && level.value !== String(props.lead?.level ?? ""))
const assigneeChanged = computed(() => canAssign.value && assignee.value !== String(props.lead?.assignee ?? ""))
async function save() {
  if (!props.lead) return
  if (canProcess.value && statusChanged.value && !status.value && !levelChanged.value && !assigneeChanged.value) return toast({ tone: "error", title: "Chọn trạng thái" })
  saving.value = true
  try {
    if (levelChanged.value) await api(`/api/v1/orders/${props.lead.id}/level`, { method: "PUT", body: { level: level.value } })
    if (assigneeChanged.value) await api(`/api/v1/leads/${props.lead.id}/assign`, { method: "PUT", body: { member_id: assignee.value } })
    if (canProcess.value && statusChanged.value && status.value) await api(`/api/v1/leads/${props.lead.id}/status`, { method: "PUT", body: { status: status.value, note: note.value } })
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
  <FormDialog v-model:open="open" title="Xử lý lead" :description="String(lead?.lead_code || lead?.partner_order_id || lead?.external_order_id || '')" :dirty="statusChanged || assigneeChanged || levelChanged">
    <form class="lpd" @submit.prevent="save">
      <dl v-if="facts.length" class="lpd__facts">
        <div v-for="[k, v] in facts" :key="k"><dt>{{ k }}</dt><dd>{{ v }}</dd></div>
      </dl>
      <a v-if="callable" :href="`tel:${lead?.customer_phone}`" class="lpd__call"><Phone :size="17" /> Gọi {{ lead?.customer_phone }}</a>
      <Field v-if="canAssign" label="Phân công cho"><Select v-model="assignee" :options="memberOptions" placeholder="Chọn người xử lý" /></Field>
      <template v-if="canProcess">
        <Field v-if="levelOptions.length" label="Mức hoa hồng"><Select v-model="level" :options="levelOptions" placeholder="Chọn mức" /></Field>
        <Field label="Trạng thái"><Select v-model="status" :options="orderStatuses.options.value" placeholder="Chọn trạng thái" /></Field>
        <Field label="Ghi chú (không bắt buộc)"><Textarea v-model="note" rows="3" maxlength="500" placeholder="VD: khách hẹn gọi lại, sai số điện thoại…" /></Field>
        <p class="lpd__hint">Duyệt thì thành viên được ghi hoa hồng theo cấu hình chiến dịch; đơn đã duyệt hoặc đã trả không đổi ngược được.</p>
      </template>
      <div v-if="canProcess || canAssign" class="lpd__foot"><Button type="submit" :disabled="saving || !(statusChanged || assigneeChanged || levelChanged)">Lưu</Button></div>
    </form>
  </FormDialog>
</template>
<style scoped>
.lpd { display: grid; gap: 12px; }
.lpd__hint { margin: 0; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.lpd__foot { display: flex; justify-content: flex-end; }
.lpd__facts { margin: 0; padding: 4px 14px; border-radius: 14px; background: color-mix(in srgb, var(--hub-muted, #6b6880) 7%, transparent); }
.lpd__facts div { display: flex; justify-content: space-between; gap: 12px; padding: 9px 0; border-top: 1px solid var(--hub-line, #ebe8f3); }
.lpd__facts div:first-child { border-top: 0; }
.lpd__facts dt { font-size: .82rem; color: var(--hub-muted, #6b6880); flex-shrink: 0; }
.lpd__facts dd { margin: 0; font-size: .9rem; font-weight: 600; text-align: right; word-break: break-word; }
.lpd__call { display: inline-flex; align-items: center; justify-content: center; gap: 8px; height: 46px; border-radius: 12px; background: #e2f7ef; color: #00a870; font-weight: 800; text-decoration: none; }
</style>
