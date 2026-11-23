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
const form = reactive({ campaign_code: "", order: "", publisher_id: "", click_id: "", sale_amount: "", advertiser_payout: "", approved_on: new Date().toISOString().slice(0, 10), note: "", lead: {} as Record<string, string>, params: {} as Record<string, string> })
// The partner's sub / var / click parameters of the campaign (owner, 2026-11-22: "không có các trường var, clickid,
// subid … rồi các tham số"); with no sale picked, the sale is found from them as the partner sync does.
const paramInfo = ref<{ keys: string[]; member_sub: string; click_sub: string } | null>(null)
const extraKeys = ref<string[]>([])
const newKey = ref("")
watch(() => form.campaign_code, async (code) => {
  paramInfo.value = null
  extraKeys.value = []
  form.params = {}
  if (!code) return
  try {
    paramInfo.value = (await api<{ data: { keys: string[]; member_sub: string; click_sub: string } }>(`/api/v1/tenant/reconcile/conversions/params?campaign_code=${encodeURIComponent(code)}`)).data
  } catch { /* the form still works without the list */ }
})
const paramKeys = computed(() => [...(paramInfo.value?.keys ?? []), ...extraKeys.value])
function addKey() {
  const k = newKey.value.trim()
  if (k && !paramKeys.value.includes(k)) extraKeys.value.push(k)
  newKey.value = ""
}
const paramHint = (k: string) => (k === paramInfo.value?.member_sub ? " (mã thành viên)" : k === paramInfo.value?.click_sub ? " (click id)" : "")
// Tìm click (owner, 2026-11-22: "tham số gốc 1 đống ntn mà nhập thủ công méo có"): find the click by what the
// partner reported (click id, sub1 …, the advertiser's own id); the order is tied to it and carries its parameters,
// so the Partner postback has its sub1 / sub2.
type FoundClick = { at: string; click_id: string; publisher_id: string; publisher: string; link_code: string; raw_query: string; ip: string; device: string; order: string; params: Record<string, string> }
const clickQ = ref("")
const clicks = ref<FoundClick[] | null>(null)
const picked = ref<FoundClick | null>(null)
async function findClicks() {
  if (!form.campaign_code || clickQ.value.trim().length < 4) return
  try {
    clicks.value = (await api<{ data: FoundClick[] }>(`/api/v1/tenant/reconcile/conversions/clicks?campaign_code=${encodeURIComponent(form.campaign_code)}&q=${encodeURIComponent(clickQ.value.trim())}`)).data
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tìm được click") })
  }
}
function pickClick(c: FoundClick) {
  picked.value = c
  form.click_id = c.click_id
  // the sale is the click's; picked in the list only when it is there (a Partner account may not be)
  form.publisher_id = (pubs.data.value?.data ?? []).some((p) => p.id === c.publisher_id) ? c.publisher_id : ""
  for (const k of new Set(["sub1", "sub2", "sub3", ...paramKeys.value])) if (c.params?.[k]) form.params[k] = c.params[k]
  clicks.value = null
}
function unpick() {
  picked.value = null
  form.click_id = ""
}
watch(() => form.campaign_code, () => { unpick(); clicks.value = null; clickQ.value = "" })
const hasSaleSource = computed(() => !!form.publisher_id || !!form.click_id.trim() || Object.values(form.params).some((v) => v?.trim()))
const money = (v: string) => Number(v.replace(/[^\d]/g, "") || 0)
async function addCase() {
  busy.value = true
  try {
    await api("/api/v1/tenant/reconcile/conversions", { method: "POST", body: { ...form, sale_amount: money(form.sale_amount), advertiser_payout: form.advertiser_payout.trim() ? money(form.advertiser_payout) : undefined } })
    toast({ tone: "success", title: `Đã thêm case ${form.order}` })
    unpick()
    Object.assign(form, { order: "", publisher_id: "", click_id: "", sale_amount: "", advertiser_payout: "", note: "", lead: {}, params: {} })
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
          <p class="cv-sub">Đơn lost được thêm tay vào thẳng trạng thái đã duyệt, tính hoa hồng như đơn thường và ghi lại người thêm. Không chọn sale thì hệ thống tìm sale theo click id, mã thành viên trong sub/var hoặc giờ click — như đơn về từ API.</p>
          <div class="frm">
            <label>Chiến dịch *<BiSelect v-model="form.campaign_code" label="Chiến dịch" placeholder="Chọn chiến dịch" :options="props.campaigns.map((c) => ({ value: c.code, label: `${c.code} — ${c.name}` }))" /></label>
            <label>Mã đơn *<input v-model="form.order" maxlength="120" required /></label>
            <label>Sale<BiSelect v-model="form.publisher_id" label="Sale" clearable placeholder="Theo click / tham số" :options="(pubs.data.value?.data ?? []).map((p) => ({ value: p.id, label: p.code ? `${p.name} · ${p.code}` : p.name }))" /></label>
            <label>Giải ngân (đ)<input v-model="form.sale_amount" v-money inputmode="numeric" placeholder="0" /></label>
            <label>Hoa hồng đối tác trả (đ)<input v-model="form.advertiser_payout" v-money inputmode="numeric" placeholder="Để trống: theo giá chiến dịch" /></label>
            <label>Ngày duyệt<input v-model="form.approved_on" type="date" /></label>
            <label v-for="f in res?.fields ?? []" :key="f.key">{{ f.label }}<input v-model="form.lead[f.key]" maxlength="300" /></label>
          </div>
          <h4 class="cv-h">Click của đơn</h4>
          <p v-if="picked" class="cv-picked"><b>{{ picked.publisher }}</b> · {{ picked.click_id }} · {{ when(picked.at) }}<template v-if="picked.raw_query"> · {{ picked.raw_query }}</template> <button type="button" class="ghost-btn" @click="unpick">Bỏ</button></p>
          <template v-else>
            <div class="cv-add"><input v-model="clickQ" maxlength="200" :disabled="!form.campaign_code" placeholder="Click id, sub1, mã đối tác báo về… (ít nhất 4 ký tự)" @keydown.enter.prevent="findClicks" /><button type="button" class="ghost-btn" :disabled="!form.campaign_code || clickQ.trim().length < 4" @click="findClicks">Tìm click</button></div>
            <p v-if="clicks && !clicks.length" class="cv-sub">Không có click nào của chiến dịch này khớp.</p>
            <div v-else-if="clicks" class="cv-clicks">
              <table class="v-table">
                <thead><tr><th></th><th>Lúc</th><th>Thành viên</th><th>Tham số gốc</th><th>Đơn</th></tr></thead>
                <tbody>
                  <tr v-for="c in clicks" :key="c.click_id">
                    <td><button type="button" class="pay-btn" @click="pickClick(c)">Chọn</button></td>
                    <td>{{ when(c.at) }}</td><td>{{ c.publisher }}</td><td class="is-code cv-raw">{{ c.raw_query || "—" }}</td><td>{{ c.order || "—" }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          </template>
          <h4 class="cv-h">Tham số đối tác (SUB1, SUB2, SUB3…)</h4>
          <div class="frm">
            <label v-for="k in paramKeys" :key="k" class="is-code">{{ /^sub\d+$/i.test(k) ? k.toUpperCase() : k }}{{ paramHint(k) }}<input v-model="form.params[k]" maxlength="500" /></label>
            <label>Thêm tham số<span class="cv-add"><input v-model="newKey" maxlength="60" placeholder="Tên, VD: sub4" @keydown.enter.prevent="addKey" /><button type="button" class="ghost-btn" :disabled="!newKey.trim()" @click="addKey">Thêm</button></span></label>
          </div>
          <div class="frm">
            <label class="wide">Lý do thêm thủ công *<input v-model="form.note" maxlength="500" required placeholder="VD: Đơn lost, đối tác xác nhận qua email ngày …" /></label>
          </div>
          <footer><button type="submit" class="pay-btn" :disabled="busy || !form.campaign_code || !form.order.trim() || !hasSaleSource || !form.note.trim()">Thêm case</button><button type="button" class="ghost-btn" @click="adding = false">Hủy</button></footer>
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
.cv-h { margin: 16px 0 8px; font-size: 13px; font-weight: 600; color: #323130; }
.cv-add { display: flex; gap: 6px; }
.cv-picked { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin: 0; padding: 8px 10px; background: #EFF6FC; font-size: 12px; word-break: break-all; }
.cv-clicks { max-height: 240px; overflow: auto; margin-top: 8px; border: 1px solid #EDEBE9; font-size: 12px; }
.cv-raw { white-space: normal !important; word-break: break-all; }
.cv-add input { flex: 1; min-width: 0; }
.cv-sub { margin: 6px 0 14px; font-size: 13px; color: #605E5C; }
.cv-x { display: grid; place-items: center; width: 28px; height: 28px; border: 0; border-radius: 2px; background: transparent; color: #605E5C; cursor: pointer; }
.cv-dlg__card footer { display: flex; justify-content: flex-end; gap: 8px; margin-top: 20px; }
</style>
