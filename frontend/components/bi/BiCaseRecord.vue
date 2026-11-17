<script setup lang="ts">
import { vMoney } from "~/lib/biMoney"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowLeft, Pencil, Save, X } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { full } from "~/lib/bi"
import { baseStatusLabels, statusColorHex, useOrderStatuses } from "~/composables/useOrderStatuses"
import { STATUS_OPTS, when, type Conv, type LeadCol } from "./caseFields"

// Hồ sơ case của trang Tìm kiếm, kiểu Core banking (owner, 2026-11-14: "như hệ thống ngân hàng mà chứ đâu phải popup";
// chọn bố cục "Kiểu Core banking"): a whole page — title bar with the status and Sửa / Quay lại, read-only form
// sections (grey boxes); history tabs right under the title bar (owner, 2026-11-16: "các tab t muốn nó ở trên"). Sửa turns the boxes into inputs in place; a reason and the list of
// changes are required before Lưu (PATCH /reconcile/conversions/{id}, Lịch sử sửa).
const props = defineProps<{ conv: Conv; cols: LeadCol[]; canEdit: boolean }>()
const emit = defineEmits<{ back: [] }>()
const client = useQueryClient()
const statuses = useOrderStatuses()
const c = computed(() => props.conv)
const statusName = computed(() => statuses.label(c.value.biz_status) || STATUS_OPTS.find((o) => o.value === c.value.status)?.label || c.value.status)
const statusTone = computed(() => ({ approved: "ok", paid: "ok", rejected: "bad", cancelled: "bad" } as Record<string, string>)[c.value.status] ?? "warn")
const SOURCES: Record<string, string> = { manual: "Thêm thủ công", landing: "Landing page", accesstrade: "Đồng bộ ACCESSTRADE", json: "Đồng bộ API" }
const source = computed(() => (c.value.manual ? "Thêm thủ công" : SOURCES[c.value.source ?? ""] ?? (c.value.source || "Postback / đồng bộ")))
const stamp = (iso?: string) => (iso ? new Date(iso).toLocaleString("vi-VN") : "—")

// ---- Sửa tại chỗ ----
const editing = ref(false), saving = ref(false)
const vnDay = (iso?: string) => (iso ? new Date(new Date(iso).getTime() + 7 * 3600e3).toISOString().slice(0, 10) : "")
const dots = (n: number) => n.toLocaleString("vi-VN")
const money = (v: string) => Number(v.replace(/[^\d]/g, "") || 0)
const EDIT_STATUSES = STATUS_OPTS.filter((o) => o.value !== "paid")
const ef = reactive({ order: "", status: "", sale_amount: "", advertiser_payout: "", approved_on: "", note: "", lead: {} as Record<string, string> })
function startEdit() {
  const v = c.value
  Object.assign(ef, { order: v.order, status: v.status, sale_amount: dots(v.sale_amount), advertiser_payout: dots(v.advertiser_payout), approved_on: vnDay(v.approved_at), note: "", lead: Object.fromEntries(props.cols.map((f) => [f.key, v.lead[f.key] ?? ""])) })
  editing.value = true
}
watch(() => props.conv.id, () => { editing.value = false })
const diff = computed(() => {
  const v = c.value
  const body: Record<string, unknown> = {}, rows: { field: string; from: string; to: string }[] = []
  if (!editing.value) return { body, rows }
  const put = (key: string, field: string, from: string, to: string, value: unknown) => { if (from !== to) { body[key] = value; rows.push({ field, from, to }) } }
  const label = (s: string) => STATUS_OPTS.find((o) => o.value === s)?.label ?? s
  put("order", "Mã đơn", v.order, ef.order.trim(), ef.order.trim())
  put("status", "Trạng thái", label(v.status), label(ef.status), ef.status)
  put("sale_amount", "Giải ngân", dots(v.sale_amount), dots(money(ef.sale_amount)), money(ef.sale_amount))
  put("advertiser_payout", "Hoa hồng đối tác trả", dots(v.advertiser_payout), dots(money(ef.advertiser_payout)), money(ef.advertiser_payout))
  if (ef.approved_on) put("approved_on", "Ngày giải ngân", vnDay(v.approved_at), ef.approved_on, ef.approved_on)
  const lead: Record<string, string> = {}
  for (const f of props.cols) {
    const from = v.lead[f.key] ?? "", to = (ef.lead[f.key] ?? "").trim()
    if (from !== to) { lead[f.key] = to; rows.push({ field: f.label, from, to }) }
  }
  if (Object.keys(lead).length) body.lead = lead
  return { body, rows }
})
async function save() {
  saving.value = true
  try {
    await api(`/api/v1/tenant/reconcile/conversions/${c.value.id}`, { method: "PATCH", body: { ...diff.value.body, note: ef.note.trim() } })
    toast({ tone: "success", title: `Đã lưu hồ sơ case ${ef.order || c.value.order}` })
    editing.value = false
    await Promise.all([["/api/v1/tenant/reconcile/search"], ["/api/v1/tenant/reconcile/conversions"], ["/api/v1/tenant/reconcile"], ["/api/v1/tenant/reconcile/cases", c.value.id]].map((k) => client.invalidateQueries({ queryKey: k })))
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    saving.value = false
  }
}

