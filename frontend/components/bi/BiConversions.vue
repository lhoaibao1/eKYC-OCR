<script setup lang="ts">
import { vMoney } from "~/lib/biMoney"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { refDebounced } from "@vueuse/core"
import { Plus, Search, X } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import BiPager from "./BiPager.vue"
import BiCaseDetail from "./BiCaseDetail.vue"
import BiColumns from "./BiColumns.vue"
import { useMyColumns } from "~/composables/useMyColumns"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { day, full } from "~/lib/bi"
import { baseStatusLabels, useOrderStatuses } from "~/composables/useOrderStatuses"

// Tab Conversion (owner, 2026-10-31: "đầy đủ thông tin của lead/dữ liệu … có thêm case thủ công nha vì có nhiều đơn
// lost phải update thủ công lên"): every order in reach, any status, with the standard lead fields; a row opens the
// details pane with Lịch sử xử lý; an admin adds a lost order by hand (backend reconcile_conversions.go).
type Conv = { id: string; order: string; campaign_code: string; campaign_name: string; project_name: string; partner: string; sale_name: string; status: string; biz_status?: string; sale_amount: number; created_at: string; approved_at?: string; lead: Record<string, string>; params?: Record<string, string>; manual: boolean; manual_note?: string }
type Res = { items: Conv[]; total: number; fields: { key: string; label: string }[]; can_create: boolean }
const props = defineProps<{ campaigns: { code: string; name: string }[] }>()
const client = useQueryClient()
const statuses = useOrderStatuses()
const page = ref(1), size = ref(50), search = ref(""), status = ref(""), campaign = ref("")
const q = refDebounced(search, 300)
watch([q, status, campaign], () => { page.value = 1 })
const list = useQuery({
  queryKey: computed(() => ["/api/v1/tenant/reconcile/conversions", page.value, size.value, q.value, status.value, campaign.value]),
  queryFn: () => api<{ data: Res }>(`/api/v1/tenant/reconcile/conversions?${new URLSearchParams({ page: String(page.value), size: String(size.value), q: q.value, status: status.value, campaign: campaign.value })}`),
  placeholderData: (prev) => prev,
})
const res = computed(() => list.data.value?.data)
// Only the lead fields some row on this page has, so the table does not fill with empty columns.
const leadCols = computed(() => (res.value?.fields ?? []).filter((f) => res.value?.items.some((c) => c.lead[f.key])))
// Columns each person picks for themselves (owner, 2026-11-07: "làm tất cả các modules"). Lead fields are keyed
// `lead.<field>`; a field no row on this page has is `show: false` (keeps its saved place, not in the chooser).
const convCols = useMyColumns("ds.conversions", () => {
  const present = new Set(leadCols.value.map((f) => f.key))
  return [
    { key: "order", label: "Mã đơn", required: true },
    { key: "campaign", label: "Chiến dịch" },
    { key: "partner", label: "Đối tác" },
    { key: "sale", label: "Sale" },
    { key: "status", label: "Trạng thái" },
    { key: "sale_amount", label: "Giải ngân", cls: "n" },
    { key: "created_at", label: "Ngày tạo" },
    { key: "approved_at", label: "Ngày giải ngân" },
    ...(res.value?.fields ?? []).map((f) => ({ key: `lead.${f.key}`, label: f.label, show: present.has(f.key) })),
  ]
})
const STATUS_OPTS = [...["pending", "hold", "approved", "paid", "rejected", "cancelled"].map((v) => ({ value: v, label: v === "paid" ? "Đã giải ngân" : baseStatusLabels[v]?.split(" (")[0] ?? v }))]
const statusName = (c: Conv) => statuses.label(c.biz_status) || STATUS_OPTS.find((o) => o.value === c.status)?.label || c.status
const when = (iso?: string) => (iso ? day(iso) : "—")

