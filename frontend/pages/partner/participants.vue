<script setup lang="ts">
import { h } from "vue"
import type { ColumnDef } from "@tanstack/vue-table"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Check, CheckCheck, Clock, Plus, Search, UserCheck, UserX, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatStamp } from "~/lib/format/date"
import { toast } from "~/stores/toast"
import "~/assets/payments.css"

// Advertiser → Publisher tham gia (owner, 2026-10-23: the campaign page is no place for the list, "sẽ có 1 modules
// quản lý riêng"): every member's place in every campaign — waiting ones first, approve / refuse in one click,
// change any status, add someone to a campaign. Changes go through PUT /campaigns/{id}/memberships.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Row = { id: string; campaign_id: string; publisher_id: string; status: string; name: string; email: string; code: string; created_at: string; updated_at: string }
const route = useRoute()
const client = useQueryClient()
const names = useNetworkNames()
const key = ["/api/v1/campaign-memberships"]
const list = useQuery({ queryKey: key, queryFn: () => api<{ data: Row[] }>("/api/v1/campaign-memberships") })
const rows = computed(() => list.data.value?.data ?? [])

const q = ref("")
const campaign = ref(String(route.query.campaign || ""))
const tab = ref<"pending" | "approved" | "other" | "all">("pending")
const count = (t: string) => rows.value.filter((r) => (!campaign.value || r.campaign_id === campaign.value) && inTab(r, t)).length
const inTab = (r: Row, t: string) => t === "all" || (t === "other" ? !["pending", "approved"].includes(r.status) : r.status === t)
const shown = computed(() => {
  const needle = q.value.trim().toLowerCase()
  return rows.value.filter((r) => (!campaign.value || r.campaign_id === campaign.value) && inTab(r, tab.value)
    && (!needle || `${r.name} ${r.code} ${r.email} ${names.campaign(r.campaign_id)}`.toLowerCase().includes(needle)))
})
watch(() => list.data.value, (d) => { if (d && tab.value === "pending" && !count("pending")) tab.value = "approved" }, { once: true })
const campaignOptions = computed(() => [{ value: "", label: "Mọi chiến dịch" }, ...(names.campaigns.data.value?.data ?? []).map((c) => ({ value: String(c.id), label: String(c.name) })).sort((a, b) => a.label.localeCompare(b.label, "vi"))])
const stats = computed(() => [
  { label: "Chờ duyệt", value: String(count("pending")), hint: "Thành viên xin tham gia, chưa duyệt", icon: Clock, tone: "orange" as const, main: count("pending") > 0 },
  { label: "Đã tham gia", value: String(count("approved")), hint: "Được tạo link và lên đơn", icon: UserCheck, tone: "green" as const },
  { label: "Từ chối / tạm khóa", value: String(count("other")), hint: "Không tạo link được", icon: UserX, tone: "red" as const },
])

