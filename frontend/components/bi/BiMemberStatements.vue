<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Lock, LockOpen, Mail, Plus, RefreshCw, X } from "lucide-vue-next"
import BiSelect from "./BiSelect.vue"
import BiPager from "./BiPager.vue"
import BiSkeleton from "./BiSkeleton.vue"
import BiDialog from "./BiDialog.vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { day, full, monthLabel } from "~/lib/bi"

// Đối soát thành viên (owner, 2026-11-01: "phần chi cho cá nhân … lập đối soát xong chốt gửi mail cho nhân sự, nhưng t
// chọn gửi nha chứ k auto nào t bấm mới được gửi"): one statement per member and month, made, locked, then e-mailed
// only from the Gửi mail button. Backend member_statements.go.
type Row = { id: string | null; publisher_id: string; name: string; code: string; email: string; no_tax: boolean; status: "none" | "draft" | "locked"; cases: number; gross: number; tax_bps: number; tax: number; net: number; note: string; locked_at: string | null; sent_at: string | null; sent_to: string; send_count: number; changed: boolean }
type Case = { conversion_id: string; order: string; campaign_code: string; approved_at: string | null; sale_amount: number; kind: "own" | "share"; amount: number; part1: number; part2: number; due1: string | null; due2: string | null; settled: boolean }
// Tỷ lệ nhận = hoa hồng ÷ giá trị đơn; Kỳ 2 dated 2999-12-31 waits for the month's statement (payout_plan_setting.go).
const rate = (n: number, sale: number) => (sale > 0 ? `${((n * 100) / sale).toLocaleString("vi-VN", { maximumFractionDigits: 2 })}%` : "—")
const due = (d: string | null) => (!d ? "" : d.startsWith("2999") ? "chờ chốt đối soát" : day(d))
type Step = { at: string; label: string; by: string; detail: string }