const detailId = ref("")
const detail = computed(() => res.value?.items.find((c) => c.id === detailId.value) ?? null)
const detailFields = computed(() => {
  const c = detail.value
  if (!c) return []
  const base = [
    { label: "Chiến dịch", value: `${c.campaign_code} — ${c.campaign_name}` }, { label: "Dự án", value: c.project_name }, { label: "Đối tác", value: c.partner },
    { label: "Sale", value: c.sale_name }, { label: "Trạng thái", value: statusName(c) }, { label: "Giải ngân", value: full(c.sale_amount) },
    { label: "Ngày tạo", value: when(c.created_at) }, { label: "Ngày giải ngân", value: when(c.approved_at) },
  ]
  if (c.manual) base.push({ label: "Thủ công", value: c.manual_note || "Có" })
  const lead = (res.value?.fields ?? []).filter((f) => c.lead[f.key]).map((f) => ({ label: f.label, value: c.lead[f.key]! }))
  const shown = new Set((res.value?.fields ?? []).map((f) => f.key))
  const extra = Object.entries(c.params ?? {}).filter(([k]) => !shown.has(k) && !k.startsWith("manual")).map(([k, v]) => ({ label: k, value: v }))
  return [...base, ...lead, ...extra]
})

// Thêm case thủ công
const pubs = useQuery({ queryKey: ["/api/v1/tenant/reconcile/publishers"], queryFn: () => api<{ data: { id: string; name: string; code?: string }[] }>("/api/v1/tenant/reconcile/publishers"), enabled: computed(() => !!res.value?.can_create) })
const adding = ref(false), busy = ref(false)
const form = reactive({ campaign_code: "", order: "", publisher_id: "", sale_amount: "", advertiser_payout: "", approved_on: new Date().toISOString().slice(0, 10), note: "", lead: {} as Record<string, string> })
const money = (v: string) => Number(v.replace(/[^\d]/g, "") || 0)
async function addCase() {
  busy.value = true
  try {
    await api("/api/v1/tenant/reconcile/conversions", { method: "POST", body: { ...form, sale_amount: money(form.sale_amount), advertiser_payout: form.advertiser_payout.trim() ? money(form.advertiser_payout) : undefined } })
    toast({ tone: "success", title: `Đã thêm case ${form.order}` })
    Object.assign(form, { order: "", sale_amount: "", advertiser_payout: "", note: "", lead: {} })
    adding.value = false
    await Promise.all(["/api/v1/tenant/reconcile/conversions", "/api/v1/tenant/reconcile"].map((k) => client.invalidateQueries({ queryKey: [k] })))
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thêm được case") })
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="bi-page">
    <section class="v v-full">
      <header class="v-h">
        <h4>Conversion · {{ full(res?.total ?? 0) }}</h4>
        <div class="frm-inline">
          <label class="v-search"><Search :size="14" /><input v-model="search" placeholder="Tìm mã đơn, sale, khách hàng…" /></label>
          <BiSelect v-model="status" label="Trạng thái" clearable placeholder="Mọi trạng thái" :options="STATUS_OPTS" />
          <BiSelect v-model="campaign" label="Chiến dịch" clearable placeholder="Mọi chiến dịch" :options="props.campaigns.map((c) => ({ value: c.code, label: `${c.code} — ${c.name}` }))" />
          <BiColumns :cols="convCols" />
          <button v-if="res?.can_create" type="button" class="pay-btn" @click="adding = true"><Plus :size="14" /> Thêm case thủ công</button>
        </div>
      </header>
      <p v-if="list.isError.value" class="bi-notice is-error" role="alert">{{ (list.error.value as Error).message }}</p>
      <div class="v-scroll v-scroll--tall">
        <table class="v-table v-table--sticky">
          <thead><tr><th v-for="c in convCols.shown" :key="c.key" :class="c.cls">{{ c.label }}</th></tr></thead>
          <tbody>
            <tr v-for="c in res?.items ?? []" :key="c.id" class="row-click" :class="{ 'is-picked': detailId === c.id }" tabindex="0" @click="detailId = c.id" @keydown.enter="detailId = c.id">
              <template v-for="k in convCols.shown" :key="k.key">
                <td v-if="k.key === 'order'">{{ c.order || c.id.slice(0, 8) }} <span v-if="c.manual" class="cv-manual" title="Case thủ công">Thủ công</span></td>
                <td v-else-if="k.key === 'campaign'">{{ c.campaign_code }}</td>
                <td v-else-if="k.key === 'partner'">{{ c.partner }}</td>
                <td v-else-if="k.key === 'sale'">{{ c.sale_name || "—" }}</td>
                <td v-else-if="k.key === 'status'">{{ statusName(c) }}</td>
                <td v-else-if="k.key === 'sale_amount'" class="n">{{ full(c.sale_amount) }}</td>
                <td v-else-if="k.key === 'created_at'">{{ when(c.created_at) }}</td>
                <td v-else-if="k.key === 'approved_at'">{{ when(c.approved_at) }}</td>
                <td v-else>{{ c.lead[k.key.slice(5)] || "" }}</td>
              </template>
            </tr>
            <tr v-if="res && !res.items.length"><td :colspan="convCols.colspan()" class="v-empty">Không có đơn khớp bộ lọc.</td></tr>
          </tbody>
        </table>
      </div>
      <BiPager v-model:page="page" v-model:size="size" :total="res?.total ?? 0" label="đơn" />
    </section>
    <BiCaseDetail v-if="detail" :id="detail.id" :title="detail.order || detail.id.slice(0, 8)" :fields="detailFields" @close="detailId = ''" />

    <div v-if="adding" class="cv-dlg" role="dialog" aria-modal="true" aria-label="Thêm case thủ công">
        <form class="cv-dlg__card" @submit.prevent="addCase">
          <header><h3>Thêm case thủ công</h3><button type="button" class="cv-x" aria-label="Đóng" @click="adding = false"><X :size="16" /></button></header>
          <p class="cv-sub">Đơn lost được thêm tay vào thẳng trạng thái đã duyệt, tính hoa hồng như đơn thường và ghi lại người thêm.</p>
          <div class="frm">
            <label>Chiến dịch *<BiSelect v-model="form.campaign_code" label="Chiến dịch" placeholder="Chọn chiến dịch" :options="props.campaigns.map((c) => ({ value: c.code, label: `${c.code} — ${c.name}` }))" /></label>
            <label>Mã đơn *<input v-model="form.order" maxlength="120" required /></label>
            <label>Sale *<BiSelect v-model="form.publisher_id" label="Sale" placeholder="Chọn sale" :options="(pubs.data.value?.data ?? []).map((p) => ({ value: p.id, label: p.code ? `${p.name} · ${p.code}` : p.name }))" /></label>
            <label>Giải ngân (đ)<input v-model="form.sale_amount" v-money inputmode="numeric" placeholder="0" /></label>
            <label>Hoa hồng đối tác trả (đ)<input v-model="form.advertiser_payout" v-money inputmode="numeric" placeholder="Để trống: theo giá chiến dịch" /></label>
            <label>Ngày duyệt<input v-model="form.approved_on" type="date" /></label>
            <label v-for="f in (res?.fields ?? []).slice(0, 6)" :key="f.key">{{ f.label }}<input v-model="form.lead[f.key]" maxlength="300" /></label>
            <label class="wide">Lý do thêm thủ công *<input v-model="form.note" maxlength="500" required placeholder="VD: Đơn lost, đối tác xác nhận qua email ngày …" /></label>
          </div>
          <footer><button type="submit" class="pay-btn" :disabled="busy || !form.campaign_code || !form.order.trim() || !form.publisher_id || !form.note.trim()">Thêm case</button><button type="button" class="ghost-btn" @click="adding = false">Hủy</button></footer>
        </form>
      </div>
  </div>
</template>

<style scoped>
.cv-manual { display: inline-block; margin-left: 6px; padding: 0 6px; border-radius: 2px; background: #FFF4CE; color: #8A6100; font-size: 11px; }
.cv-dlg { position: fixed; inset: 0; z-index: 950; display: grid; place-items: center; background: #ffffff66; font-family: "Segoe UI", Arial, sans-serif; }
.cv-dlg__card { width: min(720px, calc(100vw - 32px)); max-height: calc(100vh - 64px); overflow: auto; padding: 20px 24px 24px; border-radius: 2px; background: #fff; color: #252423; box-shadow: 0 25.6px 57.6px #00000038, 0 4.8px 14.4px #0000002e; }
.cv-dlg__card header { display: flex; align-items: center; justify-content: space-between; }
.cv-dlg__card h3 { margin: 0; font-size: 20px; font-weight: 600; color: #252423 !important; }
.cv-sub { margin: 6px 0 14px; font-size: 13px; color: #605E5C; }
.cv-x { display: grid; place-items: center; width: 28px; height: 28px; border: 0; border-radius: 2px; background: transparent; color: #605E5C; cursor: pointer; }
.cv-dlg__card footer { display: flex; justify-content: flex-end; gap: 8px; margin-top: 20px; }
</style>
