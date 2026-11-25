<script setup lang="ts">
import { h } from "vue"
import type { ColumnDef } from "@tanstack/vue-table"
import { CalendarRange, CheckCheck, Download, PencilLine, Receipt, Search, Trash2, Upload, Wallet } from "lucide-vue-next"
import type { EntryRow } from "~/components/affiliate/CommissionEntry.vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { formatStamp } from "~/lib/format/date"
import { toast } from "~/stores/toast"
import { creditStates, type PayCredit } from "~/composables/usePayoutAdmin"
import "~/assets/payments.css"

// Tài chính → Nạp hoa hồng (owner, 2026-10-20: Tài chính split by task): the commission of a period goes into each
// member's balance — from the Excel file (template: Mã NV, Họ tên, Kỳ, Hoa hồng, Thuế TNCN, Ghi chú) or typed on the
// web (CommissionEntry). Every load is checked first, nothing recorded, then recorded on confirm. Below: every load.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { admin, data, total, busy, run, refresh } = usePayoutAdmin()
const credits = computed(() => data.value?.credits ?? [])
const periods = computed(() => new Set(credits.value.map((c) => c.period)).size)
// Totals per period, newest load first (owner, 2026-10-22: "dễ xài"): the chips filter the table to one period.
const periodRows = computed(() => {
  const by = new Map<string, { period: string; n: number; amount: number; tax: number; last: string }>()
  for (const c of credits.value) {
    const r = by.get(c.period) ?? { period: c.period, n: 0, amount: 0, tax: 0, last: "" }
    r.n++
    r.amount += c.amount
    r.tax += c.tax || 0
    if (c.created_at > r.last) r.last = c.created_at
    by.set(c.period, r)
  }
  return [...by.values()].sort((a, b) => b.last.localeCompare(a.last))
})
const pickedPeriod = ref("")
// Bộ lọc (owner, 2026-10-23: "phải làm theo tháng + kỳ select"): the month the credit was loaded, then a period of it.
const monthOf = (v: string) => new Date(v).toLocaleDateString("sv-SE", { timeZone: "Asia/Ho_Chi_Minh" }).slice(0, 7)
const pickedMonth = ref("")
const monthOptions = computed(() => [{ value: "", label: "Tất cả tháng" }, ...[...new Set(credits.value.map((c) => monthOf(c.created_at)))].sort().reverse().map((m) => ({ value: m, label: `Tháng ${m.slice(5)}/${m.slice(0, 4)}` }))])
const periodOptions = computed(() => [{ value: "", label: "Tất cả kỳ" }, ...periodRows.value.filter((p) => !pickedMonth.value || credits.value.some((c) => c.period === p.period && monthOf(c.created_at) === pickedMonth.value)).map((p) => ({ value: p.period, label: `${p.period} · ${p.n} người · ${formatMinor(p.amount)}` }))])
watch(pickedMonth, () => { if (!periodOptions.value.some((o) => o.value === pickedPeriod.value)) pickedPeriod.value = "" })
const q = ref("")
const shown = computed(() => {
  const needle = q.value.trim().toLowerCase()
  return credits.value.filter((c) => (!pickedMonth.value || monthOf(c.created_at) === pickedMonth.value) && (!pickedPeriod.value || c.period === pickedPeriod.value) && (!needle || `${c.name} ${c.code} ${c.note}`.toLowerCase().includes(needle)))
})
const taxTotal = computed(() => credits.value.reduce((t, c) => t + (c.tax || 0), 0))
const taxKept = computed(() => total.value.tax_withheld ?? 0)
const stats = computed(() => [
  { label: "Đã nạp vào số dư", value: formatMinor(total.value.credited), hint: `${credits.value.length} khoản · ${periods.value} kỳ, đủ hoa hồng (thuế TNCN trừ khi rút)`, icon: Wallet, tone: "violet" as const, main: true },
  { label: "Kỳ nạp gần nhất", value: periodRows.value[0] ? formatMinor(periodRows.value[0].amount) : "—", hint: periodRows.value[0] ? `Kỳ ${periodRows.value[0].period} · ${periodRows.value[0].n} người` : "Chưa nạp kỳ nào", icon: CalendarRange, tone: "blue" as const },
  { label: "Thuế TNCN đã khấu trừ", value: formatMinor(taxKept.value), hint: `Trừ khi thành viên rút · tổng thuế đã ghi ${formatMinor(taxTotal.value)}`, icon: Receipt, tone: "orange" as const },
])

