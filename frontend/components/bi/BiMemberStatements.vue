<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Eye, Lock, LockOpen, Mail, Pencil, Plus, RefreshCw } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import BiPager from "./BiPager.vue"
import BiSkeleton from "./BiSkeleton.vue"
import BiDialog from "./BiDialog.vue"
import BiColumns from "./BiColumns.vue"
import { useMyColumns } from "~/composables/useMyColumns"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { day, full, monthLabel } from "~/lib/bi"

// Đối soát nhân sự, laid out like the partner statements (owner, 2026-11-01: "lập đối soát cho nhân sự làm y chang như
// đối tác"): a list of statements (one per person and month), + Tạo đối soát in a dialog (month, then who), a
// statement opens as a document with figures, tabs and the actions at the bottom: Chốt, Mở chốt, Gửi mail — mail goes
// only when pressed. Backend member_statements.go.
type Row = { id: string | null; publisher_id: string; name: string; code: string; email: string; no_tax: boolean; status: "none" | "draft" | "locked"; cases: number; gross: number; tax_bps: number; tax: number; net: number; note: string; locked_at: string | null; sent_at: string | null; sent_to: string; send_count: number; paid_at?: string | null; on_order?: boolean; changed?: boolean; period?: string }
type Case = { conversion_id: string; order: string; campaign_code: string; approved_at: string | null; sale_amount: number; kind: "own" | "share"; amount: number; part1: number; part2: number; due1: string | null; due2: string | null; settled: boolean; rate_mode?: string; rate_value?: number; rate_note?: string; pay?: string; first_bps?: number }
type Step = { at: string; label: string; by: string; detail: string }
const KEY = "/api/v1/tenant/finance/member-statements"
const client = useQueryClient()
const months = Array.from({ length: 13 }, (_, i) => { const d = new Date(); d.setDate(1); d.setMonth(d.getMonth() - i); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}` })
const STATUS: Record<Row["status"], [string, string]> = { none: ["Chưa lập", "s-draft"], draft: ["Nháp", "s-sent"], locked: ["Đã chốt", "s-lock"] }
const pct = (bps: number) => (bps / 100).toLocaleString("vi-VN")
const rate = (n: number, sale: number) => (sale > 0 ? `${((n * 100) / sale).toLocaleString("vi-VN", { maximumFractionDigits: 2 })}%` : "—")
const due = (d: string | null) => (!d ? "" : d.startsWith("2999") ? "chờ chốt đối soát" : day(d))

// ---- list ----
const docs = useQuery({ queryKey: [KEY, "docs"], queryFn: () => api<{ data: { items: Row[]; uat: boolean } }>(`${KEY}/docs`) })
const all = computed(() => docs.data.value?.data.items ?? [])
const uat = computed(() => docs.data.value?.data.uat === true)
const search = ref(""), fPeriod = ref(""), fState = ref("")
const STATES = [{ value: "draft", label: "Nháp" }, { value: "locked", label: "Đã chốt" }, { value: "unsent", label: "Đã chốt, chưa gửi mail" }, { value: "sent", label: "Đã gửi mail" }, { value: "paid", label: "Đã chi" }]
const periods = computed(() => [...new Set(all.value.map((r) => r.period!))])
const shown = computed(() => all.value.filter((r) => (!fPeriod.value || r.period === fPeriod.value) && (!fState.value || (fState.value === "unsent" ? r.status === "locked" && !r.sent_at : fState.value === "sent" ? !!r.sent_at : fState.value === "paid" ? !!r.paid_at : r.status === fState.value)) && `${r.name} ${r.code} ${r.email}`.toLocaleLowerCase("vi").includes(search.value.toLocaleLowerCase("vi"))))
const page = ref(1), size = ref(50), picked = ref<string[]>([])
watch([search, fPeriod, fState, size], () => { page.value = 1; picked.value = [] })
const pageRows = computed(() => shown.value.slice((page.value - 1) * size.value, page.value * size.value))
const totals = computed(() => shown.value.reduce((t, r) => ({ gross: t.gross + r.gross, net: t.net + r.net }), { gross: 0, net: 0 }))
const allPicked = computed(() => pageRows.value.length > 0 && pageRows.value.every((r) => picked.value.includes(r.id!)))
function togglePage() { const ids = pageRows.value.map((r) => r.id!); picked.value = allPicked.value ? picked.value.filter((id) => !ids.includes(id)) : [...new Set([...picked.value, ...ids])] }
const pickedRows = computed(() => all.value.filter((r) => picked.value.includes(r.id!)))

const busy = ref(false)
async function run(fn: () => Promise<void>) { busy.value = true; try { await fn() } catch (e) { toast({ tone: "error", title: errorMessage(e, "Không thực hiện được") }) } finally { busy.value = false } }
const reload = () => client.invalidateQueries({ queryKey: [KEY] })

// ---- Tạo đối soát (dialog: month, then who) ----
const creating = ref(false), newPeriod = ref(months[1]!), chosen = ref<string[]>([])
const candidates = useQuery({ queryKey: computed(() => [KEY, "period", newPeriod.value]), queryFn: () => api<{ data: { items: Row[] } }>(`${KEY}?period=${newPeriod.value}`), enabled: creating })
const cands = computed(() => candidates.data.value?.data.items ?? [])
const makeable = computed(() => cands.value.filter((r) => r.status !== "locked"))
watch(cands, (list) => { chosen.value = list.filter((r) => r.status === "none").map((r) => r.publisher_id) })
const chosenSum = computed(() => cands.value.filter((r) => chosen.value.includes(r.publisher_id)).reduce((t, r) => ({ n: t.n + 1, gross: t.gross + r.gross, net: t.net + r.net }), { n: 0, gross: 0, net: 0 }))
function startCreate() { newPeriod.value = fPeriod.value || months[1]!; creating.value = true }
async function create() {
  await run(async () => {
    const r = await api<{ data: { made: number } }>(KEY, { method: "POST", body: { period: newPeriod.value, publisher_ids: chosen.value } })
    creating.value = false; fPeriod.value = newPeriod.value; await reload()
    toast({ tone: "success", title: `Đã lập ${r.data.made} đối soát ${monthLabel(newPeriod.value)}` })
  })
}

// ---- actions ----
async function lock(ids: string[]) {
  if (!ids.length) return toast({ tone: "error", title: "Không có đối soát nháp nào được chọn" })
  if (!(await askConfirm({ kind: "lock", title: `Chốt ${ids.length} đối soát?`, body: "Sau khi chốt không sửa được thuế và danh sách case; mở chốt phải ghi lý do.", ok: "Chốt" }))) return
  await run(async () => { const r = await api<{ data: { done: number } }>(`${KEY}/lock`, { method: "POST", body: { ids } }); picked.value = []; await reload(); toast({ tone: "success", title: `Đã chốt ${r.data.done} đối soát` }) })
}
async function unlock(ids: string[]) {
  if (!ids.length) return toast({ tone: "error", title: "Không có đối soát đã chốt nào được chọn" })
  const reason = await askText({ kind: "unlock", title: `Mở chốt ${ids.length} đối soát?`, body: "Đối soát về Nháp để sửa rồi chốt lại.", input: { label: "Lý do mở chốt", required: true, multiline: true }, ok: "Mở chốt" })
  if (reason == null) return
  await run(async () => { await api(`${KEY}/unlock`, { method: "POST", body: { ids, reason: reason.trim() } }); await reload(); toast({ tone: "success", title: "Đã mở chốt" }) })
}
async function refreshDraft(r: Row) {
  await run(async () => { await api(KEY, { method: "POST", body: { period: r.period, publisher_ids: [r.publisher_id] } }); await reload(); toast({ tone: "success", title: "Đã cập nhật case trong kỳ" }) })
}
// Gửi mail: only on this press, only locked ones, the dialog shows who gets it.
const sending = ref<Row[]>([])
function startSend(rows: Row[]) {
  const ok = rows.filter((r) => r.status === "locked")
  if (!ok.length) return toast({ tone: "error", title: "Chỉ gửi được đối soát đã chốt" })
  sending.value = ok
}
async function send() {
  await run(async () => {
    const r = await api<{ data: { results: { name: string; ok: boolean; error?: string }[] } }>(`${KEY}/send`, { method: "POST", body: { ids: sending.value.map((t) => t.id) } })
    sending.value = []; picked.value = []; await reload()
    const bad = r.data.results.filter((x) => !x.ok)
    toast({ tone: bad.length ? "error" : "success", title: `Đã gửi ${r.data.results.length - bad.length}/${r.data.results.length} mail${uat.value ? " (UAT, không gửi thật)" : ""}`, description: bad.slice(0, 3).map((x) => `${x.name}: ${x.error}`).join("\n") || undefined })
  })
}

// ---- document ----
const openId = ref(""), tab = ref<"cases" | "tax" | "mail" | "history">("cases")
const detail = useQuery({ queryKey: computed(() => [KEY, "one", openId.value]), queryFn: () => api<{ data: { statement: Row; period: string; cases: Case[]; history: Step[] } }>(`${KEY}/${openId.value}`), enabled: computed(() => !!openId.value) })
const cur = computed(() => detail.data.value?.data)
const doc = computed(() => (cur.value ? { ...cur.value.statement, period: cur.value.period } : null))
const edit = reactive({ tax: "", note: "" })
watch(() => cur.value?.statement, (s) => { if (s) Object.assign(edit, { tax: String(s.tax_bps / 100).replace(".", ","), note: s.note }) }, { immediate: true })
const mailHtml = ref("")
watch(openId, () => { mailHtml.value = ""; tab.value = "cases" })
watch(tab, async (t) => { if (t === "mail" && !mailHtml.value && openId.value) { try { mailHtml.value = (await api<{ data: { html: string } }>(`${KEY}/${openId.value}/mail`)).data.html } catch (e) { toast({ tone: "error", title: errorMessage(e, "Không tải được mail") }) } } })
// Sửa hoa hồng (owner, 2026-11-01: "cho phép sửa luôn trong bảng đối soát … set lại pdv hàng loạt cho chiến dịch đó"):
// a whole campaign of the statement or the chosen cases, % of the order value or đồng per case, with a reason.
const casePick = ref<string[]>([]), rating = ref(false)
const rateForm = reactive({ scope: "campaign", campaign: "", one: "", mode: "percent", value: "", pay: "plan", first: "50", note: "" })
const campaignsIn = computed(() => [...new Set((cur.value?.cases ?? []).map((c) => c.campaign_code))])
const rateTargets = computed(() => (cur.value?.cases ?? []).filter((c) => (rateForm.scope === "campaign" ? c.campaign_code === rateForm.campaign : rateForm.scope === "one" ? c.conversion_id + c.kind === rateForm.one : casePick.value.includes(c.conversion_id + c.kind))))
const rateNum = computed(() => (rateForm.mode === "percent" ? Number(rateForm.value.replace(",", ".")) : Number(rateForm.value.replace(/\D/g, ""))) || 0)
const firstPct = computed(() => Number(rateForm.first.replace(",", ".")) || 0)
// What a case becomes: its commission, then kỳ 1 / kỳ 2 (all at once, kỳ 1 a share, or the plan's split kept in proportion).
function after(c: Case) {
  const amount = rateForm.mode === "percent" ? Math.round((c.sale_amount * rateNum.value) / 100) : rateForm.mode === "fixed" ? rateNum.value : c.amount
  const p1 = rateForm.pay === "full" ? amount : rateForm.pay === "split" ? Math.round((amount * firstPct.value) / 100) : c.amount > 0 ? Math.round((amount * c.part1) / c.amount) : amount
  return { amount, p1, p2: amount - p1 }
}
const rateAfter = computed(() => rateTargets.value.reduce((t, c) => { const a = after(c); return { amount: t.amount + a.amount, p1: t.p1 + a.p1, p2: t.p2 + a.p2 } }, { amount: 0, p1: 0, p2: 0 }))
const rateBefore = computed(() => rateTargets.value.reduce((t, c) => ({ amount: t.amount + c.amount, p1: t.p1 + c.part1, p2: t.p2 + c.part2 }), { amount: 0, p1: 0, p2: 0 }))
function startRate(c?: Case) {
  Object.assign(rateForm, { scope: c ? "one" : casePick.value.length ? "picked" : "campaign", one: c ? c.conversion_id + c.kind : "", campaign: c?.campaign_code || campaignsIn.value[0] || "", mode: c?.rate_mode === "fixed" ? "fixed" : c?.rate_mode === "percent" ? "percent" : c ? "keep" : "percent", value: c?.rate_mode === "percent" ? String((c.rate_value || 0) / 100).replace(".", ",") : c?.rate_mode === "fixed" ? full(c.rate_value || 0) : "", pay: c?.pay || "plan", first: c?.first_bps ? String(c.first_bps / 100).replace(".", ",") : "50", note: c?.rate_note || "" })
  rating.value = true
}
async function saveRate() {
  const value = rateForm.mode === "percent" ? Math.round(rateNum.value * 100) : Math.round(rateNum.value)
  if ((rateForm.mode === "percent" || rateForm.mode === "fixed") && !(value > 0)) return toast({ tone: "error", title: "Nhập mức hoa hồng" })
  if (rateForm.pay === "split" && !(firstPct.value >= 0 && firstPct.value <= 100)) return toast({ tone: "error", title: "Kỳ 1 từ 0 đến 100% hoa hồng" })
  const ids = rateForm.scope === "campaign" ? [] : [...new Set(rateTargets.value.map((c) => c.conversion_id))]
  await run(async () => {
    const r = await api<{ data: { cases: number } }>(`${KEY}/${openId.value}/rates`, { method: "POST", body: { campaign: rateForm.scope === "campaign" ? rateForm.campaign : "", conversion_ids: ids, mode: rateForm.mode, value, pay: rateForm.mode === "reset" || rateForm.pay === "plan" ? "" : rateForm.pay, first_bps: Math.round(firstPct.value * 100), note: rateForm.note.trim() } })
    rating.value = false; casePick.value = []; mailHtml.value = ""; await reload()
    toast({ tone: "success", title: `Đã sửa ${r.data.cases} case` })
  })
}
async function saveTax() {
  const bps = Math.round(Number(edit.tax.replace(",", ".")) * 100)
  if (!(bps >= 0 && bps <= 10000)) return toast({ tone: "error", title: "Thuế TNCN từ 0 đến 100%" })
  await run(async () => { await api(`${KEY}/${openId.value}`, { method: "PUT", body: { tax_bps: bps, note: edit.note } }); mailHtml.value = ""; await reload(); toast({ tone: "success", title: "Đã lưu thuế và ghi chú" }) })
}
// Columns each person picks for themselves (owner, 2026-11-07: "làm tất cả các modules"); checkbox and Sửa cells
// stay fixed outside the chooser.
const listCols = useMyColumns("ds.member_statements", [
  { key: "period", label: "Kỳ" },
  { key: "name", label: "Nhân sự", required: true },
  { key: "cases", label: "Case", cls: "n" },
  { key: "gross", label: "Hoa hồng", cls: "n" },
  { key: "tax", label: "Thuế TNCN", cls: "n" },
  { key: "net", label: "Thực nhận", cls: "n" },
  { key: "status", label: "Trạng thái" },
  { key: "sent", label: "Gửi mail" },
])
const caseCols = useMyColumns("ds.member_statements.cases", [
  { key: "order", label: "Mã đơn", required: true },
  { key: "campaign", label: "Chiến dịch" },
  { key: "approved", label: "Ngày duyệt" },
  { key: "kind", label: "Loại" },
  { key: "sale", label: "Giá trị đơn", cls: "n" },
  { key: "rate", label: "Tỷ lệ nhận", cls: "n" },
  { key: "part1", label: "Kỳ 1 (tuần)", cls: "n" },
  { key: "part2", label: "Kỳ 2 (sau đối soát)", cls: "n" },
  { key: "amount", label: "Hoa hồng", cls: "n", required: true },
])
const candCols = useMyColumns("ds.member_statements.candidates", [
  { key: "name", label: "Nhân sự", required: true },
  { key: "cases", label: "Case", cls: "n" },
  { key: "gross", label: "Hoa hồng", cls: "n" },
  { key: "tax", label: "Thuế", cls: "n" },
  { key: "net", label: "Thực nhận", cls: "n" },
  { key: "state", label: "Hiện tại" },
])
</script>

<template>
  <div class="bi-page">
    <!-- list -->
    <section class="v v-full">
      <header class="v-h">
        <div><h4>Đối soát nhân sự</h4><p class="bi-muted">Mỗi người một bản đối soát mỗi tháng: hoa hồng của mình và phần quản lý, Thuế TNCN, Thực nhận. Tạo → Chốt → đưa vào Lệnh chi để chi tiền. Gửi mail là tuỳ chọn, chỉ gửi khi bấm Gửi mail.</p></div>
        <div class="frm-inline"><BiColumns :cols="listCols" /><button type="button" class="pay-btn" @click="startCreate"><Plus :size="14" /> Tạo đối soát</button></div>
      </header>
      <p v-if="uat" class="bi-notice is-warning">UAT: bấm Gửi mail chỉ ghi nhận để thử, không gửi email thật cho nhân sự.</p>
      <div class="bi-document-filters">
        <input v-model="search" type="search" placeholder="Tìm tên, mã, email" aria-label="Tìm nhân sự" />
        <BiSelect v-model="fPeriod" label="Kỳ" clearable placeholder="Mọi kỳ" :options="periods.map((m) => ({ value: m, label: monthLabel(m) }))" />
        <BiSelect v-model="fState" label="Trạng thái" clearable placeholder="Mọi trạng thái" :options="STATES" />
        <span class="bi-muted">{{ shown.length }} đối soát · hoa hồng {{ full(totals.gross) }} đ · thực nhận {{ full(totals.net) }} đ</span>
      </div>
      <div v-if="picked.length" class="bi-assign">
        <span><b>{{ picked.length }}</b> đối soát được chọn</span>
        <button type="button" class="ghost-btn" :disabled="busy" @click="lock(pickedRows.filter((r) => r.status === 'draft').map((r) => r.id!))"><Lock :size="14" /> Chốt</button>
        <button type="button" class="ghost-btn" :disabled="busy" @click="unlock(pickedRows.filter((r) => r.status === 'locked' && !r.paid_at && !r.on_order).map((r) => r.id!))"><LockOpen :size="14" /> Mở chốt</button>
        <button type="button" class="pay-btn" :disabled="busy" @click="startSend(pickedRows)"><Mail :size="14" /> Gửi mail</button>
      </div>
      <BiSkeleton v-if="docs.isPending.value" kind="table" />
      <p v-else-if="docs.isError.value" class="bi-notice is-error" role="alert">{{ (docs.error.value as Error).message }}</p>
      <template v-else>
        <div class="v-scroll v-scroll--tall">
          <table class="v-table v-table--sticky">
            <thead><tr><th><input type="checkbox" aria-label="Chọn cả trang" :checked="allPicked" @change="togglePage" /></th><th v-for="c in listCols.shown" :key="c.key" :class="c.cls">{{ c.label }}</th></tr></thead>
            <tbody>
              <tr v-for="r in pageRows" :key="r.id!" class="row-click" tabindex="0" @click="openId = r.id!" @keydown.enter="openId = r.id!">
                <td @click.stop><input v-model="picked" type="checkbox" :value="r.id" :aria-label="`Chọn ${r.name}`" /></td>
                <template v-for="c in listCols.shown" :key="c.key">
                  <td v-if="c.key === 'period'">{{ monthLabel(r.period!) }}</td>
                  <td v-else-if="c.key === 'name'"><b>{{ r.name }}</b> <small class="bi-muted">{{ r.code }}</small><small class="ms-mail">{{ r.email }}</small></td>
                  <td v-else-if="c.key === 'cases'" class="n">{{ r.cases }}</td>
                  <td v-else-if="c.key === 'gross'" class="n">{{ full(r.gross) }}</td>
                  <td v-else-if="c.key === 'tax'" class="n">{{ full(r.tax) }} <small class="bi-muted">({{ pct(r.tax_bps) }}%)</small></td>
                  <td v-else-if="c.key === 'net'" class="n"><b>{{ full(r.net) }}</b></td>
                  <td v-else-if="c.key === 'status'"><span class="st" :class="STATUS[r.status][1]">{{ STATUS[r.status][0] }}</span><span v-if="r.paid_at" class="st s-ok" style="margin-left: 4px">Đã chi</span><span v-else-if="r.on_order" class="st s-sent" style="margin-left: 4px">Trong lệnh chi</span></td>
                  <td v-else-if="c.key === 'sent'"><template v-if="r.sent_at">{{ day(r.sent_at) }}<small v-if="r.send_count > 1" class="bi-muted"> · {{ r.send_count }} lần</small></template><span v-else class="bi-muted">Chưa gửi</span></td>
                </template>
              </tr>
              <tr v-if="!pageRows.length"><td :colspan="listCols.colspan(1)" class="v-empty">Chưa có đối soát nào. Bấm “Tạo đối soát”.</td></tr>
            </tbody>
          </table>
        </div>
        <BiPager v-model:page="page" v-model:size="size" :total="shown.length" label="đối soát" />
      </template>
    </section>

    <!-- document: popup (owner, 2026-11-03: bấm xem thì hiện popup cho gọn, danh sách vẫn ở nền) -->
    <BiDialog v-if="openId" wide :title="`${doc?.name || '…'} / ${doc ? monthLabel(doc.period!) : ''}`" :sub="doc ? `${doc.code} · ${doc.email || 'chưa có email'}` : ''" @close="openId = ''">
      <p v-if="doc" style="margin: 0 0 8px"><span class="st" :class="STATUS[doc.status][1]">{{ STATUS[doc.status][0] }}</span><span v-if="doc.paid_at" class="st s-ok" style="margin-left: 4px">Đã chi {{ day(doc.paid_at) }}</span><span v-else-if="doc.on_order" class="st s-sent" style="margin-left: 4px">Đang trong lệnh chi</span></p>
      <div class="frm-inline" style="margin-bottom: 8px"><button v-if="doc?.status === 'draft'" type="button" class="ghost-btn" :disabled="busy" @click="refreshDraft(doc!)"><RefreshCw :size="14" /> Cập nhật case trong kỳ</button><button v-if="doc?.status === 'draft'" type="button" class="pay-btn" :disabled="busy" @click="startRate()"><Pencil :size="14" /> Sửa hoa hồng{{ casePick.length ? ` (${casePick.length} case)` : "" }}</button><button type="button" class="link-btn" @click="tab = 'mail'"><Eye :size="14" /> Xem mail</button></div>
      <BiSkeleton v-if="detail.isPending.value" kind="report" />
      <template v-else-if="cur && doc">
        <div class="ms-totals">
          <article><span>Case trong kỳ</span><b>{{ doc.cases }}</b></article>
          <article><span>Hoa hồng</span><b>{{ full(doc.gross) }} đ</b></article>
          <article><span>Thuế TNCN {{ pct(doc.tax_bps) }}%</span><b>{{ full(doc.tax) }} đ</b></article>
          <article><span>Thực nhận</span><b>{{ full(doc.net) }} đ</b></article>
          <article><span>Gửi mail</span><b>{{ doc.sent_at ? day(doc.sent_at) : "Chưa gửi" }}</b><small v-if="doc.sent_at">tới {{ doc.sent_to }}<template v-if="doc.send_count > 1"> · {{ doc.send_count }} lần</template></small></article>
        </div>
        <nav class="bi-document-tabs"><button type="button" :class="{ 'is-on': tab === 'cases' }" @click="tab = 'cases'">Danh sách case <small>{{ cur.cases.length }}</small></button><button type="button" :class="{ 'is-on': tab === 'tax' }" @click="tab = 'tax'">Thuế & ghi chú</button><button type="button" :class="{ 'is-on': tab === 'mail' }" @click="tab = 'mail'">Mail gửi nhân sự</button><button type="button" :class="{ 'is-on': tab === 'history' }" @click="tab = 'history'">Lịch sử xử lý</button></nav>
        <template v-if="tab === 'cases'">
        <div class="ms-colbar"><BiColumns :cols="caseCols" /></div>
        <div class="v-scroll v-scroll--tall">
          <table class="v-table v-table--sticky">
            <thead><tr><th v-if="doc.status === 'draft'" /><th v-for="k in caseCols.shown" :key="k.key" :class="k.cls">{{ k.label }}</th><th v-if="doc.status === 'draft'" /></tr></thead>
            <tbody>
              <tr v-for="c in cur.cases" :key="c.conversion_id + c.kind">
                <td v-if="doc.status === 'draft'"><input v-model="casePick" type="checkbox" :value="c.conversion_id + c.kind" :aria-label="`Chọn ${c.order}`" /></td>
                <template v-for="k in caseCols.shown" :key="k.key">
                  <td v-if="k.key === 'order'">{{ c.order || c.conversion_id.slice(0, 8) }}<span v-if="c.rate_mode" class="ms-hand" :title="c.rate_note || ''">Sửa tay{{ c.pay === "full" ? " · chi đủ" : c.pay === "split" ? ` · kỳ 1 ${(c.first_bps || 0) / 100}%` : "" }}</span><span v-else-if="c.settled" class="ms-paid">Đã chi</span></td>
                  <td v-else-if="k.key === 'campaign'">{{ c.campaign_code }}</td>
                  <td v-else-if="k.key === 'approved'">{{ c.approved_at ? day(c.approved_at) : "—" }}</td>
                  <td v-else-if="k.key === 'kind'">{{ c.kind === "share" ? "Quản lý" : "Của mình" }}</td>
                  <td v-else-if="k.key === 'sale'" class="n">{{ full(c.sale_amount) }}</td>
                  <td v-else-if="k.key === 'rate'" class="n">{{ rate(c.amount, c.sale_amount) }}</td>
                  <td v-else-if="k.key === 'part1'" class="n">{{ c.part1 ? full(c.part1) : "—" }}<small v-if="c.due1" class="ms-due">{{ due(c.due1) }}</small></td>
                  <td v-else-if="k.key === 'part2'" class="n">{{ c.part2 ? full(c.part2) : "—" }}<small v-if="c.part2 && c.due2" class="ms-due">{{ due(c.due2) }}</small></td>
                  <td v-else-if="k.key === 'amount'" class="n"><b>{{ full(c.amount) }}</b></td>
                </template>
                <td v-if="doc.status === 'draft'"><button type="button" class="link-btn" @click="startRate(c)">Sửa</button></td>
              </tr>
              <tr v-if="!cur.cases.length"><td :colspan="caseCols.colspan(doc.status === 'draft' ? 2 : 0)" class="v-empty">Không có case.</td></tr>
            </tbody>
            <tfoot><tr>
              <td v-if="doc.status === 'draft'" />
              <template v-for="k in caseCols.shown" :key="k.key">
                <td v-if="k.key === 'amount'" class="n">{{ full(doc.gross) }}</td>
                <td v-else-if="k.key === caseCols.shown.find((x) => x.key !== 'amount')?.key">Tổng</td>
                <td v-else :class="k.cls" />
              </template>
              <td v-if="doc.status === 'draft'" />
            </tr></tfoot>
          </table>
        </div>
        </template>
        <div v-else-if="tab === 'tax'" class="ms-tax">
          <fieldset :disabled="busy || doc.status !== 'draft'" class="frm"><label>Thuế TNCN (%)<input v-model="edit.tax" inputmode="decimal" /></label><label class="wide2">Ghi chú gửi kèm mail<input v-model="edit.note" maxlength="1000" placeholder="Hiện trong mail gửi nhân sự" /></label></fieldset>
          <p class="bi-muted">Mặc định 10%; người được đánh dấu “Không trừ thuế TNCN” là 0%. {{ doc.status !== "draft" ? "Đã chốt: mở chốt để sửa." : "" }}</p>
        </div>
        <div v-else-if="tab === 'mail'"><iframe v-if="mailHtml" class="ms-preview" :srcdoc="mailHtml" title="Mail gửi nhân sự" sandbox="" /><BiSkeleton v-else kind="report" /></div>
        <ol v-else class="bi-timeline"><li v-for="(h, i) in [...cur.history].reverse()" :key="i"><time>{{ new Date(h.at).toLocaleString("vi-VN") }}</time><div><b>{{ h.label }}</b> · {{ h.by || "Hệ thống" }}<p v-if="h.detail" class="bi-muted">{{ h.detail }}</p></div></li><li v-if="!cur.history.length" class="bi-muted">Chưa có.</li></ol>
        <footer class="bi-document-actions">
          <span class="bi-muted">{{ doc.locked_at ? "Chốt " + new Date(doc.locked_at).toLocaleString("vi-VN") : "" }}</span>
          <div>
            <button v-if="tab === 'tax' && doc.status === 'draft'" type="button" class="ghost-btn" :disabled="busy" @click="saveTax">Lưu thuế & ghi chú</button>
            <button v-if="doc.status === 'draft'" type="button" class="pay-btn" :disabled="busy || !doc.cases" @click="lock([doc.id!])"><Lock :size="14" /> Chốt đối soát</button>
            <template v-else><button v-if="!doc.paid_at && !doc.on_order" type="button" class="ghost-btn" :disabled="busy" @click="unlock([doc.id!])"><LockOpen :size="14" /> Mở chốt</button><button type="button" class="pay-btn" :disabled="busy" @click="startSend([doc])"><Mail :size="14" /> {{ doc.sent_at ? "Gửi lại mail" : "Gửi mail" }}</button></template>
          </div>
        </footer>
      </template>
    </BiDialog>

    <BiDialog v-if="rating && doc" :title="`Sửa hoa hồng: ${doc.name} · ${monthLabel(doc.period!)}`" sub="Đặt lại mức hoa hồng ngay trong đối soát này (không phụ thuộc HUB hay trạng thái đã chi). Giữ nguyên khi bấm Cập nhật case trong kỳ; ghi vào Lịch sử xử lý." :busy="busy" @close="rating = false">
      <div class="frm ms-rate">
        <label>Áp dụng cho<BiSelect v-model="rateForm.scope" label="Áp dụng cho" :options="[...(rateForm.one ? [{ value: 'one', label: 'Case này' }] : []), { value: 'campaign', label: 'Cả chiến dịch trong đối soát' }, ...(casePick.length ? [{ value: 'picked', label: `${casePick.length} case đã chọn` }] : [])]" /></label>
        <label v-if="rateForm.scope === 'campaign'">Chiến dịch<BiSelect v-model="rateForm.campaign" label="Chiến dịch" :options="campaignsIn.map((c) => ({ value: c, label: c }))" /></label>
        <label v-else-if="rateForm.scope === 'one'">Case<input :value="rateTargets[0]?.order || ''" disabled /></label>
        <label>Hoa hồng<BiSelect v-model="rateForm.mode" label="Hoa hồng" :options="[{ value: 'keep', label: 'Giữ theo bảng Khoán' }, { value: 'percent', label: '% giá trị đơn' }, { value: 'fixed', label: 'Số tiền mỗi case (đ)' }, { value: 'reset', label: 'Bỏ sửa tay (về bảng Khoán, lịch chi)' }]" /></label>
        <label v-if="rateForm.mode === 'percent' || rateForm.mode === 'fixed'">{{ rateForm.mode === "percent" ? "Mức (% giá trị đơn)" : "Số tiền mỗi case (đ)" }}<input v-model="rateForm.value" :inputmode="rateForm.mode === 'percent' ? 'decimal' : 'numeric'" :placeholder="rateForm.mode === 'percent' ? 'VD: 2,5' : 'VD: 220.000'" /></label>
        <template v-if="rateForm.mode !== 'reset'">
          <label>Cách chi<BiSelect v-model="rateForm.pay" label="Cách chi" :options="[{ value: 'plan', label: 'Theo lịch chi của chiến dịch' }, { value: 'full', label: 'Chi đủ một lần' }, { value: 'split', label: 'Chia: kỳ 1 (tuần) + còn lại sau đối soát' }]" /></label>
          <label v-if="rateForm.pay === 'split'">Kỳ 1 (% hoa hồng của case)<input v-model="rateForm.first" inputmode="decimal" placeholder="VD: 50" /></label>
        </template>
        <label class="wide">Lý do<input v-model="rateForm.note" maxlength="500" placeholder="VD: PDV SFINANCE tháng 8 theo khoán 2,5%" /></label>
      </div>
      <table class="v-table ms-rate-prev"><thead><tr><th /><th class="n">Hoa hồng</th><th class="n">Kỳ 1 (tuần)</th><th class="n">Kỳ 2 (sau đối soát)</th></tr></thead>
        <tbody><tr><td>Hiện tại · {{ rateTargets.length }} case</td><td class="n">{{ full(rateBefore.amount) }}</td><td class="n">{{ full(rateBefore.p1) }}</td><td class="n">{{ full(rateBefore.p2) }}</td></tr>
          <tr v-if="rateForm.mode !== 'reset'"><td><b>Sau khi sửa</b></td><td class="n"><b>{{ full(rateAfter.amount) }}</b></td><td class="n"><b>{{ full(rateAfter.p1) }}</b></td><td class="n"><b>{{ full(rateAfter.p2) }}</b></td></tr>
          <tr v-else><td colspan="4" class="bi-muted">Các case này về lại mức bảng Khoán và lịch chi của chiến dịch.</td></tr></tbody></table>
      <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="rating = false">Hủy</button><button type="button" class="pay-btn" :disabled="busy || !rateTargets.length" @click="saveRate">{{ rateForm.mode === "reset" ? "Bỏ sửa tay" : `Lưu ${rateTargets.length} case` }}</button></template>
    </BiDialog>

    <BiDialog v-if="creating" wide title="Tạo đối soát nhân sự" sub="Chọn kỳ, rồi chọn người lập đối soát. Mỗi người một bản nháp: hoa hồng của mình và phần quản lý, Thuế TNCN 10% (người không trừ thuế 0%), Thực nhận. Chưa gửi mail nào." :busy="busy" @close="creating = false">
      <div class="frm ms-new"><label>Kỳ đối soát *<BiSelect v-model="newPeriod" label="Kỳ đối soát" :options="months.map((m) => ({ value: m, label: monthLabel(m) }))" /></label></div>
      <BiSkeleton v-if="candidates.isPending.value" kind="table" />
      <template v-else>
        <p class="bi-muted">{{ cands.length }} người có hoa hồng trong kỳ · đã chọn {{ chosenSum.n }} · hoa hồng {{ full(chosenSum.gross) }} đ · thực nhận {{ full(chosenSum.net) }} đ</p>
        <div class="ms-colbar"><BiColumns :cols="candCols" /></div>
        <div class="ms-cands">
          <table class="v-table v-table--sticky">
            <thead><tr><th><input type="checkbox" aria-label="Chọn tất cả" :checked="!!makeable.length && makeable.every((r) => chosen.includes(r.publisher_id))" @change="chosen = makeable.every((r) => chosen.includes(r.publisher_id)) ? [] : makeable.map((r) => r.publisher_id)" /></th><th v-for="k in candCols.shown" :key="k.key" :class="k.cls">{{ k.label }}</th></tr></thead>
            <tbody>
              <tr v-for="r in cands" :key="r.publisher_id" :class="{ dim: r.status === 'locked' }">
                <td><input v-if="r.status !== 'locked'" v-model="chosen" type="checkbox" :value="r.publisher_id" :aria-label="`Chọn ${r.name}`" /></td>
                <template v-for="k in candCols.shown" :key="k.key">
                  <td v-if="k.key === 'name'"><b>{{ r.name }}</b> <small class="bi-muted">{{ r.code }}</small></td>
                  <td v-else-if="k.key === 'cases'" class="n">{{ r.cases }}</td>
                  <td v-else-if="k.key === 'gross'" class="n">{{ full(r.gross) }}</td>
                  <td v-else-if="k.key === 'tax'" class="n">{{ r.no_tax ? "Không trừ" : pct(r.tax_bps) + "%" }}</td>
                  <td v-else-if="k.key === 'net'" class="n">{{ full(r.net) }}</td>
                  <td v-else-if="k.key === 'state'"><span class="st" :class="STATUS[r.status][1]">{{ r.status === "draft" ? "Nháp (cập nhật)" : r.status === "locked" ? "Đã chốt (giữ nguyên)" : "Chưa lập" }}</span></td>
                </template>
              </tr>
              <tr v-if="!cands.length"><td :colspan="candCols.colspan(1)" class="v-empty">Không ai có hoa hồng trong kỳ này.</td></tr></tbody></table>
        </div>
      </template>
      <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="creating = false">Hủy</button><button type="button" class="pay-btn" :disabled="busy || !chosen.length" @click="create">Tạo {{ chosen.length }} đối soát {{ monthLabel(newPeriod) }}</button></template>
    </BiDialog>

    <BiDialog v-if="sending.length" :title="`Gửi mail đối soát cho ${sending.length} người`" :sub="uat ? 'UAT: chỉ ghi nhận để thử, không gửi email thật.' : 'Mail gửi tới email của từng người, nội dung như tab Mail gửi nhân sự.'" :busy="busy" @close="sending = []">
      <ul class="ms-to"><li v-for="r in sending.slice(0, 30)" :key="r.id!"><b>{{ r.name }}</b> <span class="bi-muted">{{ r.email || "chưa có email" }} · {{ monthLabel(r.period || doc?.period || "") }} · {{ full(r.net) }} đ</span><small v-if="r.sent_at" class="ms-again">gửi lại</small></li><li v-if="sending.length > 30" class="bi-muted">… và {{ sending.length - 30 }} người khác</li></ul>
      <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="sending = []">Hủy</button><button type="button" class="pay-btn" :disabled="busy" @click="send"><Mail :size="14" /> Gửi {{ sending.length }} mail</button></template>
    </BiDialog>
  </div>
</template>

<style scoped>
.ms-mail { display: block; color: #605E5C; font-size: 11px; }
.ms-h2 { margin: 8px 0; font-size: 21px; font-weight: 600; color: #252423 !important; }
.ms-totals { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 12px; padding: 12px 0; }
.ms-totals article { display: grid; gap: 8px; padding: 14px 16px; border: 1px solid #e1dfdd; }
.ms-totals span { font-size: 11px; color: #605e5c; } .ms-totals b { font-size: 22px; font-weight: 600; } .ms-totals small { font-size: 11px; color: #605e5c; }
.ms-due { display: block; color: #605e5c; font-size: 11px; }
.ms-hand { margin-left: 6px; padding: 0 5px; border-radius: 2px; background: #FFF4CE; color: #8A6100; font-size: 11px; }
.ms-rate-prev { margin-top: 12px; }
.ms-colbar { display: flex; justify-content: flex-end; margin: 4px 0; }
.ms-rate { grid-template-columns: 1fr 1fr !important; } .ms-rate label.wide { grid-column: 1 / -1; }
.ms-prev { list-style: none; margin: 12px 0 0; padding: 0; border: 1px solid #e1dfdd; } .ms-prev li { display: flex; justify-content: space-between; padding: 8px 12px; border-bottom: 1px solid #f3f2f1; font-size: 13px; } .ms-prev li:last-child { border-bottom: 0; }
.ms-paid { margin-left: 6px; padding: 0 5px; border-radius: 2px; background: #DFF6DD; color: #107C10; font-size: 11px; }
.ms-tax .frm { grid-template-columns: 200px 1fr !important; margin: 12px 0; }
.ms-preview { width: 100%; height: 640px; border: 1px solid #e1dfdd; margin-top: 12px; }
.ms-new { grid-template-columns: 260px !important; }
.ms-cands { max-height: 420px; overflow: auto; border: 1px solid #edebe9; }
.ms-cands tr.dim td { color: #a19f9d; }
.ms-to { list-style: none; margin: 0; padding: 0; max-height: 360px; overflow: auto; }
.ms-to li { padding: 6px 0; border-bottom: 1px solid #f3f2f1; font-size: 13px; }
.ms-again { margin-left: 6px; padding: 0 5px; background: #FFF4CE; color: #8A6100; border-radius: 2px; font-size: 11px; }
</style>