// ---- Lịch sử ----
type Step = { at: string; source: "hub" | "partner"; status?: string; biz_status?: string; partner_status?: string }
type Move = { at: string; from: string; from_code: string; to: string; to_code: string; reason: string; by: string }
type Edit = { at: string; by: string; note: string; created: boolean; changes: { field: string; from: string; to: string }[] }
const base = computed(() => `/api/v1/tenant/reconcile/cases/${c.value.id}`)
const hist = useQuery({ queryKey: computed(() => ["/api/v1/tenant/reconcile/cases", c.value.id, "history"]), queryFn: () => api<{ data: Step[] }>(`${base.value}/history`) })
const moves = useQuery({ queryKey: computed(() => ["/api/v1/tenant/reconcile/cases", c.value.id, "assignments"]), queryFn: () => api<{ data: Move[] }>(`${base.value}/assignments`) })
const edits = useQuery({ queryKey: computed(() => ["/api/v1/tenant/reconcile/cases", c.value.id, "edits"]), queryFn: () => api<{ data: Edit[] }>(`${base.value}/edits`), enabled: computed(() => props.canEdit) })
const steps = computed(() => [...(hist.data.value?.data ?? [])].sort((a, b) => b.at.localeCompare(a.at)))
const moveList = computed(() => [...(moves.data.value?.data ?? [])].reverse())
const editList = computed(() => edits.data.value?.data ?? [])
const params = computed(() => Object.entries(c.value.params ?? {}).filter(([k]) => !props.cols.some((f) => f.key === k) && !k.startsWith("manual") && k !== "sync_source"))
type Tab = "hist" | "moves" | "edits" | "params"
const tab = ref<Tab>("hist")
const tabs = computed(() => [
  { key: "hist" as Tab, label: "Lịch sử xử lý", count: steps.value.length },
  { key: "moves" as Tab, label: "Lịch sử gán Publisher", count: moveList.value.length },
  ...(props.canEdit ? [{ key: "edits" as Tab, label: "Lịch sử sửa", count: editList.value.length }] : []),
  { key: "params" as Tab, label: "Tham số đối tác", count: params.value.length },
])
const stepName = (s: Step) => statuses.label(s.biz_status) || baseStatusLabels[s.status ?? ""]?.split(" (")[0] || s.status || s.biz_status || "—"
const stepTone = (s: Step) => statusColorHex[statuses.color(s.biz_status)] || ({ approved: "#107C10", paid: "#107C10", rejected: "#A4262C", cancelled: "#A4262C", hold: "#8764B8" } as Record<string, string>)[s.status ?? ""] || "#605E5C"
const MONEY_FIELDS = new Set(["Giải ngân", "Hoa hồng đối tác trả"])
const shownVal = (field: string, v: string) => (!v ? "—" : MONEY_FIELDS.has(field) && /^\d+$/.test(v) ? `${Number(v).toLocaleString("vi-VN")} đ` : v)
</script>