const removeCredit = async (c: PayCredit) => {
  if (!(await askConfirm({ kind: "delete", title: `Xóa khoản nạp ${formatMinor(c.amount)} kỳ ${c.period} của ${c.name}?` }))) return
  void run(() => api(`/api/v1/wallet-credits/${c.id}`, { method: "DELETE" }), "Đã xóa khoản nạp")
}
const columns = [
  { accessorKey: "name", header: "Thành viên", cell: (i: { row: { original: PayCredit } }) => payWho(i.row.original.name, i.row.original.code) },
  { accessorKey: "period", header: "Kỳ" },
  { accessorKey: "gross", header: "Hoa hồng", cell: (i: { getValue: () => unknown }) => (Number(i.getValue()) ? formatMinor(Number(i.getValue())) : "—") },
  { accessorKey: "tax", header: "Thuế TNCN", cell: (i: { row: { original: PayCredit } }) => taxText(i.row.original.gross, i.row.original.tax) },
  { accessorKey: "amount", header: "Vào số dư", cell: payMoney },
  { accessorKey: "created_at", header: "Nạp lúc", cell: payStamp },
  { id: "state", header: "Trạng thái", accessorFn: (c: PayCredit) => stateText(c), cell: (i: { row: { original: PayCredit } }) => stateCell(i.row.original) },
  { accessorKey: "note", header: "Ghi chú", cell: (i: { getValue: () => unknown }) => String(i.getValue() || "—") },
  { id: "del", header: "", cell: (i: { row: { original: PayCredit } }) => h("button", { type: "button", class: "pay-icon", title: "Xóa khoản nạp này", disabled: busy.value, onClick: () => removeCredit(i.row.original) }, [h(Trash2, { size: 14 })]) },
]

