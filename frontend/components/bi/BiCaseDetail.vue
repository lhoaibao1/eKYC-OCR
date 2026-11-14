<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Pencil } from "lucide-vue-next"
import BiDialog from "./BiDialog.vue"
import { api } from "~/lib/api/client"
import { baseStatusLabels, statusColorHex, useOrderStatuses } from "~/composables/useOrderStatuses"

// Chi tiết case (owner, 2026-10-31: "Lead có thể bấm vào để xem chi tiết, và tất cả đều xem được Lịch sử xử lý"): a
// Power BI style details pane — the row's own fields as the report shows them, then the status steps
// (GET /reconcile/cases/{id}/history, open to everyone who reads Đối soát).
type Step = { at: string; source: "hub" | "partner"; status?: string; biz_status?: string; partner_status?: string; hub_at?: string }
// group: "lead" = khách hàng, "param" = tham số thô của đối tác (owner, 2026-11-13: màn View chưa ổn — thiếu thông
// tin, khó đọc, không có nút sửa). editable: an admin gets "Sửa case" and the Lịch sử sửa tab.
type Field = { label: string; value: string; group?: "lead" | "param" }
const props = defineProps<{ id: string; title: string; fields: Field[]; editable?: boolean; edits?: boolean }>()
const emit = defineEmits<{ close: []; edit: [] }>()
const hist = useQuery({ queryKey: computed(() => ["/api/v1/tenant/reconcile/cases", props.id, "history"]), queryFn: () => api<{ data: Step[] }>(`/api/v1/tenant/reconcile/cases/${props.id}/history`) })
// Lịch sử gán Publisher (owner, 2026-11-01: "cũng không có lịch sử gán gì luôn à?"): each time the case was given or
// moved to a Publisher, with who did it and why (GET /reconcile/cases/{id}/assignments).
type Move = { at: string; from: string; from_code: string; to: string; to_code: string; reason: string; by: string }
const moves = useQuery({ queryKey: computed(() => ["/api/v1/tenant/reconcile/cases", props.id, "assignments"]), queryFn: () => api<{ data: Move[] }>(`/api/v1/tenant/reconcile/cases/${props.id}/assignments`) })
const movesDesc = computed(() => [...(moves.data.value?.data ?? [])].reverse())
// Lịch sử sửa (GET /reconcile/cases/{id}/edits): each hand edit with who, when, why and what changed.
type Edit = { at: string; by: string; note: string; created: boolean; changes: { field: string; from: string; to: string }[] }
const edits = useQuery({ queryKey: computed(() => ["/api/v1/tenant/reconcile/cases", props.id, "edits"]), queryFn: () => api<{ data: Edit[] }>(`/api/v1/tenant/reconcile/cases/${props.id}/edits`), enabled: computed(() => !!props.edits) })
const editList = computed(() => edits.data.value?.data ?? [])
const MONEY_FIELDS = new Set(["Giải ngân", "Hoa hồng đối tác trả"])
const shown = (field: string, v: string) => (!v ? "—" : MONEY_FIELDS.has(field) && /^\d+$/.test(v) ? `${Number(v).toLocaleString("vi-VN")} đ` : v)
const statuses = useOrderStatuses()
const steps = computed(() => [...(hist.data.value?.data ?? [])].sort((a, b) => b.at.localeCompare(a.at)))
// Layout (owner, 2026-11-07: "cái đó hiện thông tin lead như mã đơn này kia thôi. rồi tab là thông tin Publisher nằm
// chung với thanh toán. có thêm 1 tab adv riêng"): on top only the lead itself (order code, project, campaign, dates,
// amount, lead status); tabs: Publisher (the people + commission paid to them), ADV (partner + what it pays us),
// Lịch sử xử lý, Lịch sử gán Publisher. Callers keep passing {label, value}; the group comes from the label.
const PUB_PEOPLE = new Set(["Sale", "Publisher", "TeamLead", "AM"])
const PUB_MONEY = new Set(["Hoa hồng phải chi", "Đã chi", "Chi thành viên", "Tỷ lệ nhận"])
const ADV_INFO = new Set(["Đối tác"])
const ADV_MONEY = new Set(["Phải trả", "Đối tác phải trả", "Đã trả", "Còn lại", "Hệ thống ghi nhận", "Hệ số HH"])
const ADV_STATUS = "Tình trạng thanh toán"
const LEAD_STATUS = "Trạng thái lead"
const by = (set: Set<string>) => props.fields.filter((f) => set.has(f.label))
const pubPeople = computed(() => by(PUB_PEOPLE))
const pubMoney = computed(() => by(PUB_MONEY))
const advInfo = computed(() => by(ADV_INFO))
const advMoney = computed(() => by(ADV_MONEY))
const advStatus = computed(() => props.fields.find((f) => f.label === ADV_STATUS && f.value))
const leadStatus = computed(() => props.fields.find((f) => f.label === LEAD_STATUS && f.value))
const taken = new Set([...PUB_PEOPLE, ...PUB_MONEY, ...ADV_INFO, ...ADV_MONEY, ADV_STATUS, LEAD_STATUS])
const info = computed(() => [{ label: "Mã đơn", value: props.title }, ...props.fields.filter((f) => !taken.has(f.label) && !f.group)])
const leadInfo = computed(() => props.fields.filter((f) => f.group === "lead"))
const params = computed(() => props.fields.filter((f) => f.group === "param"))
type Tab = "pub" | "adv" | "hist" | "moves" | "edits" | "params"
const tabs = computed(() => [
  ...(pubPeople.value.length || pubMoney.value.length ? [{ key: "pub" as Tab, label: "Publisher" }] : []),
  ...(advInfo.value.length || advMoney.value.length || advStatus.value ? [{ key: "adv" as Tab, label: "ADV (đối tác)" }] : []),
  { key: "hist" as Tab, label: "Lịch sử xử lý", count: steps.value.length },
  { key: "moves" as Tab, label: "Lịch sử gán Publisher", count: movesDesc.value.length },
  ...(props.edits ? [{ key: "edits" as Tab, label: "Lịch sử sửa", count: editList.value.length }] : []),
  ...(params.value.length ? [{ key: "params" as Tab, label: "Tham số đối tác", count: params.value.length }] : []),
])
// Opens on the first tab (Thanh toán đối tác when the caller has money fields).
const tab = ref<Tab>(tabs.value[0]!.key)
watch(() => tabs.value.map((t) => t.key).join(), () => { if (!tabs.value.some((t) => t.key === tab.value)) tab.value = tabs.value[0]!.key })
const pick = (k: Tab) => { tab.value = k }
// A long id (no partner order code) is shown short in the title, whole underneath.
const longId = computed(() => /^[0-9a-f-]{32,}$/i.test(props.title))
const shortTitle = computed(() => (longId.value ? props.title.slice(0, 8).toUpperCase() : props.title))
function chipTone(v: string) {
  const t = v.toLocaleLowerCase("vi")
  if (/từ chối|huỷ|hủy|lỗi/.test(t)) return "bad"
  if (/chưa|chờ|một phần|tạm/.test(t)) return "warn"
  if (/đã|duyệt|xong|đủ/.test(t)) return "ok"
  return ""
}
function moneyTone(f: { label: string; value: string }) {
  const zero = !f.value || /^0(\s|$|đ)/.test(f.value.trim())
  if (f.label === "Còn lại" && !zero) return "warn"
  if ((f.label === "Đã trả" || f.label === "Đã chi") && !zero) return "ok"
  return ""
}
const when = (iso: string) => new Date(iso).toLocaleString("vi-VN", { hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit", year: "numeric" })
const name = (s: Step) => statuses.label(s.biz_status) || baseStatusLabels[s.status ?? ""]?.split(" (")[0] || s.status || s.biz_status || "—"
const tone = (s: Step) => statusColorHex[statuses.color(s.biz_status)] || ({ approved: "#107C10", paid: "#107C10", rejected: "#A4262C", cancelled: "#A4262C", hold: "#8764B8" } as Record<string, string>)[s.status ?? ""] || "#605E5C"
</script>

<template>
  <!-- Popup rộng như mọi hộp thoại của app (owner, 2026-11-03: bấm xem thì hiện popup cho gọn, không để khung ở góc). -->
  <BiDialog wide :title="`Chi tiết case ${shortTitle}`" :sub="longId ? `Mã case: ${title}` : ''" @close="emit('close')">
    <div class="cd">
      <section class="cd__head">
        <div v-if="editable" class="cd__bar"><button type="button" class="pay-btn" @click="emit('edit')"><Pencil :size="14" /> Sửa case</button></div>
        <h5 class="cd__h">Thông tin đơn</h5>
        <dl class="cd__info">
          <div v-for="f in info" :key="f.label"><dt>{{ f.label }}</dt><dd :class="{ 'is-empty': !f.value || f.value === '—', 'is-code': f.label === 'Mã đơn' }">{{ f.value && f.value !== "—" ? f.value : "—" }}</dd></div>
          <div v-if="leadStatus"><dt>{{ leadStatus.label }}</dt><dd><span class="cd__chip" :class="`is-${chipTone(leadStatus.value)}`">{{ leadStatus.value }}</span></dd></div>
        </dl>
        <template v-if="leadInfo.length">
          <h5 class="cd__h">Khách hàng</h5>
          <dl class="cd__info">
            <div v-for="f in leadInfo" :key="f.label"><dt>{{ f.label }}</dt><dd :class="{ 'is-empty': !f.value }">{{ f.value || "—" }}</dd></div>
          </dl>
        </template>
      </section>

      <nav class="bi-document-tabs"><button v-for="t in tabs" :key="t.key" type="button" :class="{ 'is-on': tab === t.key }" @click="pick(t.key)">{{ t.label }}<small v-if="t.count">{{ t.count }}</small></button></nav>

      <template v-if="tab === 'pub'">
        <dl v-if="pubPeople.length" class="cd__info cd__info--plain"><div v-for="f in pubPeople" :key="f.label"><dt>{{ f.label }}</dt><dd :class="{ 'is-empty': !f.value || f.value === '—' }">{{ f.value && f.value !== "—" ? f.value : "Chưa có" }}</dd></div></dl>
        <section v-if="pubMoney.length" class="cd__kpis"><article v-for="f in pubMoney" :key="f.label" :class="`is-${moneyTone(f)}`"><span>{{ f.label }}</span><b>{{ f.value || "—" }}</b></article></section>
      </template>

      <template v-else-if="tab === 'adv'">
        <dl class="cd__info cd__info--plain">
          <div v-for="f in advInfo" :key="f.label"><dt>{{ f.label }}</dt><dd>{{ f.value || "—" }}</dd></div>
          <div v-if="advStatus"><dt>{{ advStatus.label }}</dt><dd><span class="cd__chip" :class="`is-${chipTone(advStatus.value)}`">{{ advStatus.value }}</span></dd></div>
        </dl>
        <section v-if="advMoney.length" class="cd__kpis"><article v-for="f in advMoney" :key="f.label" :class="`is-${moneyTone(f)}`"><span>{{ f.label }}</span><b>{{ f.value || "—" }}</b></article></section>
      </template>

      <template v-else-if="tab === 'hist'">
        <p v-if="hist.isError.value" class="bi-notice is-error" role="alert">{{ (hist.error.value as Error).message }}</p>
        <p v-else-if="hist.data.value && !steps.length" class="cd__none">Chưa có bước xử lý nào được ghi.</p>
        <ol v-else class="cd__tl">
          <li v-for="(s, i) in steps" :key="i" :style="{ '--tone': tone(s) }">
            <b>{{ name(s) }}</b>
            <span>{{ when(s.at) }} · {{ s.source === "partner" ? "Đối tác cập nhật" : "HUB ghi nhận" }}</span>
            <code v-if="s.partner_status">mã đối tác: {{ s.partner_status }}</code>
          </li>
        </ol>
      </template>

      <template v-else-if="tab === 'edits'">
        <p v-if="edits.isError.value" class="bi-notice is-error" role="alert">{{ (edits.error.value as Error).message }}</p>
        <p v-else-if="edits.data.value && !editList.length" class="cd__none">Chưa ai sửa case này.</p>
        <ol v-else class="cd__tl">
          <li v-for="(e, i) in editList" :key="i" style="--tone: #CA5010">
            <b>{{ e.created ? "Thêm case thủ công" : "Sửa case" }}</b>
            <span>{{ when(e.at) }} · {{ e.by || "—" }}</span>
            <table v-if="e.changes.length" class="cd__diff"><tbody><tr v-for="(c, j) in e.changes" :key="j"><th>{{ c.field }}</th><td class="is-from">{{ shown(c.field, c.from) }}</td><td class="is-arrow">→</td><td>{{ shown(c.field, c.to) }}</td></tr></tbody></table>
            <p v-if="e.note" class="cd__note">Lý do: {{ e.note }}</p>
          </li>
        </ol>
      </template>

      <template v-else-if="tab === 'params'">
        <dl class="cd__info cd__info--plain cd__info--params"><div v-for="f in params" :key="f.label"><dt>{{ f.label }}</dt><dd>{{ f.value }}</dd></div></dl>
      </template>

      <template v-else>
        <p v-if="moves.data.value && !movesDesc.length" class="cd__none">Chưa gán / gán lại lần nào trên Đối soát.</p>
        <ol v-else class="cd__tl">
          <li v-for="(m, i) in movesDesc" :key="i" style="--tone: #118DFF">
            <b>{{ m.from ? `${m.from} → ${m.to}` : `Gán cho ${m.to}` }}<small v-if="m.to_code"> {{ m.to_code }}</small></b>
            <span>{{ when(m.at) }} · {{ m.by || "—" }}</span>
            <code v-if="m.reason">{{ m.reason }}</code>
          </li>
        </ol>
      </template>
    </div>
  </BiDialog>
</template>

<style scoped>
.cd { display: grid; gap: 14px; font-size: 13px; color: #252423; min-height: 420px; align-content: start; }
.cd__head { display: grid; gap: 12px; padding: 14px 16px; border: 1px solid #E1DFDD; background: #FAF9F8; }
.cd__chips { display: flex; flex-wrap: wrap; gap: 8px; }
.cd__chip { display: inline-flex; align-items: baseline; gap: 6px; padding: 4px 10px; border-radius: 3px; background: #F3F2F1; color: #323130; font-weight: 600; }
.cd__chip small { font-weight: 400; color: #605E5C; }
.cd__chip.is-ok { background: #DFF6DD; color: #107C10; }
.cd__chip.is-warn { background: #FFF4CE; color: #8A5300; }
.cd__chip.is-bad { background: #FDE7E9; color: #A4262C; }
.cd__chip.is-ok small, .cd__chip.is-warn small, .cd__chip.is-bad small { color: inherit; opacity: .75; }
.cd__info { display: grid; grid-template-columns: repeat(auto-fill, minmax(190px, 1fr)); gap: 12px 20px; margin: 0; }
.cd__info div { display: grid; gap: 2px; min-width: 0; }
.cd__info dt { font-size: 12px; color: #605E5C; }
.cd__info dd { margin: 0; font-size: 14px; font-weight: 600; word-break: break-word; }
.cd__info dd.is-empty { font-weight: 400; color: #8A8886; }
.cd__info dd.is-code { font-family: ui-monospace, monospace; font-size: 13px; }
.cd__info--plain { padding: 4px 2px; }
.cd__kpis { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 10px; }
.cd__kpis article { display: flex; flex-direction: column; gap: 4px; padding: 14px 16px; border: 1px solid #E1DFDD; border-top: 3px solid #C8C6C4; background: #fff; }
.cd__kpis article.is-ok { border-top-color: #107C10; }
.cd__kpis article.is-warn { border-top-color: #CA5010; }
.cd__kpis span { font-size: 12px; color: #605E5C; }
.cd__kpis b { font-size: 22px; font-weight: 600; letter-spacing: -.3px; font-variant-numeric: tabular-nums; }
.cd__kpis article.is-warn b { color: #A4400B; }
.cd__kpis article.is-ok b { color: #107C10; }
/* Same tabs as the other Đối soát popups (BiStatements' .bi-document-tabs), kept here so this popup never depends on
   which page loaded first. */
.bi-document-tabs { display: flex; gap: 20px; border-bottom: 1px solid #E1DFDD; }
.bi-document-tabs button { border: 0; background: transparent; border-bottom: 3px solid transparent; padding: 10px 4px; font: inherit; cursor: pointer; color: #252423; }
.bi-document-tabs button.is-on { border-bottom-color: #F2C811; font-weight: 600; }
.bi-document-tabs small { padding: 2px 6px; margin-left: 5px; background: #F3F2F1; color: #605E5C; }
.cd__bar { display: flex; justify-content: flex-end; margin-bottom: -6px; }
.cd__h { margin: 0; font-size: 12px; font-weight: 600; text-transform: uppercase; letter-spacing: .4px; color: #605E5C; }
.cd__info--params dd { font: 12px ui-monospace, monospace; font-weight: 400; }
.cd__diff { justify-self: start; width: auto !important; border-collapse: collapse; font-size: 13px; margin: 4px 0 0; background: transparent !important; }
.cd__diff th, .cd__diff td { border: 0 !important; background: transparent !important; height: auto !important; padding: 2px 10px 2px 0 !important; text-align: left; white-space: normal; }
.cd__diff th { font-weight: 600; color: #323130 !important; min-width: 140px; }
.cd__diff td { color: #252423; }
.cd__diff td.is-arrow { color: #8A8886; }
.cd__note { margin: 2px 0 0; font-size: 13px; color: #323130; }
.cd__diff td.is-from { color: #8A8886; text-decoration: line-through; }
.cd__none { margin: 0; padding: 8px 0; color: #605E5C; }
.cd__tl { list-style: none; margin: 4px 0 0 6px; padding: 0 0 0 16px; border-left: 2px solid #E1DFDD; display: grid; gap: 14px; }
.cd__tl li { position: relative; display: grid; gap: 3px; }
.cd__tl li::before { content: ""; position: absolute; left: -22px; top: 3px; width: 10px; height: 10px; border-radius: 50%; background: var(--tone); box-shadow: 0 0 0 3px #fff; }
.cd__tl b { color: var(--tone); font-weight: 600; }
.cd__tl b small { color: #605E5C; font-weight: 400; }
.cd__tl span { font-size: 12px; color: #605E5C; }
.cd__tl code { justify-self: start; padding: 1px 6px; border-radius: 2px; background: #F3F2F1; color: #605E5C; font: 11px ui-monospace, monospace; }
</style>
