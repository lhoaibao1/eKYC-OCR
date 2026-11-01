<script setup lang="ts">
import BiSkeleton from "./BiSkeleton.vue"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Download, Paperclip, Plus, Printer } from "lucide-vue-next"
import BiDialog from "./BiDialog.vue"
import BiSelect from "./BiSelect.vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { type BiFile, day, fileUrl, full, today, uploadFinanceFile } from "~/lib/bi"

// Lệnh chi: members' withdrawal requests grouped into one payment order. Kế toán lập (nháp) → trình duyệt → Giám đốc
// duyệt / từ chối (the Giám đốc may approve their own — owner, 2026-10-31) → Techcombank batch file + UNC per person → chuyển tiền → "Đã chi" with the bank
// reference and the bank's UNC attached; every request is then marked paid and the member told. Backend:
// payment_orders.go.
type Order = {
  id: string; code: string; status: "draft" | "submitted" | "approved" | "rejected" | "paid" | "cancelled"; status_label: string; note: string
  created_by: string; created_at: string; decided_by: string; decided_at: string | null; decision_note: string; paid_by: string; paid_on?: string; bank_ref: string
  lines: number; amount: number; tax: number; net: number; files: BiFile[] | null
  can_submit: boolean; can_cancel: boolean; can_decide: boolean; can_pay: boolean; own: boolean
}
type Line = { withdrawal_id: string; name: string; code: string; amount: number; tax: number; net: number; bank_name: string; bank_account_number: string; bank_account_name: string; withdrawal_status: string; open: boolean }
type Candidate = { id: string; name: string; code: string; amount: number; tax: number; net: number; bank_name: string; bank_account_number: string; bank_account_name: string; requested_at: string; bank_ready: boolean }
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
const ready = computed(() => (candidates.data.value?.data ?? []).filter((c) => c.bank_ready))
const chosenNet = computed(() => (candidates.data.value?.data ?? []).filter((c) => chosen.has(c.id)).reduce((n, c) => n + c.net, 0))
const allChosen = computed(() => ready.value.length > 0 && ready.value.every((c) => chosen.has(c.id)))
function chooseAll() { if (allChosen.value) chosen.clear(); else for (const c of ready.value) chosen.add(c.id) }
const newNote = ref("")
const busy = ref(false)
async function create() {
  busy.value = true
  try {
    const res = await api<{ data: { id: string; code: string } }>("/api/v1/tenant/finance/orders", { method: "POST", body: { withdrawal_ids: [...chosen], note: newNote.value } })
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
</script>

<template>
  <div class="bi-page bi-split"><BiSkeleton v-if="orders.isPending.value" /><p v-else-if="orders.isError.value" class="bi-notice is-error" role="alert">{{(orders.error.value as Error).message}}</p>
    <section class="v">
      <header class="v-h">
        <h4>Lệnh chi<template v-if="waiting"> · <span class="warn">{{ waiting }} lệnh chờ bạn duyệt</span></template></h4>
        <div class="frm-inline">
          <BiSelect v-model="filter" label="Trạng thái lệnh chi" placeholder="Tất cả trạng thái" clearable :options="[{value:'draft',label:'Nháp'},{value:'submitted',label:'Chờ duyệt'},{value:'approved',label:'Đã duyệt'},{value:'paid',label:'Đã chi'},{value:'rejected',label:'Từ chối'},{value:'cancelled',label:'Đã hủy'}]"/>
          <button v-if="canMake" type="button" class="pay-btn" @click="making = true"><Plus :size="14" /> Lập lệnh chi</button>
        </div>
      </header>

      <BiDialog v-if="making" wide title="Lập lệnh chi" sub="Chọn các yêu cầu rút tiền đang chờ để gom vào một lệnh chi (nháp), rồi trình Giám đốc duyệt. Người chưa có đủ tài khoản ngân hàng không chọn được." :busy="busy" @close="making = false">
      <div class="mk">
        <div class="v-scroll" style="max-height: 320px">
          <table class="v-table v-table--sticky">
            <thead><tr><th class="chk"><input type="checkbox" :checked="allChosen" aria-label="Chọn tất cả" @change="chooseAll" /></th><th>Thành viên</th><th>Mã</th><th>Ngày yêu cầu</th><th class="n">Số rút</th><th class="n">Thuế TNCN</th><th class="n">Thực chuyển</th><th>Ngân hàng</th><th>Số tài khoản</th><th>Chủ tài khoản</th></tr></thead>
            <tbody>
              <tr v-for="c in candidates.data.value?.data ?? []" :key="c.id" :class="{ picked: chosen.has(c.id), dim: !c.bank_ready }">
                <td class="chk"><input type="checkbox" :disabled="!c.bank_ready" :checked="chosen.has(c.id)" :aria-label="`Chọn ${c.name}`" @change="chosen.has(c.id) ? chosen.delete(c.id) : chosen.add(c.id)" /></td>
                <td>{{ c.name }}</td><td>{{ c.code }}</td><td>{{ day(c.requested_at) }}</td><td class="n">{{ full(c.amount) }}</td><td class="n">{{ full(c.tax) }}</td><td class="n"><b>{{ full(c.net) }}</b></td>
                <td>{{ c.bank_name || "—" }}</td><td>{{ c.bank_account_number || "—" }}</td><td>{{ c.bank_account_name || "—" }}</td>
              </tr>
              <tr v-if="!(candidates.data.value?.data ?? []).length"><td colspan="10" class="v-empty">Không có yêu cầu rút tiền nào đang chờ.</td></tr>
            </tbody>
          </table>
        </div>
        <div class="frm-act">
          <label class="pay-note">Ghi chú <input v-model="newNote" maxlength="300" placeholder="VD: Chi hoa hồng đợt 2 tháng 10" /></label>
          <span class="pay-sum">Chọn <b>{{ chosen.size }}</b> người · thực chuyển <b>{{ full(chosenNet) }} đ</b></span>
        </div>
      </div>
      <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="making = false">Hủy</button><button type="button" class="pay-btn" :disabled="busy || !chosen.size" @click="create">Lập lệnh chi (nháp)</button></template>
      </BiDialog>

      <div class="v-scroll" style="max-height: 300px">
        <table class="v-table v-table--sticky">
          <thead><tr><th>Số lệnh</th><th>Ngày lập</th><th>Người lập</th><th class="n">Số người</th><th class="n">Thực chuyển</th><th>Trạng thái</th><th>Người duyệt</th><th>Tham chiếu NH</th></tr></thead>
          <tbody>
            <tr v-for="o in list" :key="o.id" class="row-click" :class="{ picked: o.id === openId }" @click="openId = o.id">
              <td><b>{{ o.code }}</b></td><td>{{ day(o.created_at) }}</td><td>{{ o.created_by }}</td><td class="n">{{ o.lines }}</td><td class="n">{{ full(o.net) }}</td>
              <td><span class="st" :class="ST[o.status]">{{ o.status_label }}</span><span v-if="o.can_decide" class="st s-sent" style="margin-left: 4px">Cần bạn duyệt</span></td>
              <td>{{ o.decided_by }}</td><td>{{ o.bank_ref }}</td>
            </tr>
            <tr v-if="!list.length"><td colspan="8" class="v-empty">Chưa có lệnh chi.</td></tr>
          </tbody>
        </table>
      </div>
    </section>

    <section v-if="cur" class="v">
      <header class="v-h">
        <h4>{{ cur.code }} · <span class="st" :class="ST[cur.status]">{{ cur.status_label }}</span> · {{ cur.lines }} người · thực chuyển {{ full(cur.net) }} đ <small class="muted">(rút {{ full(cur.amount) }} − thuế {{ full(cur.tax) }})</small></h4>
        <span class="frm-acts">
          <button v-if="cur.status === 'approved' || cur.status === 'paid'" type="button" class="link-btn" @click="bankFile"><Download :size="14" /> File chuyển tiền Techcombank</button>
          <a v-if="cur.status === 'approved' || cur.status === 'paid'" class="link-btn" :href="`/unc?order=${cur.id}`" target="_blank" rel="noopener"><Printer :size="14" /> In UNC từng người</a>
        </span>
      </header>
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
      <BiDialog v-if="paying" :title="`Xác nhận đã chi ${cur.code}`" :sub="`Đã chuyển ${full(cur.net)} đ cho ${cur.lines} người. Các yêu cầu rút tiền chuyển sang đã trả và thành viên được báo.`" :busy="busy" @close="paying = false">
        <div class="frm od-pay"><label>Ngày chuyển *<input v-model="pay.day" type="date" :max="today()" /></label><label>Số tham chiếu NH *<input v-model="pay.ref" maxlength="80" placeholder="Mã lô / mã giao dịch Techcombank" /></label><label class="wide">Ghi chú<input v-model="pay.note" maxlength="200" /></label></div>
        <template #actions><button type="button" class="ghost-btn" :disabled="busy" @click="paying = false">Hủy</button><button type="button" class="pay-btn" :disabled="busy || !pay.ref.trim()" @click="markPaid">Đã chi {{ full(cur.net) }} đ</button></template>
      </BiDialog>
      <div class="v-scroll" style="max-height: 360px">
        <table class="v-table v-table--sticky">
          <thead><tr><th>Thành viên</th><th>Mã</th><th>Ngân hàng</th><th>Số tài khoản</th><th>Chủ tài khoản</th><th class="n">Số rút</th><th class="n">Thuế TNCN</th><th class="n">Thực chuyển</th><th>Yêu cầu</th></tr></thead>
          <tbody>
            <tr v-for="l in lines.data.value?.data ?? []" :key="l.withdrawal_id">
              <td>{{ l.name }}</td><td>{{ l.code }}</td><td>{{ l.bank_name }}</td><td>{{ l.bank_account_number }}</td><td>{{ l.bank_account_name }}</td>
              <td class="n">{{ full(l.amount) }}</td><td class="n">{{ full(l.tax) }}</td><td class="n"><b>{{ full(l.net) }}</b></td>
              <td>{{ { pending: "Đang chờ", paid: "Đã trả", rejected: "Từ chối", cancelled: "Đã hủy" }[l.withdrawal_status] || l.withdrawal_status }}</td>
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
    </section>
  </div>
</template>
<style scoped>
.oh-title{margin:18px 0 10px;font-size:14px;font-weight:600;color:#252423!important}.oh{list-style:none;margin:0;padding:0 0 0 14px;border-left:2px solid #E1DFDD;display:grid;gap:12px}.oh li{position:relative;display:grid;gap:2px;font-size:13px}.oh li::before{content:"";position:absolute;left:-20px;top:4px;width:10px;height:10px;border-radius:50%;background:var(--tone);box-shadow:0 0 0 2px #fff}.oh b{color:var(--tone);font-weight:600}
.od-pay { grid-template-columns: 1fr 1fr !important; } .od-pay label.wide { grid-column: 1 / -1; }
</style>