<template>
  <div class="rec">
    <header class="rec__bar">
      <button type="button" class="rec__back" :disabled="saving" @click="emit('back')"><ArrowLeft :size="16" /> Kết quả tìm kiếm</button>
      <div class="rec__title">
        <span class="rec__kicker">Hồ sơ case</span>
        <h3>{{ c.order || c.id.slice(0, 8) }}</h3>
        <span class="rec__chip" :class="`is-${statusTone}`">{{ statusName }}</span>
        <span v-if="editing" class="rec__mode">Đang sửa</span>
      </div>
      <div class="rec__acts">
        <template v-if="!editing">
          <button v-if="canEdit" type="button" class="pay-btn" @click="startEdit"><Pencil :size="14" /> Sửa</button>
        </template>
        <template v-else>
          <button type="button" class="pay-btn" :disabled="saving || !diff.rows.length || !ef.note.trim() || !ef.order.trim()" @click="save"><Save :size="14" /> Lưu thay đổi</button>
          <button type="button" class="ghost-btn" :disabled="saving" @click="editing = false"><X :size="14" /> Hủy</button>
        </template>
      </div>
    </header>
    <section class="rec__sec rec__sec--tabs">
      <nav class="rec__tabs"><button v-for="t in tabs" :key="t.key" type="button" :class="{ 'is-on': tab === t.key }" @click="tab = t.key">{{ t.label }}<small v-if="t.count">{{ t.count }}</small></button></nav>
      <div class="rec__tabbody">
        <template v-if="tab === 'hist'">
          <p v-if="hist.data.value && !steps.length" class="rec__none">Chưa có bước xử lý nào được ghi.</p>
          <table v-else class="rec__log"><thead><tr><th>Thời gian</th><th>Trạng thái</th><th>Nguồn</th><th>Mã đối tác</th></tr></thead>
            <tbody><tr v-for="(s, i) in steps" :key="i"><td>{{ stamp(s.at) }}</td><td><b :style="{ color: stepTone(s) }">{{ stepName(s) }}</b></td><td>{{ s.source === "partner" ? "Đối tác cập nhật" : "HUB ghi nhận" }}</td><td class="is-code">{{ s.partner_status || "—" }}</td></tr></tbody></table>
        </template>
        <template v-else-if="tab === 'moves'">
          <p v-if="moves.data.value && !moveList.length" class="rec__none">Chưa gán / gán lại lần nào trên Đối soát.</p>
          <table v-else class="rec__log"><thead><tr><th>Thời gian</th><th>Từ</th><th>Sang</th><th>Người gán</th><th>Lý do</th></tr></thead>
            <tbody><tr v-for="(m, i) in moveList" :key="i"><td>{{ stamp(m.at) }}</td><td>{{ m.from ? `${m.from}${m.from_code ? " · " + m.from_code : ""}` : "—" }}</td><td>{{ m.to }}{{ m.to_code ? ` · ${m.to_code}` : "" }}</td><td>{{ m.by || "—" }}</td><td>{{ m.reason || "—" }}</td></tr></tbody></table>
        </template>
        <template v-else-if="tab === 'edits'">
          <p v-if="edits.data.value && !editList.length" class="rec__none">Chưa ai sửa case này.</p>
          <table v-else class="rec__log"><thead><tr><th>Thời gian</th><th>Người sửa</th><th>Thay đổi</th><th>Lý do</th></tr></thead>
            <tbody><tr v-for="(e, i) in editList" :key="i"><td>{{ stamp(e.at) }}</td><td>{{ e.by || "—" }}</td>
              <td><span v-if="e.created">Thêm case thủ công</span><div v-for="(x, j) in e.changes" :key="j" class="rec__chg"><b>{{ x.field }}:</b> <s>{{ shownVal(x.field, x.from) }}</s> → {{ shownVal(x.field, x.to) }}</div></td>
              <td>{{ e.note || "—" }}</td></tr></tbody></table>
        </template>
        <template v-else>
          <p v-if="!params.length" class="rec__none">Đối tác không gửi tham số nào khác.</p>
          <table v-else class="rec__log"><thead><tr><th>Tham số</th><th>Giá trị</th></tr></thead><tbody><tr v-for="[k, v] in params" :key="k"><td class="is-code">{{ k }}</td><td class="is-code">{{ v }}</td></tr></tbody></table>
        </template>
      </div>
    </section>

    <section class="rec__sec">
      <h5>Thông tin hồ sơ</h5>
      <div class="rec__grid">
        <label><span>Mã case</span><output class="is-code">{{ c.id }}</output></label>
        <label><span>Mã đơn đối tác</span><input v-if="editing" v-model="ef.order" maxlength="120" /><output v-else class="is-code">{{ c.order || "—" }}</output></label>
        <label><span>Trạng thái</span><BiSelect v-if="editing && c.status !== 'paid'" v-model="ef.status" label="Trạng thái" :options="EDIT_STATUSES" /><output v-else>{{ statusName }}</output></label>
        <label><span>Nguồn</span><output>{{ source }}</output></label>
        <label><span>Chiến dịch</span><output>{{ c.campaign_code }} — {{ c.campaign_name }}</output></label>
        <label><span>Dự án</span><output>{{ c.project_name || "—" }}</output></label>
        <label><span>Đối tác</span><output>{{ c.partner || "—" }}</output></label>
        <label><span>Cập nhật lần cuối</span><output>{{ stamp(c.updated_at) }}</output></label>
        <label><span>Ngày tạo</span><output>{{ when(c.created_at) }}</output></label>
        <label><span>Ngày giải ngân</span><input v-if="editing" v-model="ef.approved_on" type="date" :disabled="!['approved', 'paid'].includes(ef.status)" /><output v-else>{{ when(c.approved_at) }}</output></label>
        <label v-if="c.manual" class="is-wide"><span>Lý do thêm thủ công</span><output>{{ c.manual_note || "—" }}</output></label>
      </div>
    </section>

    <div class="rec__two">
      <section class="rec__sec">
        <h5>Thông tin tài chính</h5>
        <div class="rec__grid rec__grid--2">
          <label><span>Giải ngân (đ)</span><input v-if="editing" v-model="ef.sale_amount" v-money inputmode="numeric" /><output v-else class="is-num">{{ full(c.sale_amount) }}</output></label>
          <label><span>Hoa hồng đối tác trả (đ)</span><input v-if="editing" v-model="ef.advertiser_payout" v-money inputmode="numeric" /><output v-else class="is-num">{{ full(c.advertiser_payout) }}</output></label>
          <label><span>Hoa hồng phải chi (đ)</span><output class="is-num">{{ full(c.publisher_commission) }}</output></label>
        </div>
      </section>
      <section class="rec__sec">
        <h5>Người phụ trách</h5>
        <div class="rec__grid rec__grid--2">
          <label><span>Sale / Publisher</span><output>{{ c.sale_name || "Chưa gán" }}</output></label>
          <label><span>Mã nhân viên</span><output class="is-code">{{ c.sale_code || "—" }}</output></label>
          <label v-for="(p, i) in c.line ?? []" :key="i"><span>{{ p.role || "Quản lý" }}</span><output>{{ p.name || "—" }}</output></label>
          <label v-if="c.sale_name && !c.line?.length" class="is-wide"><span>Quản lý</span><output>Không có quản lý</output></label>
          <label class="is-wide"><span>Mức hoa hồng</span><output>{{ c.level || "Một mức" }}</output></label>
        </div>
      </section>
    </div>

    <section v-if="c.split?.length" class="rec__sec">
      <h5>Chia hoa hồng của case</h5>
      <table class="rec__log rec__split"><thead><tr><th>Người nhận</th><th>Vai trò</th><th class="n">Hoa hồng (đ)</th></tr></thead>
        <tbody><tr v-for="(p, i) in c.split" :key="i"><td>{{ p.name || "—" }}</td><td>{{ p.role || "—" }}</td><td class="n">{{ full(p.amount ?? 0) }}</td></tr></tbody>
        <tfoot><tr><td colspan="2">Tổng chi</td><td class="n">{{ full(c.split.reduce((n, p) => n + (p.amount ?? 0), 0)) }}</td></tr></tfoot></table>
      <p v-if="c.split.length > 1 && !c.split[0]?.amount" class="rec__hint">Thành viên nhận 0: quản lý chưa chia mức {{ c.level || "này" }} xuống cho thành viên (Chia hoa hồng), nên quản lý giữ toàn bộ.</p>
    </section>

    <section class="rec__sec">
      <h5>Thông tin khách hàng</h5>
      <div class="rec__grid">
        <label v-for="f in cols" :key="f.key"><span>{{ f.label }}</span><input v-if="editing" v-model="ef.lead[f.key]" maxlength="300" /><output v-else>{{ c.lead[f.key] || "—" }}</output></label>
      </div>
    </section>

    <section v-if="editing" class="rec__sec rec__sec--confirm">
      <h5>Xác nhận thay đổi</h5>
      <label class="rec__note"><span>Lý do sửa *</span><input v-model="ef.note" maxlength="500" placeholder="VD: Đối tác xác nhận lại số giải ngân qua email ngày …" /></label>
      <p v-if="!diff.rows.length" class="rec__none">Chưa có gì thay đổi.</p>
      <table v-else class="rec__diff"><thead><tr><th>Trường</th><th>Giá trị cũ</th><th>Giá trị mới</th></tr></thead><tbody><tr v-for="r in diff.rows" :key="r.field"><td>{{ r.field }}</td><td class="is-from">{{ r.from || "—" }}</td><td><b>{{ r.to || "(để trống)" }}</b></td></tr></tbody></table>
      <p class="rec__hint">Đổi trạng thái / số tiền đi đúng đường như đối tác cập nhật: hoa hồng tự tính lại theo bảng Khoán. Case đã chi hoa hồng hoặc nằm trong đối soát nhân sự đã chốt thì không đổi tiền / trạng thái được.</p>
    </section>

  </div>