// Upload: check first (nothing recorded), then record on confirm.
type ImportRow = { row: number; code: string; name: string; period: string; gross: number; tax: number; tax_rate?: number; amount: number; note: string; status: "ok" | "duplicate" | "error"; error?: string }
type ImportResult = { rows: ImportRow[]; ok: number; duplicate: number; error: number; total: number; committed: boolean }
const fileInput = ref<HTMLInputElement | null>(null)
const upload = ref<{ title: string; file?: File; rows?: EntryRow[]; result: ImportResult } | null>(null)
const entryOpen = ref(false)
const entry = ref<{ reset: () => void } | null>(null)
// Ngày được rút (owner, 2026-10-23): until that day the credits are số dư tạm; empty = withdrawable at once.
const releaseAt = ref("")
const commitQuery = () => `?commit=1&release_at=${releaseAt.value}`
const isHeld = (c: PayCredit) => Boolean(c.release_at && new Date(c.release_at).getTime() > Date.now())
// Cho rút từ ngày (owner, 2026-10-23): chosen for every load, in the web entry or before confirming a file; until then
// the money is hoa hồng tạm tính, today = at once.
const todayYmd = () => new Date().toLocaleDateString("sv-SE", { timeZone: "Asia/Ho_Chi_Minh" })
const releaseLabel = computed(() => !releaseAt.value ? "" : releaseAt.value <= todayYmd() ? " · rút được ngay" : ` · tạm tính tới ${releaseAt.value.split("-").reverse().join("/")}`)
// What happened to each credit's money: withdrawn, being withdrawn, still in the wallet, or held.
const states = computed(() => creditStates(credits.value, data.value?.withdrawals ?? []))
const stateText = (c: PayCredit) => {
  const st = states.value.get(c.id)
  if (!st) return ""
  return { held: `Tạm tính · cho rút từ ${dayOf(c.release_at)}`, paid: "Đã rút", pending: "Đang chờ chuyển", partial: `Rút một phần · còn ${formatMinor(st.left)} trong ví`, open: "Chưa rút · còn trong ví" }[st.kind]
}
function stateCell(c: PayCredit) {
  const st = states.value.get(c.id)
  if (st?.kind === "held") return h("span", { class: "fin-held" }, [h("b", stateText(c)), h("button", { type: "button", class: "fin-link", disabled: busy.value, onClick: () => release({ id: c.id }, `khoản của ${c.name}`) }, "Mở rút ngay")])
  return h("span", { class: st?.kind === "paid" ? "fin-done" : st?.kind === "open" ? "fin-ok" : "fin-wait" }, stateText(c))
}
const taxText = (gross: number, tax: number) => (!tax ? (gross ? "Không trừ" : "—") : gross ? `${Math.round((tax * 1000) / gross) / 10}% · ${formatMinor(tax)} khi rút` : formatMinor(tax))
const dayOf = (v?: string | null) => (v ? new Date(v).toLocaleDateString("vi-VN", { timeZone: "Asia/Ho_Chi_Minh" }) : "")
async function release(body: { id?: string; period?: string }, label: string) {
  if (!(await askConfirm({ kind: "unlock", title: `Mở rút ngay ${label}?`, body: "Thành viên rút được ngay, không chờ tới ngày đã đặt. HUB báo cho từng người.", ok: "Mở rút ngay" }))) return
  void run(async () => { await api("/api/v1/wallet-credits/release", { method: "POST", body }) }, `Đã mở rút ${label}`)
}
const heldInPicked = computed(() => credits.value.filter((c) => c.period === pickedPeriod.value && isHeld(c)).length)
async function sendRows(rows: EntryRow[], commit: boolean) {
  return (await api<{ data: ImportResult }>(`/api/v1/payouts/import-rows${commit ? commitQuery() : ""}`, { method: "POST", body: { rows } })).data
}
async function checkRows(rows: EntryRow[], title: string, release = "") {
  releaseAt.value = release
  busy.value = true
  try {
    upload.value = { title, rows, result: await sendRows(rows, false) }
    entryOpen.value = false
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không kiểm tra được") })
  } finally {
    busy.value = false
  }
}
function backToEntry() {
  upload.value = null
  entryOpen.value = true
}
async function sendFile(file: File, commit: boolean) {
  const body = new FormData()
  body.append("file", file)
  return (await api<{ data: ImportResult }>(`/api/v1/payouts/import${commit ? commitQuery() : ""}`, { method: "POST", body })).data
}
async function pickFile(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ""
  if (!file) return
  releaseAt.value = ""
  busy.value = true
  try {
    upload.value = { title: file.name, file, result: await sendFile(file, false) }
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đọc được file") })
  } finally {
    busy.value = false
  }
}
async function commitFile() {
  if (!upload.value) return
  busy.value = true
  try {
    const u = upload.value
    const result = u.file ? await sendFile(u.file, true) : await sendRows(u.rows ?? [], true)
    if (!result.committed) {
      upload.value = { ...u, result }
      toast({ tone: "error", title: "Có dòng lỗi, chưa nạp dòng nào" })
      return
    }
    if (!u.file) entry.value?.reset()
    toast({ tone: "success", title: `Đã nạp ${result.ok} khoản · ${formatMinor(result.total)} vào số dư` })
    upload.value = null
    await refresh()
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không nạp được") })
  } finally {
    busy.value = false
  }
}
// An ok row may carry a notice ("nạp thêm — kỳ này người này đã có …"): several khoản per person per Kỳ are allowed (owner, 2026-11-25).
const importStatus = (r: ImportRow) => (r.status === "ok" ? (r.error ? `Hợp lệ · ${r.error}` : "Hợp lệ") : r.status === "duplicate" ? "Đã nạp, bỏ qua" : r.error ?? "Lỗi")

