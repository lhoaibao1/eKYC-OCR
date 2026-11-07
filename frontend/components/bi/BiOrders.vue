<script setup lang="ts">
import BiSkeleton from "./BiSkeleton.vue"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Download, Paperclip, Plus, Printer } from "lucide-vue-next"
import BiDialog from "./BiDialog.vue"
import BiSelect from "./BiSelect.vue"
import BiColumns from "./BiColumns.vue"
import { useMyColumns } from "~/composables/useMyColumns"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { type BiFile, day, fileUrl, full, monthLabel, today, uploadFinanceFile } from "~/lib/bi"

// Lệnh chi: members' withdrawal requests grouped into one payment order. Kế toán lập (nháp) → trình duyệt → Giám đốc
// duyệt / từ chối (the Giám đốc may approve their own — owner, 2026-10-31) → Techcombank batch file + UNC per person → chuyển tiền → "Đã chi" with the bank
// reference and the bank's UNC attached; every request is then marked paid and the member told. Backend:
// payment_orders.go.
type Order = {
  id: string; code: string; period?: string; status: "draft" | "submitted" | "approved" | "rejected" | "paid" | "cancelled"; status_label: string; note: string
  created_by: string; created_at: string; decided_by: string; decided_at: string | null; decision_note: string; paid_by: string; paid_on?: string; bank_ref: string
  lines: number; amount: number; tax: number; net: number; files: BiFile[] | null
  can_submit: boolean; can_cancel: boolean; can_decide: boolean; can_pay: boolean; own: boolean
}
type Line = { withdrawal_id: string; statement_id?: string; kind?: "withdrawal" | "statement"; period?: string; name: string; code: string; amount: number; tax: number; net: number; bank_name: string; bank_account_number: string; bank_account_name: string; withdrawal_status: string; open: boolean }
type Candidate = { id: string; kind?: "withdrawal" | "statement"; period?: string; name: string; code: string; amount: number; tax: number; net: number; bank_name: string; bank_account_number: string; bank_account_name: string; requested_at: string; bank_ready: boolean }
const ST: Record<Order["status"], string> = { draft: "s-draft", submitted: "s-sent", approved: "s-ok", rejected: "s-bad", paid: "s-lock", cancelled: "s-draft" }

const client = useQueryClient(),owner=useBiOwner()
const orders = useQuery({ queryKey: computed(()=>["/api/v1/tenant/finance/orders",owner.value]), queryFn: () => api<{ data: { orders: Order[]; can_make: boolean; can_approve: boolean } }>("/api/v1/tenant/finance/orders") })
const canMake = computed(() => orders.data.value?.data.can_make ?? false)
const filter = ref<"" | Order["status"]>("")
const list = computed(() => (orders.data.value?.data.orders ?? []).filter((o) => !filter.value || o.status === filter.value))
const waiting = computed(() => (orders.data.value?.data.orders ?? []).filter((o) => o.can_decide).length)
const refresh = () => Promise.all(["/api/v1/tenant/finance/orders", "/api/v1/tenant/finance/payout-candidates"].map((k) => client.invalidateQueries({ queryKey: [k] })))

