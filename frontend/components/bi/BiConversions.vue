<script setup lang="ts">
import { vMoney } from "~/lib/biMoney"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { refDebounced } from "@vueuse/core"
import { FileUp, Plus, Search, X } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import BiPager from "./BiPager.vue"
import BiCaseDetail from "./BiCaseDetail.vue"
import BiColumns from "./BiColumns.vue"
import { useMyColumns } from "~/composables/useMyColumns"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { full } from "~/lib/bi"
import { useOrderStatuses } from "~/composables/useOrderStatuses"
import { STATUS_OPTS, caseFields, when, type Conv } from "./caseFields"

// Tab Conversion (owner, 2026-10-31: "đầy đủ thông tin của lead/dữ liệu … có thêm case thủ công nha vì có nhiều đơn
// lost phải update thủ công lên"): every order in reach, any status, with the standard lead fields; a row opens the
// details pane with Lịch sử xử lý; an admin adds a lost order by hand (backend reconcile_conversions.go).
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
const statusName = (c: Conv) => statuses.label(c.biz_status) || STATUS_OPTS.find((o) => o.value === c.status)?.label || c.status

const detailId = ref("")
const detail = computed(() => res.value?.items.find((c) => c.id === detailId.value) ?? null)
const detailFields = computed(() => (detail.value ? caseFields(detail.value, res.value?.fields ?? [], statusName(detail.value)) : []))