const phone = usePhone()
const shownN = ref(30)
</script>
<template>
  <div v-if="phone" class="mx-page payp">
    <MxHero title="Nạp hoa hồng" fallback="/menu">
      <div class="mx-hero__big"><small>Đã nạp vào số dư</small><b>{{ formatMinor(total.credited) }}</b></div>
    </MxHero>
    <section class="mx-card mx-overlap payp-set">
      <p class="mx-note">Tải file mẫu, điền Hoa hồng (và Thuế TNCN theo %, nếu trừ) rồi tải lên, hoặc nhập trên web. HUB kiểm tra trước, bấm xác nhận mới nạp.</p>
      <div class="payp-acts">
        <a class="mx-btn mx-btn--soft mx-btn--sm" href="/api/v1/payouts/template.xlsx" download><Download :size="16" /> Tải file mẫu</a>
        <button type="button" class="mx-btn mx-btn--sm" :disabled="busy" @click="fileInput?.click()"><Upload :size="16" /> Tải lên file</button>
        <button type="button" class="mx-btn mx-btn--soft mx-btn--sm" :disabled="busy" @click="entryOpen = true"><PencilLine :size="16" /> Nhập trên web</button>
      </div>
      <input ref="fileInput" type="file" accept=".xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" hidden @change="pickFile" />
    </section>
    <div class="mx-body">
      <section class="mx-card">
        <div class="mx-sect"><h2>Đã nạp · {{ credits.length }}</h2></div>
        <div v-for="r in credits.slice(0, shownN)" :key="r.id" class="mx-row">
          <span class="mx-row__main"><b>{{ r.name }}</b><small>Kỳ {{ r.period }} · {{ formatStamp(r.created_at) }}{{ r.note ? ` · ${r.note}` : "" }}</small><small><component :is="stateCell(r)" /></small></span>
          <span class="mx-row__end"><span class="mx-money mx-money--plus">+{{ formatMinor(r.amount) }}</span><button type="button" class="payp-del" :disabled="busy" @click="removeCredit(r)"><Trash2 :size="14" /> Xóa</button></span>
        </div>
        <p v-if="!credits.length" class="payp-none">Chưa nạp khoản nào.</p>
      </section>
      <button v-if="credits.length > shownN" type="button" class="mx-btn mx-btn--ghost mx-btn--sm payp-more" @click="shownN += 30">Xem thêm · còn {{ credits.length - shownN }}</button>
    </div>
    <FormDialog v-if="upload" :open="Boolean(upload)" :title="upload.title" :description="`${upload.result.ok} dòng hợp lệ · ${formatMinor(upload.result.total)} · ${upload.result.duplicate} đã nạp · ${upload.result.error} lỗi`" @update:open="(v) => { if (!v) upload = null }">
      <div class="mx-form">
        <div v-for="r in upload.result.rows" :key="r.row" class="mx-row">
          <span class="mx-row__main"><b>{{ r.name || r.code || `Dòng ${r.row}` }}</b><small>Dòng {{ r.row }} · {{ r.code || "—" }} · kỳ {{ r.period || "—" }}</small><small :class="`imp--${r.status}`"><span class="imp-status">{{ importStatus(r) }}</span></small></span>
          <span class="mx-money">{{ r.amount ? formatMinor(r.amount) : "—" }}</span>
        </div>
        <p v-if="upload.result.error" class="mx-alert mx-alert--bad">{{ upload.file ? "Sửa các dòng lỗi trong file rồi tải lên lại." : "Bấm Sửa lại để chỉnh các dòng lỗi." }} Chưa dòng nào được nạp.</p>
        <button v-if="!upload.file" type="button" class="mx-btn mx-btn--soft" :disabled="busy" @click="backToEntry">Sửa lại</button>
        <label class="mx-field"><span>Cho rút từ ngày *</span><input v-model="releaseAt" type="date" :min="todayYmd()" /></label>
        <button type="button" class="mx-btn" :disabled="busy || !releaseAt || upload.result.error > 0 || !upload.result.ok" @click="commitFile"><CheckCheck :size="18" /> Nạp {{ upload.result.ok }} khoản{{ releaseLabel }}</button>
      </div>
    </FormDialog>
    <CommissionEntry ref="entry" v-model:open="entryOpen" :busy="busy" @check="checkRows" />
  </div>
  <div v-else class="grid gap-4">
    <PageHeader eyebrow="Tài chính" title="Nạp hoa hồng" description="Nạp hoa hồng từng kỳ vào số dư của thành viên: tải file Excel lên hoặc nhập trên web. Thuế TNCN ghi theo % (5–10–15–20%) và được trừ khi thành viên rút; số dư cộng đủ hoa hồng. HUB kiểm tra trước, bấm xác nhận mới nạp." />
    <FinStats :items="stats" />
    <section class="nova-card fin-steps">
      <div class="fin-step"><b>1</b><div><strong>Tải file mẫu</strong><small>Danh sách thành viên có sẵn mã NV.</small><a class="btn" href="/api/v1/payouts/template.xlsx" download><Download :size="15" /> Tải file mẫu</a></div></div>
      <div class="fin-step"><b>2</b><div><strong>Điền hoa hồng</strong><small>Ghi Kỳ, Hoa hồng; Thuế TNCN ghi %, ví dụ 10%. Không trừ thì để trống.</small></div></div>
      <div class="fin-step"><b>3</b><div><strong>Tải lên hoặc nhập trên web</strong><small>HUB kiểm tra từng dòng, chưa nạp gì.</small><span class="fin-step__acts"><button type="button" class="btn btn--primary" :disabled="busy" @click="fileInput?.click()"><Upload :size="15" /> Tải lên file</button><button type="button" class="btn" :disabled="busy" @click="entryOpen = true"><PencilLine :size="15" /> Nhập trên web</button></span></div></div>
      <div class="fin-step"><b>4</b><div><strong>Xác nhận nạp</strong><small>Chọn ngày cho rút cho lần nạp này. Trước ngày đó là hoa hồng tạm tính; tới ngày tự cho rút và HUB báo từng người. Chọn hôm nay = rút được ngay.</small></div></div>
      <input ref="fileInput" type="file" accept=".xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" hidden @change="pickFile" />
    </section>
    <div class="fin-bar">
      <label class="fin-search"><Search :size="15" /><input v-model="q" placeholder="Tìm tên, mã NV, ghi chú" /></label>
      <div class="fin-filter fin-filter--month"><Select v-model="pickedMonth" :options="monthOptions" aria-label="Tháng nạp" /></div>
      <div class="fin-filter fin-filter--period"><Select v-model="pickedPeriod" :options="periodOptions" aria-label="Kỳ" /></div>
      <button v-if="pickedPeriod && heldInPicked" type="button" class="btn fin-release-all" :disabled="busy" @click="release({ period: pickedPeriod }, `cả kỳ ${pickedPeriod} (${heldInPicked} khoản)`)">Mở rút ngay cả kỳ {{ pickedPeriod }}</button>
    </div>
    <DataTable :export-name="`Đã nạp hoa hồng${pickedMonth ? ' ' + pickedMonth : ''}${pickedPeriod ? ' ' + pickedPeriod : ''}`" :rows="shown as unknown as Record<string, unknown>[]" :columns="columns as unknown as ColumnDef<Record<string, unknown>, unknown>[]" :loading="admin.isPending.value" empty-title="Chưa nạp khoản nào" empty-body="Tải file hoa hồng lên hoặc nhập trên web để nạp số dư cho thành viên." />

    <FormDialog v-if="upload" :open="Boolean(upload)" size="lg" :title="`Kiểm tra · ${upload.title}`" :description="`${upload.result.ok} dòng hợp lệ · ${formatMinor(upload.result.total)} · ${upload.result.duplicate} dòng đã nạp · ${upload.result.error} dòng lỗi`" @update:open="(v) => { if (!v) upload = null }">
      <div class="slip">
        <p v-if="!upload.result.rows.length" class="slip__note">Không có dòng nào điền Hoa hồng.</p>
        <div v-else class="imp-wrap">
          <table class="slip__table">
            <thead><tr><th>Dòng</th><th>Mã NV</th><th>Họ tên</th><th>Kỳ</th><th class="num">Hoa hồng</th><th class="num">Thuế TNCN (trừ khi rút)</th><th class="num">Vào số dư</th><th>Kết quả</th></tr></thead>
            <tbody>
              <tr v-for="r in upload.result.rows" :key="r.row" :class="`imp--${r.status}`">
                <td>{{ r.row }}</td><td>{{ r.code || "—" }}</td><td>{{ r.name || "—" }}</td><td>{{ r.period || "—" }}</td>
                <td class="num">{{ r.gross ? formatMinor(r.gross) : "—" }}</td>
                <td class="num">{{ r.tax ? `${r.tax_rate ? r.tax_rate + "% · " : ""}${formatMinor(r.tax)}` : "—" }}</td>
                <td class="num">{{ r.amount ? formatMinor(r.amount) : "—" }}</td>
                <td class="imp-status">{{ importStatus(r) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="upload.result.error" class="imp-warn">{{ upload.file ? "Sửa các dòng lỗi trong file rồi tải lên lại." : "Bấm Sửa lại để chỉnh các dòng lỗi." }} Chưa dòng nào được nạp.</p>
        <div class="slip__acts">
          <button type="button" class="btn" :disabled="busy" @click="upload = null">Đóng</button>
          <button v-if="!upload.file" type="button" class="btn" :disabled="busy" @click="backToEntry">Sửa lại</button>
          <label class="fin-release">Cho rút từ ngày *<input v-model="releaseAt" type="date" :min="todayYmd()" /><small>{{ !releaseAt ? "Bắt buộc chọn — hôm nay = rút ngay" : releaseAt <= todayYmd() ? "Rút được ngay" : "Trước ngày này: hoa hồng tạm tính" }}</small></label>
          <button type="button" class="btn btn--primary" :disabled="busy || !releaseAt || upload.result.error > 0 || !upload.result.ok" @click="commitFile"><CheckCheck :size="15" /> Nạp {{ upload.result.ok }} khoản{{ releaseLabel }}</button>
        </div>
      </div>
    </FormDialog>
    <CommissionEntry ref="entry" v-model:open="entryOpen" :busy="busy" @check="checkRows" />
  </div>
</template>