// ---- lập lệnh chi ----
const making = ref(false)
const candidates = useQuery({ queryKey: computed(()=>["/api/v1/tenant/finance/payout-candidates",owner.value]), queryFn: () => api<{ data: Candidate[] }>("/api/v1/tenant/finance/payout-candidates"), enabled: making })
const chosen = reactive(new Set<string>())
// Kỳ chi (owner, 2026-11-03: "tạo lệnh chi kỳ mấy tháng mấy"): the month the order pays. Statements are listed for that
// month only; withdrawal requests have no month and are always listed.
const newNote = ref("")
const period = ref("")
const periods = computed(() => [...new Set((candidates.data.value?.data ?? []).filter((c) => c.kind === "statement" && c.period).map((c) => c.period!))].sort().reverse())
const shown = computed(() => (candidates.data.value?.data ?? []).filter((c) => c.kind !== "statement" || c.period === period.value))
watch(periods, (list) => { if (!list.includes(period.value)) period.value = list[0] ?? "" }, { immediate: true })
watch(period, (p, old) => {
  if (p === old) return
  for (const k of [...chosen]) if (k.startsWith("statement:")) chosen.delete(k)
  if (p && (!newNote.value || newNote.value.startsWith("Chi kỳ "))) newNote.value = `Chi kỳ ${monthLabel(p)}`
}, { immediate: true })
const ready = computed(() => shown.value.filter((c) => c.bank_ready))
const key = (c: Candidate) => `${c.kind || "withdrawal"}:${c.id}`
const chosenNet = computed(() => shown.value.filter((c) => chosen.has(key(c))).reduce((n, c) => n + c.net, 0))
const allChosen = computed(() => ready.value.length > 0 && ready.value.every((c) => chosen.has(key(c))))
function chooseAll() { if (allChosen.value) chosen.clear(); else for (const c of ready.value) chosen.add(key(c)) }
const busy = ref(false)
async function create() {
  busy.value = true
  try {
    const res = await api<{ data: { id: string; code: string } }>("/api/v1/tenant/finance/orders", { method: "POST", body: { withdrawal_ids: [...chosen].filter((k) => k.startsWith("withdrawal:")).map((k) => k.slice(11)), statement_ids: [...chosen].filter((k) => k.startsWith("statement:")).map((k) => k.slice(10)), period: period.value, note: newNote.value } })
    chosen.clear()
    newNote.value = ""
    making.value = false
    await refresh()
    openId.value = res.data.id
    toast({ tone: "success", title: `Đã lập ${res.data.code}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lập được lệnh chi") })
  } finally {
    busy.value = false
  }
}

// ---- một lệnh chi ----
const openId = ref("")
const cur = computed(() => (orders.data.value?.data.orders ?? []).find((o) => o.id === openId.value))
const lines = useQuery({
  queryKey: computed(() => ["/api/v1/tenant/finance/orders",owner.value, openId.value, "lines"]),
  queryFn: () => api<{ data: Line[] }>(`/api/v1/tenant/finance/orders/${openId.value}/lines`),
  enabled: computed(() => Boolean(openId.value)),
})
// Lịch sử xử lý (owner, 2026-10-31: "Lệnh chi vẫn chưa có Lịch sử xử lý như Đối soát"): every step of the order,
// oldest first, from the audit log (backend payment_order_history.go).
type OrderStep = { at: string; action: string; label: string; by: string; detail: string }
const history = useQuery({
  queryKey: computed(() => ["/api/v1/tenant/finance/orders", owner.value, openId.value, "history"]),
  queryFn: () => api<{ data: OrderStep[] }>(`/api/v1/tenant/finance/orders/${openId.value}/history`),
  enabled: computed(() => Boolean(openId.value)),
})
const STEP_TONE: Record<string, string> = { "finance.order.create": "#605E5C", "finance.order.submit": "#118DFF", "finance.order.approve": "#107C10", "finance.order.reject": "#A4262C", "finance.order.cancel": "#A4262C", "finance.order.paid": "#107C10", "finance.order.bankfile": "#8764B8", "finance.order.file": "#605E5C" }
const stepWhen = (iso: string) => new Date(iso).toLocaleString("vi-VN", { hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit", year: "numeric" })
async function step(action: "submit" | "approve" | "reject" | "cancel") {
  const o = cur.value
  if (!o) return
  let note = ""
  if (action === "reject") {
    const v = await askText({ kind: "danger", title: `Từ chối ${o.code}`, input: { label: "Lý do từ chối", required: true, multiline: true }, ok: "Từ chối" })
    if (v == null || !v.trim()) return
    note = v
  } else {
    const text = { submit: `Trình duyệt ${o.code}: ${o.lines} người, chuyển ${full(o.net)} đ?`, approve: `Duyệt ${o.code}: chuyển ${full(o.net)} đ cho ${o.lines} người?`, cancel: `Hủy ${o.code}? Các yêu cầu rút tiền trở lại danh sách chờ.` }[action]
    if (!(await askConfirm({ kind: action === "cancel" ? "danger" : action === "approve" ? "money" : "send", title: text, ok: { submit: "Trình duyệt", approve: "Duyệt", cancel: "Hủy lệnh" }[action] }))) return
  }
  busy.value = true
  try {
    await api(`/api/v1/tenant/finance/orders/${o.id}/${action}`, { method: "POST", body: { note } })
    await refresh()
    toast({ tone: "success", title: { submit: "Đã trình duyệt", approve: "Đã duyệt", reject: "Đã từ chối", cancel: "Đã hủy lệnh chi" }[action] })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không thực hiện được") })
  } finally {
    busy.value = false
  }
}
// Xác nhận đã chi in a dialog (owner, 2026-11-01: "bấm vào … nó hiện ra popup hỏi mới đúng").
const pay = reactive({ day: today(), ref: "", note: "" }), paying = ref(false)
async function markPaid() {
  const o = cur.value
  if (!o || !pay.ref.trim()) return void toast({ tone: "error", title: "Nhập số tham chiếu ngân hàng" })
  busy.value = true
  try {
    const res = await api<{ data: { paid: number; skipped: number } }>(`/api/v1/tenant/finance/orders/${o.id}/paid`, { method: "POST", body: { paid_on: pay.day, bank_ref: pay.ref.trim(), note: pay.note.trim() } })
    Object.assign(pay, { ref: "", note: "" })
    paying.value = false
    await refresh()
    toast({ tone: res.data.skipped ? "error" : "success", title: `Đã chi ${res.data.paid} người${res.data.skipped ? ` · ${res.data.skipped} yêu cầu không còn chờ, đã bỏ qua` : ""}` })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không ghi nhận được") })
  } finally {
    busy.value = false
  }
}
async function bankFile() {
  const o = cur.value
  if (!o) return
  try {
    const res = await fetch(`/api/v1/tenant/finance/orders/${o.id}/bank-file`, { credentials: "include" })
    if (!res.ok) throw new Error((await res.json().catch(() => ({})))?.error?.message || "Không xuất được file")
    const a = document.createElement("a")
    a.href = URL.createObjectURL(await res.blob())
    // The server's name: letters, digits and "_" only, as Techcombank accepts (payment_orders.go tcbFileName).
    a.download = /filename="([A-Za-z0-9_]+\.xlsx)"/.exec(res.headers.get("Content-Disposition") || "")?.[1] || `${o.code.replace(/[^A-Za-z0-9]/g, "")}_TCB.xlsx`
    a.click()
    setTimeout(() => URL.revokeObjectURL(a.href), 2000)
    void history.refetch()
  } catch (err) {
    // The server's own reason (e.g. the company account is missing), not just "could not export".
    toast({ tone: "error", title: err instanceof Error && err.message ? err.message : errorMessage(err, "Không xuất được file") })
  }
}
async function attach(e: Event) {
  const input = e.target as HTMLInputElement
  const f = input.files?.[0]
  if (!f || !cur.value) return
  try {
    await uploadFinanceFile("order", cur.value.id, f)
    await client.invalidateQueries({ queryKey: ["/api/v1/tenant/finance/orders"] })
    toast({ tone: "success", title: "Đã tải UNC / chứng từ" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tải được file") })
  } finally {
    input.value = ""
  }
}
// Columns each person picks for themselves (owner, 2026-11-07: "làm tất cả các modules"). Bank / UNC files stay full.
const candCols = useMyColumns("ds.orders.candidates", [{ key: "name", label: "Thành viên", required: true }, { key: "code", label: "Mã" }, { key: "kind", label: "Loại" }, { key: "requested_at", label: "Ngày yêu cầu / chốt" }, { key: "amount", label: "Số rút", cls: "n" }, { key: "tax", label: "Thuế TNCN", cls: "n" }, { key: "net", label: "Thực chuyển", cls: "n" }, { key: "bank_name", label: "Ngân hàng" }, { key: "bank_account_number", label: "Số tài khoản" }, { key: "bank_account_name", label: "Chủ tài khoản" }])
const orderCols = useMyColumns("ds.orders", [{ key: "code", label: "Số lệnh", required: true }, { key: "period", label: "Kỳ chi" }, { key: "created_at", label: "Ngày lập" }, { key: "created_by", label: "Người lập" }, { key: "lines", label: "Số người", cls: "n" }, { key: "net", label: "Thực chuyển", cls: "n" }, { key: "status", label: "Trạng thái" }, { key: "decided_by", label: "Người duyệt" }, { key: "bank_ref", label: "Tham chiếu NH" }])
const lineCols = useMyColumns("ds.orders.lines", [{ key: "name", label: "Thành viên", required: true }, { key: "code", label: "Mã" }, { key: "kind", label: "Loại" }, { key: "bank_name", label: "Ngân hàng" }, { key: "bank_account_number", label: "Số tài khoản" }, { key: "bank_account_name", label: "Chủ tài khoản" }, { key: "amount", label: "Số tiền", cls: "n" }, { key: "tax", label: "Thuế TNCN", cls: "n" }, { key: "net", label: "Thực chuyển", cls: "n" }, { key: "status", label: "Trạng thái" }])
</script>

<template>
  <div class="bi-page"><BiSkeleton v-if="orders.isPending.value" /><p v-else-if="orders.isError.value" class="bi-notice is-error" role="alert">{{(orders.error.value as Error).message}}</p>
    <section class="v">
      <p v-if="orders.data.value && !canMake" class="bi-notice is-warning">Tài khoản này chưa được giao quyền lập lệnh chi. Giám đốc (người duyệt) hoặc admin vào Cài đặt → Lệnh chi &amp; UNC để chọn người lập lệnh.</p>
      <header class="v-h">
        <h4>Lệnh chi<template v-if="waiting"> · <span class="warn">{{ waiting }} lệnh chờ bạn duyệt</span></template></h4>
        <div class="frm-inline">
          <BiSelect v-model="filter" label="Trạng thái lệnh chi" placeholder="Tất cả trạng thái" clearable :options="[{value:'draft',label:'Nháp'},{value:'submitted',label:'Chờ duyệt'},{value:'approved',label:'Đã duyệt'},{value:'paid',label:'Đã chi'},{value:'rejected',label:'Từ chối'},{value:'cancelled',label:'Đã hủy'}]"/>
          <BiColumns :cols="orderCols" />
          <button v-if="canMake" type="button" class="pay-btn" @click="making = true"><Plus :size="14" /> Tạo lệnh chi</button>
        </div>
      </header>

      <BiDialog v-if="making" wide title="Tạo lệnh chi" sub="Chọn kỳ chi (tháng / năm), rồi chọn đối soát nhân sự đã chốt của kỳ đó và các yêu cầu rút tiền đang chờ để gom vào một lệnh chi (nháp), rồi trình Giám đốc duyệt. Đối soát đã chốt không cần gửi mail. Người chưa có đủ tài khoản ngân hàng không chọn được." :busy="busy" @close="making = false">
      <div class="mk">
        <div class="frm-inline" style="margin-bottom: 8px">
          <BiSelect v-model="period" show-label label="Kỳ chi (tháng / năm) *" :options="periods.map((m) => ({ value: m, label: monthLabel(m) }))" :placeholder="periods.length ? 'Chọn kỳ chi' : 'Chưa có đối soát đã chốt'" />
          <span class="bi-muted">Đối soát nhân sự đã chốt của kỳ này: <b>{{ shown.filter((c) => c.kind === "statement").length }}</b> · yêu cầu rút tiền đang chờ: <b>{{ shown.filter((c) => c.kind !== "statement").length }}</b></span>
          <BiColumns :cols="candCols" />
        </div>
        <div class="v-scroll" style="max-height: 320px">
          <table class="v-table v-table--sticky">
            <thead><tr><th class="chk"><input type="checkbox" :checked="allChosen" aria-label="Chọn tất cả" @change="chooseAll" /></th><th v-for="col in candCols.shown" :key="col.key" :class="col.cls">{{ col.label }}</th></tr></thead>
            <tbody>
              <tr v-for="c in shown" :key="key(c)" :class="{ picked: chosen.has(key(c)), dim: !c.bank_ready }">
                <td class="chk"><input type="checkbox" :disabled="!c.bank_ready" :checked="chosen.has(key(c))" :aria-label="`Chọn ${c.name}`" @change="chosen.has(key(c)) ? chosen.delete(key(c)) : chosen.add(key(c))" /></td>
                <template v-for="col in candCols.shown" :key="col.key">
                <td v-if="col.key === 'name'">{{ c.name }}</td>
                <td v-else-if="col.key === 'code'">{{ c.code }}</td>
                <td v-else-if="col.key === 'kind'"><span class="st" :class="c.kind === 'statement' ? 's-ok' : 's-sent'">{{ c.kind === "statement" ? `Đối soát ${c.period || ""}` : "Rút tiền" }}</span></td>
                <td v-else-if="col.key === 'requested_at'">{{ day(c.requested_at) }}</td>
                <td v-else-if="col.key === 'amount'" class="n">{{ full(c.amount) }}</td>
                <td v-else-if="col.key === 'tax'" class="n">{{ full(c.tax) }}</td>
                <td v-else-if="col.key === 'net'" class="n"><b>{{ full(c.net) }}</b></td>
                <td v-else-if="col.key === 'bank_name'">{{ c.bank_name || "—" }}</td>
                <td v-else-if="col.key === 'bank_account_number'">{{ c.bank_account_number || "—" }}</td>
                <td v-else-if="col.key === 'bank_account_name'">{{ c.bank_account_name || "—" }}</td>
                </template>
              </tr>
              <tr v-if="!shown.length"><td :colspan="candCols.colspan(1)" class="v-empty">Kỳ này chưa có đối soát đã chốt nào và không có yêu cầu rút tiền đang chờ. Vào Đối soát nhân sự → Chốt trước.</td></tr>
            </tbody>
          </table>
        </div>
        <div class="frm-act">
          <label class="pay-note">Ghi chú <input v-model="newNote" maxlength="300" placeholder="VD: Chi hoa hồng đợt 2 tháng 10" /></label>
          <span class="pay-sum">Chọn <b>{{ chosen.size }}</b> khoản · thực chuyển <b>{{ full(chosenNet) }} đ</b></span>
        </div>
      </div>
      <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="making = false">Hủy</button><button type="button" class="pay-btn" :disabled="busy || !chosen.size || ([...chosen].some((k) => k.startsWith('statement:')) && !period)" @click="create">Tạo lệnh chi (nháp)</button></template>
      </BiDialog>

      <div class="v-scroll" style="max-height: 300px">
        <table class="v-table v-table--sticky">
          <thead><tr><th v-for="col in orderCols.shown" :key="col.key" :class="col.cls">{{ col.label }}</th></tr></thead>
          <tbody>
            <tr v-for="o in list" :key="o.id" class="row-click" :class="{ picked: o.id === openId }" @click="openId = o.id">
              <template v-for="col in orderCols.shown" :key="col.key">
              <td v-if="col.key === 'code'"><b>{{ o.code }}</b></td>
              <td v-else-if="col.key === 'period'">{{ o.period ? monthLabel(o.period) : "—" }}</td>
              <td v-else-if="col.key === 'created_at'">{{ day(o.created_at) }}</td>
              <td v-else-if="col.key === 'created_by'">{{ o.created_by }}</td>
              <td v-else-if="col.key === 'lines'" class="n">{{ o.lines }}</td>
              <td v-else-if="col.key === 'net'" class="n">{{ full(o.net) }}</td>
              <td v-else-if="col.key === 'status'"><span class="st" :class="ST[o.status]">{{ o.status_label }}</span><span v-if="o.can_decide" class="st s-sent" style="margin-left: 4px">Cần bạn duyệt</span></td>
              <td v-else-if="col.key === 'decided_by'">{{ o.decided_by }}</td>
              <td v-else-if="col.key === 'bank_ref'">{{ o.bank_ref }}</td>
              </template>
            </tr>
            <tr v-if="!list.length"><td :colspan="orderCols.colspan()" class="v-empty">Chưa có lệnh chi.<template v-if="canMake"> Bấm “Tạo lệnh chi” để lập lệnh cho một kỳ.</template></td></tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- Chi tiết lệnh chi: popup rộng, như mọi hộp thoại của app (owner, 2026-11-03: bấm xem thì hiện popup cho gọn). -->
    <BiDialog v-if="cur" wide :title="`${cur.code} · ${cur.status_label}`" :sub="`${cur.period ? 'Kỳ ' + monthLabel(cur.period) + ' · ' : ''}${cur.lines} khoản · thực chuyển ${full(cur.net)} đ (số tiền ${full(cur.amount)} − thuế ${full(cur.tax)})`" @close="openId = ''">
      <div v-if="cur.status === 'approved' || cur.status === 'paid'" class="frm-acts" style="margin-bottom: 8px">
        <button type="button" class="link-btn" @click="bankFile"><Download :size="14" /> File chuyển tiền Techcombank</button>
        <a class="link-btn" :href="`/unc?order=${cur.id}`" target="_blank" rel="noopener"><Printer :size="14" /> In UNC từng người</a>
      </div>
      <p class="pay-hint">
        Lập bởi {{ cur.created_by }} lúc {{ new Date(cur.created_at).toLocaleString("vi-VN") }}<template v-if="cur.note"> · {{ cur.note }}</template>
        <template v-if="cur.decided_by"> · {{ cur.status === "rejected" ? "Từ chối" : "Duyệt" }} bởi {{ cur.decided_by }}<template v-if="cur.decision_note">: {{ cur.decision_note }}</template></template>
        <template v-if="cur.status === 'paid'"> · Đã chi ngày {{ day(cur.paid_on || "") }} bởi {{ cur.paid_by }}, tham chiếu {{ cur.bank_ref }}</template>
      </p>
      <div class="frm-act">
        <span class="files">
          <a v-for="f in cur.files ?? []" :key="f.id" :href="fileUrl(f.id)" target="_blank" rel="noopener"><Paperclip :size="13" />{{ f.name }}</a>
          <label v-if="cur.status !== 'cancelled' && cur.status !== 'rejected'" class="add">+ UNC ngân hàng / chứng từ<input type="file" accept=".pdf,.png,.jpg,.jpeg,.webp,.xlsx,.docx" @change="attach" /></label>
        </span>
        <span class="frm-acts">
          <button v-if="cur.can_cancel" type="button" class="ghost-btn" :disabled="busy" @click="step('cancel')">Hủy lệnh</button>
          <button v-if="cur.can_submit" type="button" class="pay-btn" :disabled="busy" @click="step('submit')">Trình duyệt</button>
          <button v-if="cur.can_decide" type="button" class="ghost-btn" :disabled="busy" @click="step('reject')">Từ chối</button>
          <button v-if="cur.can_decide" type="button" class="pay-btn" :disabled="busy" @click="step('approve')">Duyệt chi</button>
        </span>
      </div>
      <div v-if="cur.can_pay" class="pay-bar"><span>Lệnh đã duyệt: chuyển tiền xong thì ghi nhận đã chi.</span><button type="button" class="pay-btn" :disabled="busy" @click="paying = true">Xác nhận đã chi…</button></div>
      <BiDialog v-if="paying" :title="`Xác nhận đã chi ${cur.code}`" :sub="`Đã chuyển ${full(cur.net)} đ cho ${cur.lines} khoản. Các yêu cầu rút tiền và đối soát trong lệnh chuyển sang đã chi, thành viên được báo.`" :busy="busy" @close="paying = false">
        <div class="frm od-pay"><label>Ngày chuyển *<input v-model="pay.day" type="date" :max="today()" /></label><label>Số tham chiếu NH *<input v-model="pay.ref" maxlength="80" placeholder="Mã lô / mã giao dịch Techcombank" /></label><label class="wide">Ghi chú<input v-model="pay.note" maxlength="200" /></label></div>
        <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="paying = false">Hủy</button><button type="button" class="pay-btn" :disabled="busy || !pay.ref.trim()" @click="markPaid">Đã chi {{ full(cur.net) }} đ</button></template>
      </BiDialog>
      <div class="bi-cols-bar"><BiColumns :cols="lineCols" /></div>
      <div class="v-scroll" style="max-height: 360px">
        <table class="v-table v-table--sticky">
          <thead><tr><th v-for="col in lineCols.shown" :key="col.key" :class="col.cls">{{ col.label }}</th></tr></thead>
          <tbody>
            <tr v-for="l in lines.data.value?.data ?? []" :key="l.statement_id && l.kind === 'statement' ? l.statement_id : l.withdrawal_id">
              <template v-for="col in lineCols.shown" :key="col.key">
              <td v-if="col.key === 'name'">{{ l.name }}</td>
              <td v-else-if="col.key === 'code'">{{ l.code }}</td>
              <td v-else-if="col.key === 'kind'">{{ l.kind === "statement" ? `Đối soát ${l.period || ""}` : "Rút tiền" }}</td>
              <td v-else-if="col.key === 'bank_name'">{{ l.bank_name }}</td>
              <td v-else-if="col.key === 'bank_account_number'">{{ l.bank_account_number }}</td>
              <td v-else-if="col.key === 'bank_account_name'">{{ l.bank_account_name }}</td>
              <td v-else-if="col.key === 'amount'" class="n">{{ full(l.amount) }}</td>
              <td v-else-if="col.key === 'tax'" class="n">{{ full(l.tax) }}</td>
              <td v-else-if="col.key === 'net'" class="n"><b>{{ full(l.net) }}</b></td>
              <td v-else-if="col.key === 'status'">{{ { pending: "Đang chờ", paid: "Đã trả", rejected: "Từ chối", cancelled: "Đã hủy" }[l.withdrawal_status] || l.withdrawal_status }}</td>
              </template>
            </tr>
          </tbody>
        </table>
      </div>
      <h4 class="oh-title">Lịch sử xử lý</h4>
      <p v-if="history.isError.value" class="bi-notice is-error" role="alert">{{ (history.error.value as Error).message }}</p>
      <p v-else-if="history.data.value && !history.data.value.data.length" class="bi-muted">Chưa có bước xử lý nào được ghi.</p>
      <ol v-else class="oh">
        <li v-for="(h, i) in history.data.value?.data ?? []" :key="i" :style="{ '--tone': STEP_TONE[h.action] || '#605E5C' }">
          <b>{{ h.label }}</b>
          <span class="bi-muted">{{ stepWhen(h.at) }}<template v-if="h.by"> · {{ h.by }}</template><template v-if="h.detail"> · {{ h.detail }}</template></span>
        </li>
      </ol>
    </BiDialog>
  </div>
</template>
<style scoped>
.oh-title{margin:18px 0 10px;font-size:14px;font-weight:600;color:#252423!important}.oh{list-style:none;margin:0;padding:0 0 0 14px;border-left:2px solid #E1DFDD;display:grid;gap:12px}.oh li{position:relative;display:grid;gap:2px;font-size:13px}.oh li::before{content:"";position:absolute;left:-20px;top:4px;width:10px;height:10px;border-radius:50%;background:var(--tone);box-shadow:0 0 0 2px #fff}.oh b{color:var(--tone);font-weight:600}
.od-pay { grid-template-columns: 1fr 1fr !important; } .od-pay label.wide { grid-column: 1 / -1; }
</style>