const client = useQueryClient()
const months = Array.from({ length: 13 }, (_, i) => { const d = new Date(); d.setDate(1); d.setMonth(d.getMonth() - i); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}` })
const period = ref(months[1]!)
const KEY = "/api/v1/tenant/finance/member-statements"
const list = useQuery({ queryKey: computed(() => [KEY, period.value]), queryFn: () => api<{ data: { items: Row[]; uat: boolean } }>(`${KEY}?period=${period.value}`) })
const rows = computed(() => list.data.value?.data.items ?? [])
const uat = computed(() => list.data.value?.data.uat === true)
const search = ref(""), state = ref("")
const STATES = [{ value: "none", label: "Chưa lập" }, { value: "draft", label: "Nháp" }, { value: "locked", label: "Đã chốt" }, { value: "unsent", label: "Đã chốt, chưa gửi" }, { value: "sent", label: "Đã gửi mail" }]
const shown = computed(() => rows.value.filter((r) => (!state.value || (state.value === "unsent" ? r.status === "locked" && !r.sent_at : state.value === "sent" ? !!r.sent_at : r.status === state.value)) && `${r.name} ${r.code} ${r.email}`.toLocaleLowerCase("vi").includes(search.value.toLocaleLowerCase("vi"))))
const page = ref(1), size = ref(50)
watch([period, search, state], () => { page.value = 1; picked.value = [] })
const pageRows = computed(() => shown.value.slice((page.value - 1) * size.value, page.value * size.value))
const totals = computed(() => shown.value.reduce((t, r) => ({ cases: t.cases + r.cases, gross: t.gross + r.gross, tax: t.tax + r.tax, net: t.net + r.net }), { cases: 0, gross: 0, tax: 0, net: 0 }))
const STATUS: Record<Row["status"], [string, string]> = { none: ["Chưa lập", "s-draft"], draft: ["Nháp", "s-sent"], locked: ["Đã chốt", "s-lock"] }
const pct = (bps: number) => (bps / 100).toLocaleString("vi-VN")

const picked = ref<string[]>([])
const pickable = computed(() => pageRows.value.filter((r) => r.id).map((r) => r.id!))
const allPicked = computed(() => pickable.value.length > 0 && pickable.value.every((id) => picked.value.includes(id)))
function togglePage() { picked.value = allPicked.value ? picked.value.filter((id) => !pickable.value.includes(id)) : [...new Set([...picked.value, ...pickable.value])] }
const pickedRows = computed(() => rows.value.filter((r) => r.id && picked.value.includes(r.id)))

const busy = ref(false)
async function run(fn: () => Promise<void>) { busy.value = true; try { await fn() } catch (e) { toast({ tone: "error", title: errorMessage(e, "Không thực hiện được") }) } finally { busy.value = false } }
const reload = () => Promise.all([client.invalidateQueries({ queryKey: [KEY] })])
// Lập đối soát in a dialog (owner, 2026-11-01: "bấm tạo mới ra chọn kỳ này kia chứ, hộp thoại popup rõ ràng").
const creating = ref(false), newPeriod = ref(months[1]!)
const newPreview = useQuery({ queryKey: computed(() => [KEY, newPeriod.value]), queryFn: () => api<{ data: { items: Row[]; uat: boolean } }>(`${KEY}?period=${newPeriod.value}`), enabled: creating })
const previewSum = computed(() => { const it = newPreview.data.value?.data.items ?? []; return { people: it.length, fresh: it.filter((r) => r.status === "none").length, drafts: it.filter((r) => r.status === "draft").length, locked: it.filter((r) => r.status === "locked").length, gross: it.reduce((t, r) => t + r.gross, 0) } })
async function createPeriod() {
  await run(async () => { const r = await api<{ data: { made: number } }>(KEY, { method: "POST", body: { period: newPeriod.value, publisher_ids: [] } }); period.value = newPeriod.value; creating.value = false; await reload(); toast({ tone: "success", title: `Đã lập / cập nhật ${r.data.made} đối soát ${monthLabel(newPeriod.value)}` }) })
}
async function make(onlyIds?: string[]) {
  const pubs = onlyIds ? rows.value.filter((r) => r.id && onlyIds.includes(r.id)).map((r) => r.publisher_id) : []
  if (!(await askConfirm({ kind: "create", title: `Lập đối soát thành viên ${monthLabel(period.value)}?`, body: onlyIds ? `Cập nhật ${pubs.length} đối soát nháp theo dữ liệu hiện tại.` : "Lập hoặc cập nhật bản nháp cho mọi thành viên có hoa hồng trong kỳ. Bản đã chốt giữ nguyên.", ok: "Lập đối soát" }))) return
  await run(async () => { const r = await api<{ data: { made: number } }>(KEY, { method: "POST", body: { period: period.value, publisher_ids: pubs } }); await reload(); toast({ tone: "success", title: `Đã lập / cập nhật ${r.data.made} đối soát` }) })
}
async function lock(ids: string[]) {
  if (!(await askConfirm({ kind: "lock", title: `Chốt ${ids.length} đối soát?`, body: "Sau khi chốt không sửa được thuế và danh sách case; mở chốt phải ghi lý do.", ok: "Chốt" }))) return
  await run(async () => { const r = await api<{ data: { done: number } }>(`${KEY}/lock`, { method: "POST", body: { ids } }); await reload(); await refreshDetail(); toast({ tone: "success", title: `Đã chốt ${r.data.done} đối soát` }) })
}
async function unlock(ids: string[]) {
  const reason = await askText({ kind: "unlock", title: `Mở chốt ${ids.length} đối soát?`, body: "Đối soát về Nháp để sửa rồi chốt lại.", input: { label: "Lý do mở chốt", required: true, multiline: true }, ok: "Mở chốt" })
  if (reason == null) return
  await run(async () => { await api(`${KEY}/unlock`, { method: "POST", body: { ids, reason: reason.trim() } }); await reload(); await refreshDetail(); toast({ tone: "success", title: "Đã mở chốt" }) })
}
// Only on this press, only locked statements; the person sees exactly who gets it first.
async function send(ids: string[]) {
  const targets = rows.value.filter((r) => r.id && ids.includes(r.id) && r.status === "locked")
  if (!targets.length) return toast({ tone: "error", title: "Chỉ gửi được đối soát đã chốt" })
  const again = targets.filter((r) => r.sent_at).length
  const names = targets.slice(0, 6).map((r) => `${r.name} <${r.email}>`).join("\n") + (targets.length > 6 ? `\n… và ${targets.length - 6} người khác` : "")
  if (!(await askConfirm({ kind: "send", title: `Gửi mail đối soát cho ${targets.length} người?`, body: `${names}${again ? `\n\n${again} người đã được gửi trước đó, sẽ gửi lại.` : ""}${uat.value ? "\n\nUAT: không gửi email thật, chỉ ghi nhận để thử." : ""}`, ok: "Gửi mail" }))) return
  await run(async () => {
    const r = await api<{ data: { results: { name: string; ok: boolean; error?: string }[] } }>(`${KEY}/send`, { method: "POST", body: { ids: targets.map((t) => t.id) } })
    await reload(); await refreshDetail()
    const bad = r.data.results.filter((x) => !x.ok)
    toast({ tone: bad.length ? "error" : "success", title: `Đã gửi ${r.data.results.length - bad.length}/${r.data.results.length} mail${uat.value ? " (UAT, không gửi thật)" : ""}`, description: bad.slice(0, 3).map((x) => `${x.name}: ${x.error}`).join("\n") || undefined })
  })
}

// Detail
const openId = ref("")
const detail = useQuery({ queryKey: computed(() => [KEY, "one", openId.value]), queryFn: () => api<{ data: { statement: Row; period: string; cases: Case[]; history: Step[] } }>(`${KEY}/${openId.value}`), enabled: computed(() => !!openId.value) })
const cur = computed(() => detail.data.value?.data)
const refreshDetail = async () => { if (openId.value) await client.invalidateQueries({ queryKey: [KEY, "one", openId.value] }) }
const edit = reactive({ tax: "", note: "" })
watch(() => cur.value?.statement, (s) => { if (s) Object.assign(edit, { tax: String(s.tax_bps / 100).replace(".", ","), note: s.note }) }, { immediate: true })
async function saveEdit() {
  const bps = Math.round(Number(edit.tax.replace(",", ".")) * 100)
  if (!(bps >= 0 && bps <= 10000)) return toast({ tone: "error", title: "Thuế TNCN từ 0 đến 100%" })
  await run(async () => { await api(`${KEY}/${openId.value}`, { method: "PUT", body: { tax_bps: bps, note: edit.note } }); await reload(); await refreshDetail(); toast({ tone: "success", title: "Đã lưu" }) })
}
const previewHtml = ref("")
async function preview() { await run(async () => { const r = await api<{ data: { html: string } }>(`${KEY}/${openId.value}/mail`); previewHtml.value = r.data.html }) }
function open(r: Row) { if (r.id) { openId.value = r.id; previewHtml.value = "" } }
</script>

<template>
  <div class="bi-page">
    <section class="v v-full">
      <header class="v-h">
        <div><h4>Đối soát thành viên · {{ monthLabel(period) }}</h4><p class="bi-muted">Hoa hồng từng người trong kỳ (cả phần quản lý), Thuế TNCN và Thực nhận. Lập → Chốt → bấm Gửi mail mới gửi, không tự gửi.</p></div>
        <div class="frm-inline">
          <BiSelect v-model="period" label="Kỳ" :options="months.map((m) => ({ value: m, label: monthLabel(m) }))" />
          <button type="button" class="pay-btn" :disabled="busy" @click="newPeriod = period; creating = true"><Plus :size="14" /> Lập đối soát</button>
        </div>
      </header>
      <p v-if="uat" class="bi-notice is-warning">UAT: bấm Gửi mail chỉ ghi nhận để thử, không gửi email thật cho nhân sự.</p>
      <div class="bi-document-filters ms-filters">
        <input v-model="search" type="search" placeholder="Tìm tên, mã, email" aria-label="Tìm thành viên" />
        <BiSelect v-model="state" label="Trạng thái" clearable placeholder="Mọi trạng thái" :options="STATES" />
        <span class="bi-muted">{{ shown.length }} người · {{ full(totals.gross) }} đ hoa hồng · thực nhận {{ full(totals.net) }} đ</span>
        <div v-if="picked.length" class="ms-bulk">
          <b>Đã chọn {{ picked.length }}</b>
          <button type="button" class="ghost-btn" :disabled="busy" @click="make(picked)"><RefreshCw :size="14" /> Cập nhật nháp</button>
          <button type="button" class="ghost-btn" :disabled="busy" @click="lock(picked)"><Lock :size="14" /> Chốt</button>
          <button type="button" class="ghost-btn" :disabled="busy" @click="unlock(pickedRows.filter((r) => r.status === 'locked').map((r) => r.id!))"><LockOpen :size="14" /> Mở chốt</button>
          <button type="button" class="pay-btn" :disabled="busy" @click="send(picked)"><Mail :size="14" /> Gửi mail</button>
        </div>
      </div>
      <BiSkeleton v-if="list.isPending.value" kind="table" />
      <p v-else-if="list.isError.value" class="bi-notice is-error" role="alert">{{ (list.error.value as Error).message }}</p>
      <template v-else>
        <div class="v-scroll v-scroll--tall">
          <table class="v-table v-table--sticky">
            <thead><tr><th><input type="checkbox" aria-label="Chọn cả trang" :checked="allPicked" @change="togglePage" /></th><th>Thành viên</th><th class="n">Case</th><th class="n">Hoa hồng</th><th class="n">TNCN</th><th class="n">Thuế</th><th class="n">Thực nhận</th><th>Trạng thái</th><th>Gửi mail</th></tr></thead>
            <tbody>
              <tr v-for="r in pageRows" :key="r.publisher_id" :class="{ 'row-click': !!r.id, 'is-picked': r.id === openId }" :tabindex="r.id ? 0 : -1" @click="open(r)" @keydown.enter="open(r)">
                <td @click.stop><input v-if="r.id" v-model="picked" type="checkbox" :value="r.id" :aria-label="`Chọn ${r.name}`" /></td>
                <td><b>{{ r.name }}</b> <small class="bi-muted">{{ r.code }}</small><small class="ms-mail">{{ r.email }}</small></td>
                <td class="n">{{ r.cases }}</td><td class="n">{{ full(r.gross) }}</td><td class="n">{{ r.no_tax ? "Không trừ" : pct(r.tax_bps) + "%" }}</td><td class="n">{{ full(r.tax) }}</td><td class="n"><b>{{ full(r.net) }}</b></td>
                <td><span class="st" :class="STATUS[r.status][1]">{{ STATUS[r.status][0] }}</span><small v-if="r.changed" class="bi-changed">Có thay đổi</small></td>
                <td><template v-if="r.sent_at">{{ day(r.sent_at) }}<small v-if="r.send_count > 1" class="bi-muted"> · {{ r.send_count }} lần</small></template><span v-else class="bi-muted">—</span></td>
              </tr>
              <tr v-if="!pageRows.length"><td colspan="9" class="v-empty">Không có thành viên có hoa hồng trong kỳ.</td></tr>
            </tbody>
          </table>
        </div>
        <BiPager v-model:page="page" v-model:size="size" :total="shown.length" label="thành viên" />
      </template>
    </section>

    <aside v-if="openId" class="ms-pane" role="dialog" aria-label="Chi tiết đối soát thành viên">
      <header><h3>{{ cur?.statement.name || "…" }} <small class="bi-muted">{{ cur ? monthLabel(cur.period) : "" }}</small></h3><button type="button" class="ms-x" aria-label="Đóng" @click="openId = ''"><X :size="16" /></button></header>
      <BiSkeleton v-if="detail.isPending.value" kind="table" />
      <template v-else-if="cur">
        <div class="ms-sum">
          <article><span>Case</span><b>{{ cur.statement.cases }}</b></article>
          <article><span>Hoa hồng</span><b>{{ full(cur.statement.gross) }} đ</b></article>
          <article><span>Thuế TNCN {{ pct(cur.statement.tax_bps) }}%</span><b>{{ full(cur.statement.tax) }} đ</b></article>
          <article><span>Thực nhận</span><b>{{ full(cur.statement.net) }} đ</b></article>
        </div>
        <p class="bi-muted">Gửi tới: {{ cur.statement.email || "chưa có email" }} · <span class="st" :class="STATUS[cur.statement.status][1]">{{ STATUS[cur.statement.status][0] }}</span><template v-if="cur.statement.sent_at"> · đã gửi {{ day(cur.statement.sent_at) }}</template></p>
        <div v-if="cur.statement.status === 'draft'" class="frm ms-edit">
          <label>Thuế TNCN (%)<input v-model="edit.tax" inputmode="decimal" /></label>
          <label class="wide2">Ghi chú gửi kèm<input v-model="edit.note" maxlength="1000" placeholder="Hiện trong mail" /></label>
          <button type="button" class="ghost-btn" :disabled="busy" @click="saveEdit">Lưu</button>
        </div>
        <div class="ms-acts">
          <button v-if="cur.statement.status === 'draft'" type="button" class="pay-btn" :disabled="busy" @click="lock([openId])"><Lock :size="14" /> Chốt</button>
          <button v-else type="button" class="ghost-btn" :disabled="busy" @click="unlock([openId])"><LockOpen :size="14" /> Mở chốt</button>
          <button type="button" class="ghost-btn" :disabled="busy" @click="preview">Xem trước mail</button>
          <button type="button" class="pay-btn" :disabled="busy || cur.statement.status !== 'locked'" :title="cur.statement.status !== 'locked' ? 'Chốt trước khi gửi' : ''" @click="send([openId])"><Mail :size="14" /> {{ cur.statement.sent_at ? "Gửi lại mail" : "Gửi mail" }}</button>
        </div>
        <iframe v-if="previewHtml" class="ms-preview" :srcdoc="previewHtml" title="Xem trước mail" sandbox="" />
        <h4 class="ms-h">Danh sách case</h4>
        <div class="v-scroll ms-cases"><table class="v-table"><thead><tr><th>Mã đơn</th><th>Chiến dịch</th><th>Ngày duyệt</th><th>Loại</th><th class="n">Giá trị đơn</th><th class="n">Tỷ lệ nhận</th><th class="n">Kỳ 1 (tuần)</th><th class="n">Kỳ 2 (sau đối soát)</th><th class="n">Hoa hồng</th></tr></thead><tbody><tr v-for="c in cur.cases" :key="c.conversion_id + c.kind"><td>{{ c.order || c.conversion_id.slice(0, 8) }}<span v-if="c.settled" class="ms-paid">Đã chi</span></td><td>{{ c.campaign_code }}</td><td>{{ c.approved_at ? day(c.approved_at) : "—" }}</td><td>{{ c.kind === "share" ? "Quản lý" : "Của mình" }}</td><td class="n">{{ full(c.sale_amount) }}</td><td class="n">{{ rate(c.amount, c.sale_amount) }}</td><td class="n">{{ c.part1 ? full(c.part1) : "—" }}<small v-if="c.due1" class="ms-due">{{ due(c.due1) }}</small></td><td class="n">{{ c.part2 ? full(c.part2) : "—" }}<small v-if="c.part2 && c.due2" class="ms-due">{{ due(c.due2) }}</small></td><td class="n"><b>{{ full(c.amount) }}</b></td></tr></tbody></table></div>
        <h4 class="ms-h">Lịch sử xử lý</h4>
        <ol class="ms-timeline"><li v-for="(h, i) in cur.history" :key="i"><time>{{ new Date(h.at).toLocaleString("vi-VN") }}</time><div><b>{{ h.label }}</b> · {{ h.by || "Hệ thống" }}<small v-if="h.detail">{{ h.detail }}</small></div></li><li v-if="!cur.history.length" class="bi-muted">Chưa có.</li></ol>
      </template>
    </aside>
    <BiDialog v-if="creating" title="Lập đối soát thành viên" sub="Chọn kỳ. Mỗi người có hoa hồng trong kỳ (cả phần quản lý hưởng từ cấp dưới) được lập một bản nháp: hoa hồng, Thuế TNCN 10% (người không trừ thuế 0%), Thực nhận. Bản đã chốt giữ nguyên. Không gửi mail nào." :busy="busy" @close="creating = false">
      <div class="frm ms-new"><label>Kỳ đối soát *<BiSelect v-model="newPeriod" label="Kỳ đối soát" :options="months.map((m) => ({ value: m, label: monthLabel(m) }))" /></label></div>
      <BiSkeleton v-if="newPreview.isPending.value" kind="table" />
      <ul v-else class="ms-prev">
        <li><span>Người có hoa hồng trong kỳ</span><b>{{ previewSum.people }}</b></li>
        <li><span>Tổng hoa hồng</span><b>{{ full(previewSum.gross) }} đ</b></li>
        <li><span>Sẽ lập mới</span><b>{{ previewSum.fresh }}</b></li>
        <li><span>Nháp được cập nhật</span><b>{{ previewSum.drafts }}</b></li>
        <li><span>Đã chốt, giữ nguyên</span><b>{{ previewSum.locked }}</b></li>
      </ul>
      <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="creating = false">Hủy</button><button type="button" class="pay-btn" :disabled="busy || !previewSum.people || (!previewSum.fresh && !previewSum.drafts)" @click="createPeriod">Lập đối soát {{ monthLabel(newPeriod) }}</button></template>
    </BiDialog>
  </div>
</template>

<style scoped>
.ms-new { grid-template-columns: 1fr !important; }
.ms-prev { list-style: none; margin: 12px 0 0; padding: 0; border: 1px solid #e1dfdd; }
.ms-prev li { display: flex; justify-content: space-between; padding: 8px 12px; border-bottom: 1px solid #f3f2f1; font-size: 13px; }
.ms-prev li:last-child { border-bottom: 0; }
.ms-filters { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; margin: 8px 0; }
.ms-filters input[type="search"] { width: 240px; height: 32px; padding: 0 10px; border: 1px solid #8a8886; border-radius: 2px; }
.ms-bulk { display: flex; align-items: center; gap: 8px; margin-left: auto; padding: 4px 8px; background: #DEECF9; }
.ms-mail { display: block; color: #605E5C; font-size: 11px; }
.ms-pane { position: fixed; top: 48px; right: 0; bottom: 34px; z-index: 900; width: min(900px, 100vw); overflow: auto; padding: 18px 20px; background: #fff; box-shadow: -8px 0 24px #00000026; animation: ms-in .25s ease both; }
@keyframes ms-in { from { transform: translateX(40px); opacity: 0; } to { transform: none; opacity: 1; } }
.ms-pane header { display: flex; align-items: center; justify-content: space-between; }
.ms-pane h3 { margin: 0; font-size: 18px; font-weight: 600; color: #252423 !important; }
.ms-x { display: grid; place-items: center; width: 28px; height: 28px; border: 0; background: transparent; cursor: pointer; }
.ms-sum { display: grid; grid-template-columns: repeat(4, 1fr); gap: 10px; margin: 14px 0 8px; }
.ms-sum article { display: grid; gap: 6px; padding: 10px 12px; border: 1px solid #e1dfdd; }
.ms-sum span { font-size: 11px; color: #605e5c; } .ms-sum b { font-size: 18px; font-weight: 600; }
.ms-edit { grid-template-columns: 140px 1fr auto !important; align-items: end; margin: 10px 0; }
.ms-acts { display: flex; flex-wrap: wrap; gap: 8px; margin: 10px 0 14px; }
.ms-preview { width: 100%; height: 520px; border: 1px solid #e1dfdd; margin-bottom: 12px; }
.ms-h { margin: 14px 0 6px; font-size: 14px; }
.ms-cases { max-height: 360px; }
.ms-due { display: block; color: #605e5c; font-size: 11px; }
.ms-paid { margin-left: 6px; padding: 0 5px; border-radius: 2px; background: #DFF6DD; color: #107C10; font-size: 11px; }
.ms-timeline { list-style: none; margin: 0; padding: 0; }
.ms-timeline li { display: grid; grid-template-columns: 150px 1fr; gap: 12px; padding: 8px 0 8px 12px; border-left: 2px solid #e1dfdd; font-size: 13px; }
.ms-timeline time { color: #605e5c; font-size: 12px; } .ms-timeline small { display: block; color: #605e5c; }
</style>