// Thêm case thủ công
const pubs = useQuery({ queryKey: ["/api/v1/tenant/reconcile/publishers"], queryFn: () => api<{ data: { id: string; name: string; code?: string }[] }>("/api/v1/tenant/reconcile/publishers"), enabled: computed(() => !!res.value?.can_create) })
const adding = ref(false), busy = ref(false)
const form = reactive({ campaign_code: "", order: "", publisher_id: "", sale_amount: "", advertiser_payout: "", approved_on: new Date().toISOString().slice(0, 10), note: "", lead: {} as Record<string, string> })
// Nhập file Excel (owner, 2026-11-20: campaigns with no API — TinVay CPS 2 — "up qua Bi"): check the file first, then
// record the rows that passed. POST /api/v1/tenant/reconcile/conversions/import (?commit=1 records).
type ImportRow = { row: number; order: string; member: string; sale_amount: number; status: string; matched_by?: string; ok: boolean; error?: string }
const importing = ref(false)
const imp = reactive({ campaign_code: "", file: null as File | null, rows: [] as ImportRow[], checked: false, done: 0 })
const impStatus: Record<string, string> = { approved: "Đã duyệt", pending: "Chờ duyệt", rejected: "Từ chối" }
const impOk = computed(() => imp.rows.filter((r) => r.ok).length)
function openImport() { Object.assign(imp, { campaign_code: campaign.value, file: null, rows: [], checked: false, done: 0 }); importing.value = true }
function pickFile(e: Event) { imp.file = (e.target as HTMLInputElement).files?.[0] ?? null; imp.rows = []; imp.checked = false }
async function sendImport(commit: boolean) {
  if (!imp.file || !imp.campaign_code) return
  busy.value = true
  try {
    const fd = new FormData()
    fd.append("file", imp.file)
    fd.append("campaign_code", imp.campaign_code)
    const out = await api<{ data: { rows: ImportRow[]; created: number } }>(`/api/v1/tenant/reconcile/conversions/import${commit ? "?commit=1" : ""}`, { method: "POST", body: fd })
    imp.rows = out.data.rows
    imp.checked = true
    if (commit) {
      imp.done = out.data.created
      toast({ tone: "success", title: `Đã nhập ${out.data.created} case` })
      await client.invalidateQueries({ queryKey: ["/api/v1/tenant/reconcile/conversions"] })
    }
  } catch (e) {
    toast({ tone: "error", title: errorMessage(e, "Không nhập được file") })
  } finally {
    busy.value = false
  }
}
async function importTemplate() {
  const res = await fetch("/api/v1/tenant/reconcile/conversions/import-template.xlsx", { credentials: "include" })
  if (!res.ok) return toast({ tone: "error", title: "Không tải được file mẫu" })
  const a = document.createElement("a")
  a.href = URL.createObjectURL(await res.blob())
  a.download = "mau-nhap-don.xlsx"
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}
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
          <button v-if="res?.can_create" type="button" class="ghost-btn" @click="openImport"><FileUp :size="14" /> Nhập file Excel</button>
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

    <div v-if="importing" class="cv-dlg" role="dialog" aria-modal="true" aria-label="Nhập đơn từ file Excel">
      <div class="cv-dlg__card cv-imp">
        <header><h3>Nhập đơn từ file Excel</h3><button type="button" class="cv-x" aria-label="Đóng" @click="importing = false"><X :size="16" /></button></header>
        <p class="cv-sub">Dán nguyên file đối tác xuất, thêm cột Mã đơn (và Giá trị, Trạng thái nếu có). Sale được tự tìm từ click id, mã thành viên trong sub / var, hoặc giờ click; không ra thì đơn chờ ở Gán Publisher. Mọi cột được lưu vào Tham số đối tác. Đơn đã có thì bỏ qua. Bấm Kiểm tra trước, rồi mới Nhập. <button type="button" class="cv-link" @click="importTemplate">Tải file mẫu</button></p>
        <div class="frm">
          <label>Chiến dịch *<BiSelect v-model="imp.campaign_code" label="Chiến dịch" placeholder="Chọn chiến dịch" :options="props.campaigns.map((c) => ({ value: c.code, label: `${c.code} — ${c.name}` }))" /></label>
          <label>File Excel (.xlsx) *<input type="file" accept=".xlsx" @change="pickFile" /></label>
        </div>
        <div v-if="imp.checked" class="cv-imp__sum">
          <b>{{ impOk }}</b> dòng hợp lệ · <b>{{ imp.rows.length - impOk }}</b> dòng lỗi<template v-if="imp.done"> · đã nhập <b>{{ imp.done }}</b> case</template>
        </div>
        <div v-if="imp.rows.length" class="cv-imp__scroll">
          <table class="cv-imp__table">
            <thead><tr><th>Dòng</th><th>Mã đơn</th><th>Sale (mã NV)</th><th>Tìm sale theo</th><th class="n">Giá trị</th><th>Trạng thái</th><th>Kết quả</th></tr></thead>
            <tbody>
              <tr v-for="r in imp.rows" :key="r.row" :class="{ 'is-bad': !r.ok }">
                <td>{{ r.row }}</td><td>{{ r.order || "—" }}</td><td>{{ r.member || "—" }}</td><td>{{ r.matched_by || "—" }}</td><td class="n">{{ full(r.sale_amount) }}</td><td>{{ impStatus[r.status] || r.status }}</td>
                <td>{{ r.ok ? (imp.done ? "Đã nhập" : "Hợp lệ") : r.error }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <footer>
          <button type="button" class="ghost-btn" :disabled="busy || !imp.file || !imp.campaign_code" @click="sendImport(false)">Kiểm tra</button>
          <button type="button" class="pay-btn" :disabled="busy || !imp.checked || !impOk || imp.done > 0" @click="sendImport(true)">Nhập {{ impOk }} case hợp lệ</button>
          <button type="button" class="ghost-btn" @click="importing = false">Đóng</button>
        </footer>
      </div>
    </div>
  </div>
</template>

<style scoped>
.cv-imp { width: min(860px, calc(100vw - 32px)); }
.cv-link { padding: 0; border: 0; background: none; color: #005A9E; font: inherit; text-decoration: underline; cursor: pointer; }
.cv-imp__sum { margin-top: 14px; font-size: 13px; color: #323130; }
.cv-imp__scroll { margin-top: 10px; max-height: 320px; overflow: auto; border: 1px solid #EDEBE9; }
.cv-imp__table { width: 100%; border-collapse: collapse; font-size: 12px; }
.cv-imp__table th, .cv-imp__table td { padding: 6px 10px; border-bottom: 1px solid #EDEBE9; text-align: left; white-space: nowrap; }
.cv-imp__table th { position: sticky; top: 0; background: #FAF9F8; color: #605E5C; font-weight: 600; }
.cv-imp__table .n { text-align: right; }
.cv-imp__table tr.is-bad td { color: #A4262C; }
.cv-manual { display: inline-block; margin-left: 6px; padding: 0 6px; border-radius: 2px; background: #FFF4CE; color: #8A6100; font-size: 11px; }
.cv-dlg { position: fixed; inset: 0; z-index: 950; display: grid; place-items: center; background: #ffffff66; font-family: "Segoe UI", Arial, sans-serif; }
.cv-dlg__card { width: min(720px, calc(100vw - 32px)); max-height: calc(100vh - 64px); overflow: auto; padding: 20px 24px 24px; border-radius: 2px; background: #fff; color: #252423; box-shadow: 0 25.6px 57.6px #00000038, 0 4.8px 14.4px #0000002e; }
.cv-dlg__card header { display: flex; align-items: center; justify-content: space-between; }
.cv-dlg__card h3 { margin: 0; font-size: 20px; font-weight: 600; color: #252423 !important; }
.cv-sub { margin: 6px 0 14px; font-size: 13px; color: #605E5C; }
.cv-x { display: grid; place-items: center; width: 28px; height: 28px; border: 0; border-radius: 2px; background: transparent; color: #605E5C; cursor: pointer; }
.cv-dlg__card footer { display: flex; justify-content: flex-end; gap: 8px; margin-top: 20px; }
</style>
