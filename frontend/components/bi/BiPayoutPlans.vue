<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import BiSelect from "./BiSelect.vue"
import BiDialog from "./BiDialog.vue"
import BiColumns from "./BiColumns.vue"
import { useMyColumns } from "~/composables/useMyColumns"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

// Lịch chi hoa hồng (owner, 2026-10-31: "những chiến dịch sẽ chi theo tuần bao nhiêu % … 1 tuần trả 3% và T+1 sẽ trả
// 0.7% còn lại"; 2026-11-01: "có dự án nhiều chiến dịch … có chiến dịch sẽ có 1 lần … chia như nhau và phân đều cho
// đội nhóm các nhánh ai cũng có"). Each person's own rate stays in the HUB (Khoán / Chia hoa hồng); here a project —
// or one of its campaigns — says when it is paid: once, or a weekly part (a share of everybody's commission, or up to
// a % of the order value) and the rest after the monthly statement is locked. Backend payout_plan_setting.go.
type Plan = { first_bps: number; first?: string; rest?: string; rest_day?: number; mode?: string } | null
type Item = { campaign_id: string; code: string; name: string; own: boolean; plan: Plan }
type Row = { project_id: string; project: string; partner: string; campaigns: string[]; source: "doisoat" | "config" | "none"; plan: Plan; items: Item[] }
const client = useQueryClient()
const q = useQuery({ queryKey: ["/api/v1/tenant/finance/payout-plans"], queryFn: () => api<{ data: { projects: Row[]; can_edit: boolean } }>("/api/v1/tenant/finance/payout-plans") })
const rows = computed(() => q.data.value?.data.projects ?? [])
const canEdit = computed(() => q.data.value?.data.can_edit === true)
const editing = ref("") // "p:<project>" or "c:<campaign>", edited in a dialog (owner, 2026-11-01)
const editLabel = ref("")
const editTarget = computed(() => { const [k, id] = editing.value.split(":"); return { kind: k, id } })
const form = reactive({ how: "once", pct: "50", rest: "statement", rest_day: "20" })
const MODES = [
  { value: "once", label: "Chi một lần" },
  { value: "share", label: "Chi tuần theo % hoa hồng (mọi người cùng %)" },
  { value: "value", label: "Chi tuần tối đa % giá trị đơn" },
]
function describe(p: Plan) {
  if (!p || p.first_bps <= 0) return "Chi một lần khi đối tác trả tiền kỳ"
  const pct = (p.first_bps / 100).toLocaleString("vi-VN")
  const first = p.mode === "share" ? `Tuần: ${pct}% hoa hồng của mỗi người (sale, TL, AM)` : `Tuần: tối đa ${pct}% giá trị đơn`
  return `${first} · Còn lại: ${p.rest === "statement" ? "sau khi chốt đối soát tháng" : `ngày ${p.rest_day || 20} tháng sau`}`
}
function edit(key: string, p: Plan, label = "") {
  editing.value = key
  editLabel.value = label
  Object.assign(form, { how: !p || p.first_bps <= 0 ? "once" : p.mode === "share" ? "share" : "value", pct: String((p?.first_bps ?? (p?.mode === "share" ? 5000 : 300)) / 100), rest: p?.rest === "statement" || !p ? "statement" : "day", rest_day: String(p?.rest_day || 20) })
}
watch(() => form.how, (h, old) => { if (old && h !== old && h !== "once") form.pct = h === "share" ? "50" : "3" })
const busy = ref(false)
function body() {
  const pct = Number(form.pct.replace(",", "."))
  if (form.how !== "once" && !(pct > 0 && pct <= 100)) throw new Error("% chi tuần từ 0 đến 100")
  return form.how === "once" ? { first_bps: 0 } : { first_bps: Math.round(pct * 100), mode: form.how === "share" ? "share" : "", rest: form.rest === "statement" ? "statement" : "", rest_day: Number(form.rest_day) }
}
async function save(label: string, url: string, payload: () => object) {
  let b: object
  try { b = payload() } catch (e) { return toast({ tone: "error", title: (e as Error).message }) }
  if (!(await askConfirm({ kind: "money", title: `Đổi lịch chi của ${label}?`, body: "Hoa hồng chưa chi được tính lại hạn chi ngay; khoản đã chi giữ nguyên.", ok: "Lưu lịch chi" }))) return
  busy.value = true
  try {
    await api(url, { method: "PUT", body: b })
    editing.value = ""
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/finance/payout-plans"] })
    toast({ tone: "success", title: `Đã lưu lịch chi ${label}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được lịch chi") })
  } finally {
    busy.value = false
  }
}
const saveProject = (r: Row) => save(r.project, `/api/v1/tenant/finance/payout-plans/${r.project_id}`, body)
const saveCampaign = (c: Item) => save(c.code, `/api/v1/tenant/finance/payout-plans/campaign/${c.campaign_id}`, body)
// The dialog's "Lưu lịch chi" button called a saveEditing that was never written, so pressing it did nothing:
// save whatever the dialog is editing — the project, or one campaign of it.
function saveEditing() {
  const t = editTarget.value
  if (t.kind === "p") { const r = rows.value.find((x) => x.project_id === t.id); if (r) return saveProject(r) }
  else { const c = rows.value.flatMap((x) => x.items).find((x) => x.campaign_id === t.id); if (c) return saveCampaign(c) }
  toast({ tone: "error", title: "Không tìm thấy dự án / chiến dịch đang sửa" })
}
const inherit = (c: Item) => save(c.code, `/api/v1/tenant/finance/payout-plans/campaign/${c.campaign_id}`, () => ({ inherit: true }))
// Columns each person picks for themselves (owner, 2026-11-07: "làm tất cả các modules"); the Sửa cell stays fixed.
const planCols = useMyColumns("ds.payout_plans", [
  { key: "project", label: "Đối tác / Dự án", required: true },
  { key: "campaign", label: "Chiến dịch" },
  { key: "plan", label: "Lịch chi", required: true },
])
</script>

<template>
  <div class="bi-page">
    <section class="v v-full">
      <header class="v-h"><div><h4>Lịch chi hoa hồng</h4><p class="bi-muted">% của từng người (AM → TeamLead → thành viên) đặt ở HUB, mục Khoán / Chia hoa hồng. Ở đây chọn dự án — hoặc riêng từng chiến dịch — chi khi nào: một lần, hoặc chi tuần một phần rồi phần còn lại sau khi chốt đối soát tháng. Chi tuần theo % hoa hồng: mọi người trong nhánh (sale, TL, AM) nhận cùng % hoa hồng của mình.</p></div><BiColumns :cols="planCols" /></header>
      <p v-if="q.isError.value" class="bi-notice is-error" role="alert">{{ (q.error.value as Error).message }}</p>
      <div class="v-scroll">
        <table class="v-table">
          <thead><tr><th v-for="k in planCols.shown" :key="k.key" :class="k.cls">{{ k.label }}</th><th /></tr></thead>
          <tbody>
            <template v-for="r in rows" :key="r.project_id">
              <tr class="pp-proj">
                <template v-for="k in planCols.shown" :key="k.key">
                  <td v-if="k.key === 'project'"><small class="bi-muted">{{ r.partner || "—" }}</small><br /><b>{{ r.project }}</b></td>
                  <td v-else-if="k.key === 'campaign'" class="bi-muted">Cả dự án</td>
                  <td v-else-if="k.key === 'plan'">{{ describe(r.plan) }}<small v-if="r.source === 'config'" class="bi-muted"> · theo file cấu hình</small></td>
                </template>
                <td class="n"><button v-if="canEdit" type="button" class="ghost-btn" @click="edit('p:' + r.project_id, r.plan, r.project)">Sửa</button></td>
              </tr>
              <template v-for="c in r.items" :key="c.campaign_id">
                <tr class="pp-camp">
                  <template v-for="k in planCols.shown" :key="k.key">
                    <td v-if="k.key === 'project'"><small v-if="!planCols.isShown('campaign')"><b>{{ c.code }}</b> {{ c.name }}</small></td>
                    <td v-else-if="k.key === 'campaign'"><b>{{ c.code }}</b> <small class="bi-muted">{{ c.name }}</small></td>
                    <td v-else-if="k.key === 'plan'"><span v-if="!c.own" class="bi-muted">Theo dự án</span><template v-else>{{ describe(c.plan) }} <span class="pp-own">Riêng</span></template></td>
                  </template>
                  <td class="n"><template v-if="canEdit"><button type="button" class="ghost-btn" @click="edit('c:' + c.campaign_id, c.own ? c.plan : r.plan, c.code)">Đặt riêng</button><button v-if="c.own" type="button" class="link-btn" :disabled="busy" @click="inherit(c)">Theo dự án</button></template></td>
                </tr>
              </template>
            </template>
            <tr v-if="q.data.value && !rows.length"><td :colspan="planCols.colspan(1)" class="v-empty">Chưa có dự án.</td></tr>
          </tbody>
        </table>
      </div>
    </section>
    <BiDialog v-if="editing" :title="`Lịch chi: ${editLabel}`" :sub="editTarget.kind === 'c' ? 'Lịch riêng cho chiến dịch này; các chiến dịch khác của dự án giữ lịch dự án.' : 'Lịch cho cả dự án (chiến dịch nào đặt riêng thì theo lịch riêng).'" :busy="busy" @close="editing = ''">
      <div class="frm pp-frm">
        <label>Cách chi<BiSelect v-model="form.how" label="Cách chi" :options="MODES" /></label>
        <template v-if="form.how !== 'once'">
          <label>Chi tuần ({{ form.how === "share" ? "% hoa hồng mỗi người" : "% giá trị đơn" }})<input v-model="form.pct" inputmode="decimal" /></label>
          <label>Phần còn lại<BiSelect v-model="form.rest" label="Phần còn lại" :options="[{ value: 'statement', label: 'Sau khi chốt đối soát tháng' }, { value: 'day', label: 'Ngày cố định tháng sau' }]" /></label>
          <label v-if="form.rest === 'day'">Ngày trong tháng<input v-model="form.rest_day" inputmode="numeric" /></label>
        </template>
      </div>
      <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="editing = ''">Hủy</button><button type="button" class="pay-btn" :disabled="busy" @click="saveEditing">Lưu lịch chi</button></template>
    </BiDialog>
  </div>
</template>

<style scoped>
.pp-frm { grid-template-columns: 1fr 1fr !important; }
.pp-proj td { background: #FAF9F8; border-top: 1px solid #E1DFDD; }
.pp-camp td { font-size: 12px; }
.pp-edit td { background: #F3F2F1; }
.pp-l { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; color: #605E5C; }
.pp-n { width: 64px !important; text-align: right; }
.pp-own { margin-left: 6px; padding: 0 6px; border-radius: 2px; background: #FFF4CE; color: #8A6100; font-size: 11px; }
</style>
