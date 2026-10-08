<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { h } from "vue"
import type { ColumnDef } from "@tanstack/vue-table"
import { CheckCheck, Download, Trash2, Upload, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { formatStamp } from "~/lib/format/date"
import { toast } from "~/stores/toast"

// Thanh toán (owner, 2026-10-08: "đây là bảng up lên cho nhân sự nó xem hoa hồng nó rồi tụi nó tự bấm rút tiền"):
// the owner downloads the template, types each member's commission for the period and uploads it — that becomes
// their available balance. Members ask to withdraw (Rút tiền); here the admin transfers the money and marks the
// request done, or refuses it with a reason (the amount returns to the balance).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type Balance = { credited: number; pending: number; withdrawn: number; available: number }
type Withdrawal = { id: string; publisher_id: string; name: string; code: string; email: string; amount: number; status: "pending" | "paid" | "rejected" | "cancelled"; bank: string; note: string; requested_at: string; decided_at: string | null }
type Credit = { id: string; publisher_id: string; name: string; code: string; period: string; gross: number; tax: number; amount: number; note: string; created_at: string }
type MemberBalance = Balance & { publisher_id: string; name: string; code: string }
type Admin = { total: Balance; balances: MemberBalance[]; credits: Credit[]; withdrawals: Withdrawal[]; min_amount: number }
type OldSlip = { id: string; name: string; email: string; amount: number; status: string; created_at: string; paid_at: string | null }

const client = useQueryClient()
const key = ["/api/v1/wallet-admin"]
const admin = useQuery({ queryKey: key, queryFn: () => api<{ data: Admin }>("/api/v1/wallet-admin") })
const oldSlips = useQuery({ queryKey: ["/api/v1/payouts"], queryFn: () => api<{ data: OldSlip[] }>("/api/v1/payouts") })
const data = computed(() => admin.data.value?.data)
const total = computed(() => data.value?.total ?? { credited: 0, pending: 0, withdrawn: 0, available: 0 })
const outs = computed(() => data.value?.withdrawals ?? [])

type Tab = "pending" | "paid" | "closed" | "balances" | "credits" | "old"
const tab = ref<Tab>("pending")
const tabs = computed(() => {
  const list: [Tab, string, number][] = [
    ["pending", "Yêu cầu rút", outs.value.filter((x) => x.status === "pending").length],
    ["paid", "Đã chuyển", outs.value.filter((x) => x.status === "paid").length],
    ["closed", "Từ chối / hủy", outs.value.filter((x) => x.status === "rejected" || x.status === "cancelled").length],
    ["balances", "Số dư thành viên", data.value?.balances.length ?? 0],
    ["credits", "Đã nạp", data.value?.credits.length ?? 0],
  ]
  if ((oldSlips.data.value?.data ?? []).length) list.push(["old", "Phiếu HUB cũ", oldSlips.data.value!.data.length])
  return list
})

const who = (name: string, code: string) => h("span", { class: "pay-who" }, [h("b", name), h("small", code || "—")])
const cellMoney = (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0)
const cellStamp = (info: { getValue: () => unknown }) => (info.getValue() ? formatStamp(info.getValue()) : "—")
const statusText: Record<string, string> = { pending: "Chờ chuyển", paid: "Đã chuyển", rejected: "Từ chối", cancelled: "Thành viên hủy" }

const rows = computed<Record<string, unknown>[]>(() => {
  switch (tab.value) {
    case "pending": return outs.value.filter((x) => x.status === "pending")
    case "paid": return outs.value.filter((x) => x.status === "paid")
    case "closed": return outs.value.filter((x) => x.status === "rejected" || x.status === "cancelled")
    case "balances": return data.value?.balances ?? []
    case "credits": return data.value?.credits ?? []
    default: return oldSlips.data.value?.data ?? []
  }
})
const columns = computed(() => {
  const t = tab.value
  if (t === "balances") return [
    { accessorKey: "name", header: "Thành viên", cell: (i: { row: { original: MemberBalance } }) => who(i.row.original.name, i.row.original.code) },
    { accessorKey: "credited", header: "Đã nạp", cell: cellMoney },
    { accessorKey: "pending", header: "Chờ chuyển", cell: cellMoney },
    { accessorKey: "withdrawn", header: "Đã rút", cell: cellMoney },
    { accessorKey: "available", header: "Số dư khả dụng", cell: cellMoney },
  ]
  if (t === "credits") return [
    { accessorKey: "name", header: "Thành viên", cell: (i: { row: { original: Credit } }) => who(i.row.original.name, i.row.original.code) },
    { accessorKey: "period", header: "Kỳ" },
    { accessorKey: "gross", header: "Trước thuế", cell: (i: { getValue: () => unknown }) => (Number(i.getValue()) ? formatMinor(Number(i.getValue())) : "—") },
    { accessorKey: "tax", header: "Thuế TNCN", cell: (i: { row: { original: Credit } }) => (i.row.original.gross || i.row.original.tax ? formatMinor(i.row.original.tax) : "—") },
    { accessorKey: "amount", header: "Khả dụng", cell: cellMoney },
    { accessorKey: "created_at", header: "Nạp lúc", cell: cellStamp },
    { accessorKey: "note", header: "Ghi chú", cell: (i: { getValue: () => unknown }) => String(i.getValue() || "—") },
    { id: "del", header: "", cell: (i: { row: { original: Credit } }) => h("button", { type: "button", class: "pay-icon", title: "Xóa khoản nạp này", disabled: busy.value, onClick: () => removeCredit(i.row.original) }, [h(Trash2, { size: 14 })]) },
  ]
  if (t === "old") return [
    { accessorKey: "name", header: "Thành viên", cell: (i: { row: { original: OldSlip } }) => h("span", { class: "pay-who" }, [h("b", i.row.original.name), h("small", i.row.original.email)]) },
    { accessorKey: "amount", header: "Số tiền", cell: cellMoney },
    { accessorKey: "status", header: "Trạng thái", cell: (i: { getValue: () => unknown }) => ({ draft: "Nháp", paid: "Đã chi", cancelled: "Đã hủy" } as Record<string, string>)[String(i.getValue())] ?? String(i.getValue()) },
    { accessorKey: "created_at", header: "Lập lúc", cell: cellStamp },
    { accessorKey: "paid_at", header: "Chi lúc", cell: cellStamp },
  ]
  return [
    { accessorKey: "name", header: "Thành viên", cell: (i: { row: { original: Withdrawal } }) => who(i.row.original.name, i.row.original.code) },
    { accessorKey: "amount", header: "Số tiền", cell: cellMoney },
    { accessorKey: "bank", header: "Về tài khoản", cell: (i: { getValue: () => unknown }) => String(i.getValue() || "—") },
    { accessorKey: "requested_at", header: "Yêu cầu lúc", cell: cellStamp },
    ...(t === "pending"
      ? [{ id: "act", header: "", cell: (i: { row: { original: Withdrawal } }) => h("span", { class: "pay-acts-row" }, [
          h("button", { type: "button", class: "pay-btn pay-btn--ok", disabled: busy.value, onClick: () => decide(i.row.original, "paid") }, "Đã chuyển"),
          h("button", { type: "button", class: "pay-btn", disabled: busy.value, onClick: () => decide(i.row.original, "reject") }, "Từ chối"),
        ]) }]
      : [
          { accessorKey: "status", header: "Trạng thái", cell: (i: { getValue: () => unknown }) => statusText[String(i.getValue())] ?? String(i.getValue()) },
          { accessorKey: "decided_at", header: "Xử lý lúc", cell: cellStamp },
          { accessorKey: "note", header: t === "paid" ? "Mã giao dịch / ghi chú" : "Lý do", cell: (i: { getValue: () => unknown }) => String(i.getValue() || "—") },
        ]),
  ]
})

const busy = ref(false)
async function run(fn: () => Promise<unknown>, done: string) {
  busy.value = true
  try {
    await fn()
    toast({ tone: "success", title: done })
    await client.invalidateQueries({ queryKey: key })
    return true
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thực hiện được") })
    return false
  } finally {
    busy.value = false
  }
}

// Mark a request transferred (optional bank reference) or refuse it (reason required).
const deciding = ref<{ row: Withdrawal; action: "paid" | "reject" } | null>(null)
const decideNote = ref("")
function decide(row: Withdrawal, action: "paid" | "reject") {
  deciding.value = { row, action }
  decideNote.value = ""
}
async function confirmDecide() {
  const d = deciding.value
  if (!d) return
  if (d.action === "reject" && !decideNote.value.trim()) return toast({ tone: "error", title: "Ghi lý do từ chối" })
  const ok = await run(() => api(`/api/v1/withdrawals/${d.row.id}/${d.action}`, { method: "POST", body: { note: decideNote.value } }), d.action === "paid" ? "Đã ghi nhận đã chuyển tiền" : "Đã từ chối, tiền trả lại số dư")
  if (ok) deciding.value = null
}
const removeCredit = (c: Credit) => {
  if (!window.confirm(`Xóa khoản nạp ${formatMinor(c.amount)} kỳ ${c.period} của ${c.name}?`)) return
  void run(() => api(`/api/v1/wallet-credits/${c.id}`, { method: "DELETE" }), "Đã xóa khoản nạp")
}

const minAmount = ref<number | null>(null)
watch(() => data.value?.min_amount, (v) => { minAmount.value = v ?? 0 }, { immediate: true })
const saveMin = () => run(() => api("/api/v1/payout-settings", { method: "PUT", body: { min_amount: minAmount.value ?? 0 } }), "Đã lưu số tiền rút tối thiểu")

// Upload: check first (nothing recorded), then record on confirm.
type ImportRow = { row: number; code: string; name: string; period: string; gross: number; tax: number; amount: number; note: string; status: "ok" | "duplicate" | "error"; error?: string }
type ImportResult = { rows: ImportRow[]; ok: number; duplicate: number; error: number; total: number; committed: boolean }
const fileInput = ref<HTMLInputElement | null>(null)
const upload = ref<{ file: File; result: ImportResult } | null>(null)
async function sendFile(file: File, commit: boolean) {
  const body = new FormData()
  body.append("file", file)
  return (await api<{ data: ImportResult }>(`/api/v1/payouts/import${commit ? "?commit=1" : ""}`, { method: "POST", body })).data
}
async function pickFile(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ""
  if (!file) return
  busy.value = true
  try {
    upload.value = { file, result: await sendFile(file, false) }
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
    const result = await sendFile(upload.value.file, true)
    if (!result.committed) {
      upload.value = { file: upload.value.file, result }
      toast({ tone: "error", title: "File có dòng lỗi, chưa nạp dòng nào" })
      return
    }
    toast({ tone: "success", title: `Đã nạp ${result.ok} khoản · ${formatMinor(result.total)} vào số dư` })
    upload.value = null
    tab.value = "credits"
    await client.invalidateQueries({ queryKey: key })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không nạp được") })
  } finally {
    busy.value = false
  }
}
const importStatus = (r: ImportRow) => (r.status === "ok" ? "Hợp lệ" : r.status === "duplicate" ? "Đã nạp, bỏ qua" : r.error ?? "Lỗi")
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Tài chính" title="Thanh toán" description="Tải file mẫu, điền hoa hồng từng người theo kỳ rồi tải lên: số tiền vào số dư khả dụng của họ. Thành viên tự bấm Rút tiền; anh chuyển khoản rồi bấm Đã chuyển." />
    <section class="nova-card pay-top">
      <div class="pay-stat"><span>Đã nạp</span><b>{{ formatMinor(total.credited) }}</b></div>
      <div class="pay-stat"><span>Còn trong số dư</span><b>{{ formatMinor(total.available) }}</b></div>
      <div class="pay-stat"><span>Chờ chuyển</span><b>{{ formatMinor(total.pending) }}</b></div>
      <div class="pay-stat"><span>Đã chuyển</span><b>{{ formatMinor(total.withdrawn) }}</b></div>
      <div class="pay-acts">
        <a class="btn" href="/api/v1/payouts/template.xlsx" download><Download :size="15" /> Tải file mẫu</a>
        <button type="button" class="btn btn--primary" :disabled="busy" @click="fileInput?.click()"><Upload :size="15" /> Tải lên file hoa hồng</button>
        <input ref="fileInput" type="file" accept=".xlsx,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" hidden @change="pickFile" />
      </div>
      <div class="pay-min">
        <span>Rút tối thiểu</span>
        <div class="pay-min__row"><RateInput v-model="minAmount" kind="fixed" placeholder="0 = không giới hạn" /><button type="button" class="btn" :disabled="busy" @click="saveMin">Lưu</button></div>
      </div>
    </section>
    <nav class="pay-tabs" role="tablist">
      <button v-for="t in tabs" :key="t[0]" type="button" role="tab" :aria-selected="tab === t[0]" @click="tab = t[0]">{{ t[1] }} · {{ t[2] }}</button>
    </nav>
    <DataTable :export-name="`Thanh toán - ${tabs.find((t) => t[0] === tab)?.[1] ?? ''}`" :rows="rows" :columns="columns as unknown as ColumnDef<Record<string, unknown>, unknown>[]" :loading="admin.isPending.value" empty-title="Chưa có gì ở đây" :empty-body="tab === 'pending' ? 'Chưa có ai yêu cầu rút tiền.' : tab === 'credits' || tab === 'balances' ? 'Tải file hoa hồng lên để nạp số dư cho thành viên.' : 'Không có mục nào.'" />

    <FormDialog v-if="deciding" :open="Boolean(deciding)" :title="deciding.action === 'paid' ? 'Xác nhận đã chuyển tiền' : 'Từ chối yêu cầu rút tiền'" :description="`${deciding.row.name} · ${formatMinor(deciding.row.amount)} · ${deciding.row.bank}`" @update:open="(v) => { if (!v) deciding = null }">
      <div class="slip">
        <Field :label="deciding.action === 'paid' ? 'Mã giao dịch / ghi chú (không bắt buộc)' : 'Lý do từ chối *'"><Input v-model="decideNote" /></Field>
        <p v-if="deciding.action === 'reject'" class="slip__note">Số tiền trả lại số dư khả dụng của thành viên.</p>
        <div class="slip__acts">
          <button type="button" class="btn" :disabled="busy" @click="deciding = null"><X :size="15" /> Đóng</button>
          <button type="button" class="btn btn--primary" :disabled="busy" @click="confirmDecide"><CheckCheck :size="15" /> {{ deciding.action === "paid" ? "Đã chuyển" : "Từ chối" }}</button>
        </div>
      </div>
    </FormDialog>

    <FormDialog v-if="upload" :open="Boolean(upload)" size="lg" :title="`Kiểm tra file · ${upload.file.name}`" :description="`${upload.result.ok} dòng hợp lệ · ${formatMinor(upload.result.total)} · ${upload.result.duplicate} dòng đã nạp · ${upload.result.error} dòng lỗi`" @update:open="(v) => { if (!v) upload = null }">
      <div class="slip">
        <p v-if="!upload.result.rows.length" class="slip__note">Không có dòng nào điền "Số tiền khả dụng".</p>
        <div v-else class="imp-wrap">
          <table class="slip__table">
            <thead><tr><th>Dòng</th><th>Mã NV</th><th>Họ tên</th><th>Kỳ</th><th class="num">Khả dụng</th><th>Kết quả</th></tr></thead>
            <tbody>
              <tr v-for="r in upload.result.rows" :key="r.row" :class="`imp--${r.status}`">
                <td>{{ r.row }}</td><td>{{ r.code || "—" }}</td><td>{{ r.name || "—" }}</td><td>{{ r.period || "—" }}</td>
                <td class="num">{{ r.amount ? formatMinor(r.amount) : "—" }}</td>
                <td class="imp-status">{{ importStatus(r) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="upload.result.error" class="imp-warn">Sửa các dòng lỗi trong file rồi tải lên lại. Chưa dòng nào được nạp.</p>
        <div class="slip__acts">
          <button type="button" class="btn" :disabled="busy" @click="upload = null">Đóng</button>
          <button type="button" class="btn btn--primary" :disabled="busy || upload.result.error > 0 || !upload.result.ok" @click="commitFile"><CheckCheck :size="15" /> Nạp {{ upload.result.ok }} khoản vào số dư</button>
        </div>
      </div>
    </FormDialog>
  </div>
</template>
<style scoped>
.pay-top { display: grid; grid-template-columns: repeat(4, minmax(120px, 1fr)) auto; gap: 16px; align-items: center; }
.pay-stat { display: grid; gap: 2px; }
.pay-stat span, .pay-min > span { font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle)); }
.pay-stat b { font-size: 1.2rem; color: var(--hub-text, inherit); }
.pay-acts { display: flex; flex-wrap: wrap; gap: 8px; justify-content: flex-end; }
.pay-acts .btn { width: auto !important; display: inline-flex; gap: 6px; align-items: center; text-decoration: none; white-space: nowrap; }
.pay-min { grid-column: 1 / -1; display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.pay-min__row { display: grid; grid-template-columns: minmax(160px, 220px) auto; gap: 6px; }
.pay-min__row .btn { width: auto !important; white-space: nowrap; }
.pay-tabs { display: flex; flex-wrap: wrap; gap: 4px; padding: 4px; border-radius: 18px; background: color-mix(in srgb, currentColor 5%, transparent); justify-self: start; }
.pay-tabs button { padding: 8px 16px; border: 0; border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .9rem; cursor: pointer; }
.pay-tabs button[aria-selected="true"] { background: var(--hub-accent, #6d4aff); color: #fff !important; font-weight: 600; }
:deep(.pay-who) { display: grid; }
:deep(.pay-who small) { color: var(--hub-muted, var(--color-body-subtle)); font-size: .76rem; font-family: ui-monospace, monospace; }
:deep(.pay-acts-row) { display: inline-flex; gap: 6px; }
:deep(.pay-btn) { padding: 5px 12px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; font: inherit; font-size: .82rem; cursor: pointer; white-space: nowrap; }
:deep(.pay-btn--ok) { background: var(--hub-accent, #6d4aff); border-color: transparent; color: #fff; font-weight: 600; }
:deep(.pay-icon) { display: grid; place-items: center; width: 30px; height: 30px; border-radius: 8px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: inherit; cursor: pointer; }
.slip { display: grid; gap: 12px; }
.slip__table { width: 100%; border-collapse: collapse; font-size: .86rem; }
.slip__table th, .slip__table td { padding: 7px 8px; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); text-align: left; }
.slip__table .num { text-align: right; white-space: nowrap; }
.slip__acts { display: flex; flex-wrap: wrap; gap: 8px; justify-content: flex-end; }
.slip__acts .btn { width: auto !important; display: inline-flex; gap: 6px; align-items: center; }
.slip__note { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; }
.imp-wrap { max-height: 55vh; overflow: auto; }
.imp-status { white-space: normal; min-width: 160px; }
.imp--error .imp-status { color: #dc2626; font-weight: 600; }
.imp--duplicate .imp-status { color: var(--hub-muted, var(--color-body-subtle)); }
.imp--ok .imp-status { color: #16a34a; }
.imp-warn { margin: 0; color: #dc2626; font-size: .88rem; }
@media (max-width: 900px) {
  .pay-top { grid-template-columns: 1fr 1fr; }
  .pay-acts { grid-column: 1 / -1; justify-content: stretch; }
  .pay-acts .btn { flex: 1; justify-content: center; }
}
</style>