const busy = ref(false)
async function setStatus(r: { campaign_id: string; publisher_id: string }, status: string, label: string) {
  busy.value = true
  try {
    await api(`/api/v1/campaigns/${r.campaign_id}/memberships`, { method: "PUT", body: { publisher_id: r.publisher_id, status } })
    await client.invalidateQueries({ queryKey: key })
    toast({ tone: "success", title: label })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
const pendingShown = computed(() => shown.value.filter((r) => r.status === "pending"))
async function approveAll() {
  const list = pendingShown.value
  if (!list.length || !(await askConfirm({ kind: "create", title: `Duyệt ${list.length} người đang chờ?`, ok: "Duyệt tất cả" }))) return
  busy.value = true
  try {
    for (const r of list) await api(`/api/v1/campaigns/${r.campaign_id}/memberships`, { method: "PUT", body: { publisher_id: r.publisher_id, status: "approved" } })
    toast({ tone: "success", title: `Đã duyệt ${list.length} người` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không duyệt được hết") })
  } finally {
    busy.value = false
    await client.invalidateQueries({ queryKey: key })
  }
}

const { can } = useAccess()
const statusTone: Record<string, string> = { pending: "#d97706", approved: "#0f9d76", rejected: "#e5484d", disabled: "#6b7280", invited: "#2563eb" }
const statusWords: Record<string, string> = { pending: "Chờ duyệt", approved: "Đã tham gia", rejected: "Từ chối", disabled: "Tạm khóa", invited: "Đã mời" }
const statusText = (v: string) => statusWords[v] ?? v
const statusChoices = Object.entries(statusWords).map(([value, label]) => ({ value, label }))
const columns = computed(() => [
  { id: "who", header: "Thành viên", accessorFn: (r: Row) => `${r.name} ${r.code}`, cell: (i: { row: { original: Row } }) => h("span", { class: "pay-who" }, [
    can("publishers.read") ? h(resolveComponent("NuxtLink"), { to: `/user_manager/members/${i.row.original.publisher_id}`, class: "od-open" }, () => i.row.original.name) : h("b", i.row.original.name),
    h("small", i.row.original.code || i.row.original.email),
  ]) },
  { id: "campaign", header: "Chiến dịch", accessorFn: (r: Row) => names.campaign(r.campaign_id) },
  { accessorKey: "status", header: "Trạng thái", cell: (i: { row: { original: Row } }) => h("span", { class: "pt-st", style: { "--tone": statusTone[i.row.original.status] ?? "#6b7280" } }, statusText(i.row.original.status)) },
  { accessorKey: "created_at", header: "Xin tham gia", cell: (i: { getValue: () => unknown }) => formatStamp(i.getValue()) },
  { accessorKey: "updated_at", header: "Cập nhật", cell: (i: { getValue: () => unknown }) => formatStamp(i.getValue()) },
  { id: "act", header: "", cell: (i: { row: { original: Row } }) => {
    const r = i.row.original
    const btns = []
    if (r.status !== "approved") btns.push(h("button", { type: "button", class: "pt-btn pt-btn--ok", disabled: busy.value, onClick: () => setStatus(r, "approved", `Đã duyệt ${r.name}`) }, [h(Check, { size: 14 }), "Duyệt"]))
    if (r.status === "pending") btns.push(h("button", { type: "button", class: "pt-btn", disabled: busy.value, onClick: () => setStatus(r, "rejected", `Đã từ chối ${r.name}`) }, [h(X, { size: 14 }), "Từ chối"]))
    if (r.status === "approved") btns.push(h("button", { type: "button", class: "pt-btn", disabled: busy.value, onClick: async () => { if (await askConfirm({ kind: "lock", title: `Tạm khóa ${r.name} ở ${names.campaign(r.campaign_id)}?`, body: "Người này không tạo link mới được cho chiến dịch này.", ok: "Tạm khóa" })) setStatus(r, "disabled", `Đã tạm khóa ${r.name}`) } }, "Tạm khóa"))
    return h("span", { class: "pt-acts" }, btns)
  } },
])

// Thêm người vào một chiến dịch.
const addOpen = ref(false)
const addCampaign = ref("")
const addPublisher = ref("")
const addStatus = ref("approved")
const publisherOptions = computed(() => ((names.publishers.data.value?.data ?? []) as unknown as { id: string; name: string; rd_code?: string }[]).map((p) => ({ value: String(p.id), label: `${p.name}${p.rd_code ? ` · ${p.rd_code}` : ""}` })).sort((a, b) => a.label.localeCompare(b.label, "vi")))
async function add() {
  if (!addCampaign.value || !addPublisher.value) return
  await setStatus({ campaign_id: addCampaign.value, publisher_id: addPublisher.value }, addStatus.value, "Đã lưu")
  addOpen.value = false
  addPublisher.value = ""
}
watch(addOpen, (v) => { if (v) addCampaign.value = campaign.value })
</script>
<template>
  <div class="grid gap-4">
    <div class="flex flex-wrap items-end justify-between gap-3">
      <PageHeader eyebrow="Advertiser" title="Publisher tham gia" description="Ai đang tham gia chiến dịch nào. Người xin tham gia hiện ở tab Chờ duyệt: bấm Duyệt hoặc Từ chối. Chỉ người Đã tham gia mới tạo link được." />
      <Button type="button" @click="addOpen = true"><Plus :size="15" /> Thêm Publisher</Button>
    </div>
    <FinStats :items="stats" />
    <div class="fin-bar">
      <div class="fin-chips">
        <button type="button" :aria-pressed="tab === 'pending'" @click="tab = 'pending'">Chờ duyệt <small>{{ count("pending") }}</small></button>
        <button type="button" :aria-pressed="tab === 'approved'" @click="tab = 'approved'">Đã tham gia <small>{{ count("approved") }}</small></button>
        <button type="button" :aria-pressed="tab === 'other'" @click="tab = 'other'">Từ chối / tạm khóa <small>{{ count("other") }}</small></button>
        <button type="button" :aria-pressed="tab === 'all'" @click="tab = 'all'">Tất cả <small>{{ count("all") }}</small></button>
      </div>
      <div class="fin-filter fin-filter--period"><Combobox v-model="campaign" :options="campaignOptions" placeholder="Mọi chiến dịch" /></div>
      <label class="fin-search"><Search :size="15" /><input v-model="q" placeholder="Tìm tên, mã NV, email" /></label>
      <button v-if="tab === 'pending' && pendingShown.length > 1" type="button" class="btn btn--primary" :disabled="busy" @click="approveAll"><CheckCheck :size="15" /> Duyệt tất cả {{ pendingShown.length }}</button>
    </div>
    <DataTable export-name="Publisher tham gia" :rows="shown as unknown as Record<string, unknown>[]" :columns="columns as unknown as ColumnDef<Record<string, unknown>, unknown>[]" :loading="list.isPending.value" :empty-title="tab === 'pending' ? 'Không có ai chờ duyệt' : 'Không có ai'" empty-body="Thử chọn tab hoặc chiến dịch khác." />

    <FormDialog v-model:open="addOpen" title="Thêm Publisher vào chiến dịch" description="Người được thêm ở trạng thái Đã tham gia thì tạo link được ngay.">
      <div class="grid gap-3">
        <Field label="Chiến dịch"><Combobox v-model="addCampaign" :options="campaignOptions.filter((o) => o.value)" placeholder="Chọn chiến dịch" /></Field>
        <Field label="Publisher"><Combobox v-model="addPublisher" :options="publisherOptions" placeholder="Tìm tên hoặc mã" /></Field>
        <Field label="Trạng thái"><Select v-model="addStatus" :options="statusChoices" placeholder="" /></Field>
        <div class="flex justify-end gap-2"><Button type="button" variant="outline" @click="addOpen = false">Hủy</Button><Button type="button" :disabled="busy || !addCampaign || !addPublisher" @click="add">Lưu</Button></div>
      </div>
    </FormDialog>
  </div>
</template>
<style scoped>
:deep(.pt-st) { display: inline-flex; align-items: center; height: 24px; padding: 0 10px; border-radius: 8px; background: color-mix(in srgb, var(--tone) 12%, transparent); color: var(--tone); font-size: 12px; font-weight: 700; }
:deep(.pt-acts) { display: inline-flex; gap: 6px; justify-content: flex-end; width: 100%; }
:deep(.pt-btn) { display: inline-flex; align-items: center; gap: 4px; height: 30px; padding: 0 10px; border-radius: 8px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: 12.5px; font-weight: 700; cursor: pointer; }
:deep(.pt-btn--ok) { border-color: transparent; background: #0f9d76; color: #fff; }
:deep(.pt-btn:disabled) { opacity: .5; cursor: default; }
:deep(.od-open) { color: var(--hub-accent, #6d4aff); font-weight: 700; text-decoration: none; }
</style>