</template>

<style scoped>
.rec { display: grid; gap: 12px; align-content: start; font-size: 13px; color: #252423; }
.rec__bar { position: sticky; top: 0; z-index: 3; display: flex; flex-wrap: wrap; align-items: center; gap: 12px 16px; padding: 10px 16px; background: #fff; border: 1px solid #E1DFDD; border-top: 3px solid #F2C811; }
.rec__back { display: inline-flex; align-items: center; gap: 6px; height: 32px; padding: 0 10px; border: 1px solid #C8C6C4; border-radius: 2px; background: #fff; color: #323130; font: inherit; cursor: pointer; }
.rec__back:hover { background: #F3F2F1; }
.rec__title { display: flex; flex-wrap: wrap; align-items: baseline; gap: 10px; min-width: 0; }
.rec__kicker { font-size: 11px; font-weight: 600; letter-spacing: .5px; text-transform: uppercase; color: #605E5C; }
.rec__title h3 { margin: 0; font: 600 18px ui-monospace, Consolas, monospace; color: #252423 !important; word-break: break-all; }
.rec__chip { padding: 2px 10px; border-radius: 3px; font-size: 12px; font-weight: 600; background: #FFF4CE; color: #8A5300; }
.rec__chip.is-ok { background: #DFF6DD; color: #107C10; }
.rec__chip.is-bad { background: #FDE7E9; color: #A4262C; }
.rec__mode { padding: 2px 8px; border-radius: 3px; font-size: 12px; font-weight: 600; background: #DEECF9; color: #005A9E; }
.rec__acts { margin-left: auto; display: flex; gap: 8px; }
.rec__sec { background: #fff; border: 1px solid #E1DFDD; }
.rec__sec > h5 { margin: 0; padding: 8px 16px; background: #F3F2F1; border-bottom: 1px solid #E1DFDD; font-size: 12px; font-weight: 600; letter-spacing: .4px; text-transform: uppercase; color: #323130; }
.rec__grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px 16px; padding: 14px 16px 16px; }
.rec__grid--2 { grid-template-columns: repeat(2, minmax(0, 1fr)); }
.rec__grid label, .rec__note { display: grid; gap: 4px; min-width: 0; }
.rec__grid label.is-wide { grid-column: span 2; }
.rec__grid span, .rec__note span { font-size: 12px; color: #605E5C; }
.rec__grid output { display: flex; align-items: center; min-height: 32px; padding: 5px 10px; border: 1px solid #E1DFDD; border-radius: 2px; background: #F8F8F8; font-weight: 600; word-break: break-word; }
.rec__grid output.is-num { justify-content: flex-end; font-variant-numeric: tabular-nums; }
.rec__grid input { width: 100%; height: 32px; }
.is-code { font-family: ui-monospace, Consolas, monospace; font-size: 12px; }
.rec__two { display: grid; grid-template-columns: 2fr 1fr; gap: 12px; }
.rec__sec--confirm { border-color: #118DFF; }
.rec__sec--confirm > h5 { background: #DEECF9; color: #005A9E; }
.rec__sec--confirm > *:not(h5) { margin-left: 16px; margin-right: 16px; }
.rec__note { margin-top: 14px; }
.rec__note input { width: 100%; height: 32px; }
.rec__hint { margin: 10px 16px 14px; font-size: 12px; color: #605E5C; }
.rec__none { margin: 12px 0; color: #8A8886; }
.rec__diff, .rec__log { width: 100%; border-collapse: collapse; margin-top: 12px; font-size: 13px; }
.rec__diff th, .rec__diff td, .rec__log th, .rec__log td { padding: 7px 10px !important; border: 0 !important; border-bottom: 1px solid #EDEBE9 !important; text-align: left; vertical-align: top; height: auto !important; white-space: normal; background: transparent; }
.rec__diff thead th, .rec__log thead th { background: #FAF9F8 !important; color: #605E5C !important; font-size: 12px; font-weight: 600; }
.rec__diff td.is-from, .rec__chg s { color: #8A8886; }
.rec__diff td.is-from { text-decoration: line-through; }
.rec__chg { line-height: 1.6; }
.rec__sec--tabs { padding: 0 16px 8px; }
.rec__tabbody { max-height: 260px; overflow: auto; }
.rec__tabs { display: flex; flex-wrap: wrap; gap: 20px; border-bottom: 1px solid #E1DFDD; }
.rec__tabs button { border: 0; background: transparent; border-bottom: 3px solid transparent; padding: 10px 2px; font: inherit; cursor: pointer; color: #252423; }
.rec__tabs button.is-on { border-bottom-color: #F2C811; font-weight: 600; }
.rec__tabs small { padding: 1px 6px; margin-left: 5px; background: #F3F2F1; color: #605E5C; }
.rec__log { margin-top: 4px; }
.rec__split { margin: 0; }
.rec__split th, .rec__split td { padding-left: 16px !important; padding-right: 16px !important; }
.rec__split .n { text-align: right; font-variant-numeric: tabular-nums; }
.rec__split tfoot td { font-weight: 700; border-bottom: 0 !important; }
@media (max-width: 1100px) { .rec__grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } .rec__two { grid-template-columns: 1fr; } }
@media (max-width: 640px) { .rec__grid, .rec__grid--2 { grid-template-columns: 1fr; } .rec__grid label.is-wide { grid-column: auto; } .rec__acts { margin-left: 0; } }
</style>
