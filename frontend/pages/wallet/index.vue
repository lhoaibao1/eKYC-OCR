<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowDownToLine, Landmark } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { formatStamp } from "~/lib/format/date"
import { toast } from "~/stores/toast"
import { toneVar, type Tone } from "~/lib/mx"
import { CircleDollarSign, Clock, Hourglass, Landmark as BankIcon, Receipt, X } from "lucide-vue-next"
import "~/assets/payments.css"

// Rút tiền (owner, 2026-10-08): the member sees the commission the owner's files credited them, period by period,
// and withdraws from the available balance to their own bank account. The admin transfers and confirms.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
// Phone screen (approved concept H3, 2026-10-09): bank-card balance, three coloured totals, the bank account, money
// in and out in one list, the withdrawal in a sheet.
const phone = usePhone()
type Tx = { id: string; at: string; kind: "in" | "out"; title: string; sub: string; amount: number; status?: Withdrawal["status"]; w?: Withdrawal; heldUntil?: string }
const txs = computed<Tx[]>(() => {
  const ins = (w.value?.credits ?? []).map((c) => ({ id: `c${c.id}`, at: c.created_at, kind: "in" as const, title: `Hoa hồng kỳ ${c.period}`, sub: c.tax ? `Thuế TNCN ${c.gross ? `${Math.round((c.tax * 1000) / c.gross) / 10}% · ` : ""}${formatMinor(c.tax)} trừ khi rút` : c.note || "Vào số dư", amount: c.amount, heldUntil: c.release_at && new Date(c.release_at).getTime() > Date.now() ? c.release_at : undefined }))
  const outs = (w.value?.withdrawals ?? []).map((x) => ({ id: `w${x.id}`, at: x.requested_at, kind: "out" as const, title: "Rút tiền", sub: x.tax ? `Thực nhận ${formatMinor(x.net ?? x.amount - x.tax)} · thuế TNCN ${formatMinor(x.tax)}` : x.bank || "", amount: x.amount, status: x.status, w: x }))
  return [...ins, ...outs].sort((a, b) => String(b.at).localeCompare(String(a.at)))
})
// Computer: one history with tabs, and the totals as cards (owner, 2026-10-22: "dễ xài").
const histTab = ref<"all" | "in" | "out">("all")
const hist = computed(() => txs.value.filter((t) => histTab.value === "all" || t.kind === histTab.value))
// Số dư được rút / số dư tạm (owner, 2026-10-23): a credit is withdrawable from its release day on.
const dayOf = (v?: string | null) => (v ? new Date(v).toLocaleDateString("vi-VN", { timeZone: "Asia/Ho_Chi_Minh" }) : "")
const stats = computed(() => [
  { label: "Số dư được rút", value: formatMinor(bal.value.available), hint: [w.value?.min_amount ? `Rút tối thiểu ${formatMinor(w.value.min_amount)}` : "Rút được ngay", w.value?.tax_due ? `thuế TNCN ${formatMinor(w.value.tax_due)} trừ khi rút` : ""].filter(Boolean).join(" · "), icon: CircleDollarSign, tone: "violet" as const, main: true },
  { label: "Hoa hồng tạm tính", value: formatMinor(bal.value.held ?? 0), hint: bal.value.next_release ? `Chưa rút được · mở rút từ ${dayOf(bal.value.next_release)}` : "Không có khoản nào đang chờ mở rút", icon: Hourglass, tone: "orange" as const },
  { label: "Đã nhận", value: formatMinor(bal.value.credited), hint: "Tổng hoa hồng đã vào Ví (trước thuế TNCN)", icon: Receipt, tone: "green" as const },
  { label: "Chờ chuyển", value: formatMinor(bal.value.pending), hint: "Đã yêu cầu rút, công ty chưa chuyển", icon: Clock, tone: "red" as const },
  { label: "Đã rút (thực nhận)", value: formatMinor(bal.value.received ?? bal.value.withdrawn), hint: "Đã về tài khoản ngân hàng", icon: ArrowDownToLine, tone: "blue" as const },
])
const wTone: Record<Withdrawal["status"], Tone> = { pending: "orange", paid: "green", rejected: "red", cancelled: "blue" }

type Balance = { credited: number; held?: number; next_release?: string | null; pending: number; withdrawn: number; available: number; received?: number; tax_withheld?: number }
type Bank = { bank_name: string; bank_account_number: string; bank_account_name: string; ready: boolean; kyc_done: boolean }
type Credit = { id: string; period: string; gross: number; tax: number; amount: number; note: string; created_at: string; release_at?: string | null }
type Withdrawal = { id: string; amount: number; tax?: number; net?: number; status: "pending" | "paid" | "rejected" | "cancelled"; bank: string; note: string; requested_at: string; decided_at: string | null }
type Wallet = { member: boolean; balance?: Balance; bank?: Bank; min_amount?: number; tax_plan?: { amount: number; tax: number }[]; tax_due?: number; credits?: Credit[]; withdrawals?: Withdrawal[] }

const client = useQueryClient()
const key = ["/api/v1/wallet"]
const wallet = useQuery({ queryKey: key, queryFn: () => api<{ data: Wallet }>("/api/v1/wallet") })
const w = computed(() => wallet.data.value?.data)
const bal = computed(() => w.value?.balance ?? { credited: 0, pending: 0, withdrawn: 0, available: 0 })
const bank = computed(() => w.value?.bank)
const bankLabel = computed(() => [bank.value?.bank_name, bank.value?.bank_account_number, bank.value?.bank_account_name].filter(Boolean).join(" · "))
const blocker = computed(() => {
  if (!bank.value) return ""
  if (!bank.value.kyc_done) return "kyc"
  if (!bank.value.ready) return "bank"
  return ""
})

const statusLabel: Record<Withdrawal["status"], { text: string; tone: string }> = {
  pending: { text: "Chờ chuyển", tone: "#d97706" },
  paid: { text: "Đã chuyển", tone: "#16a34a" },
  rejected: { text: "Bị từ chối", tone: "#dc2626" },
  cancelled: { text: "Đã hủy", tone: "#6b7280" },
}

const open = ref(false)
const amount = ref<number | null>(null)
// Thuế TNCN is kept back when withdrawing (owner, 2026-10-23): the credits are used oldest first, each with its own %,
// the same reckoning as the server's (wallet.go taxPlan).
const taxOf = (n: number) => {
  let tax = 0
  for (const s of w.value?.tax_plan ?? []) {
    if (n <= 0) break
    const take = Math.min(n, s.amount)
    tax += Math.round((s.tax * take) / s.amount)
    n -= take
  }
  return tax
}
const preview = computed(() => { const n = Number(amount.value) || 0; return { tax: taxOf(n), net: n - taxOf(n) } })
const taxPctLabel = computed(() => { const n = Number(amount.value) || 0; return n ? `${(Math.round((preview.value.tax * 1000) / n) / 10).toLocaleString("vi-VN")}%` : "" })
const busy = ref(false)
function startWithdraw() {
  amount.value = bal.value.available
  open.value = true
}
async function submit() {
  const n = amount.value ?? 0
  if (n <= 0) return toast({ tone: "error", title: "Nhập số tiền muốn rút" })
  if (n > bal.value.available) return toast({ tone: "error", title: `Số dư được rút chỉ còn ${formatMinor(bal.value.available)}` })
  busy.value = true
  try {
    await api("/api/v1/wallet/withdraw", { method: "POST", body: { amount: n } })
    toast({ tone: "success", title: `Đã gửi yêu cầu rút ${formatMinor(n)}` })
    open.value = false
    await client.invalidateQueries({ queryKey: key })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gửi được yêu cầu") })
  } finally {
    busy.value = false
  }
}
// Hủy có lý do (owner, 2026-10-26): the member picks or writes why; it shows in the history and on Duyệt rút tiền.
const cancelReasons = ["Nhập sai số tiền", "Muốn đổi tài khoản nhận", "Để rút sau", "Rút nhầm"]
async function cancel(x: Withdrawal) {
  const reason = await askText({ kind: "undo", title: `Hủy yêu cầu rút ${formatMinor(x.amount)}? Số tiền trở lại số dư.`, ok: "Hủy yêu cầu", cancel: "Giữ lại", input: { label: "Lý do hủy", required: true, multiline: true, placeholder: "Chọn ở trên hoặc ghi lý do khác", choices: cancelReasons } })
  if (reason === null) return
  busy.value = true
  try {
    await api(`/api/v1/wallet/withdrawals/${x.id}/cancel`, { method: "POST", body: { reason: reason.trim() } })
    await client.invalidateQueries({ queryKey: ["/api/v1/wallet"] })
    toast({ tone: "success", title: "Đã hủy yêu cầu rút tiền" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không hủy được") })
  } finally {
    busy.value = false
  }
}
// Created last: its watcher reads the wallet query declared above.
const histPager = usePager(hist)
const phonePager = usePager(txs, 15)
watch(histTab, () => histPager.reset())
</script>
<template>
  <div v-if="phone" class="au au--bar mw2">
    <div class="au-glow" style="height: 300px" />
    <AuHead title="Ví hoa hồng" back fallback="/dashboard" />
    <div v-if="w && !w.member" class="au-body"><p class="au-empty">Tài khoản này không có hồ sơ thành viên nên không có số dư.</p></div>
    <div v-else class="au-body">
      <!-- Ví, "VIP Aurora" (owner, 2026-10-24, canvas H_Wallet): the balance card, the history, Rút tiền docked at the
           bottom, the withdrawal in a sheet with the tax worked out before sending. -->
      <section class="au-money mw2__card">
        <span class="au-money__label">Số dư có thể rút</span>
        <div class="au-money__big" style="margin: 6px 0 14px">{{ bal.available.toLocaleString("vi-VN") }} <span>đ</span></div>
        <div class="au-money__subs">
          <div><span>Tạm tính{{ bal.next_release ? ` · rút từ ${dayOf(bal.next_release).slice(0, 5)}` : "" }}</span><b>{{ formatMinor(bal.held ?? 0) }}</b></div>
          <div><span>Đang chờ chuyển</span><b>{{ formatMinor(bal.pending) }}</b></div>
        </div>
      </section>
      <p v-if="blocker === 'kyc'" class="au-muted mw2__note">Cần <NuxtLink to="/account/identity" class="mw2__link">định danh</NuxtLink> trước khi rút tiền.</p>
      <p v-else-if="blocker === 'bank'" class="au-muted mw2__note">Nhập <NuxtLink to="/account/payment" class="mw2__link">tài khoản ngân hàng</NuxtLink> để rút tiền.</p>
      <div class="au-h2"><h2>Lịch sử</h2></div>
      <div v-if="txs.length" class="au-list">
        <div v-for="t in phonePager.rows" :key="t.id" class="au-row">
          <span class="mw2__ico" :class="t.kind === 'in' ? 'mw2__ico--in' : `mw2__ico--${t.status}`"><component :is="t.kind === 'in' ? CircleDollarSign : ArrowDownToLine" :size="20" /></span>
          <span class="au-row__main">
            <b>{{ t.kind === "in" ? t.title : `Rút về ${bank?.bank_name || "ngân hàng"}${bank?.bank_account_number ? ` ••• ${bank.bank_account_number.slice(-4)}` : ""}` }}</b>
            <small :class="{ 'mw2__pend': t.status === 'pending' || t.heldUntil }">{{ t.kind === "in" ? (t.heldUntil ? `Tạm tính · cho rút từ ${dayOf(t.heldUntil)}` : t.sub) : `${statusLabel[t.status!].text} · ${dayOf(t.at)}` }}</small>
            <small v-if="t.w?.note && (t.status === 'cancelled' || t.status === 'rejected')" class="mw2__why">Lý do: {{ t.w.note }}</small>
            <button v-if="t.status === 'pending'" type="button" class="mw2__cancel" :disabled="busy" @click="cancel(t.w!)">Hủy yêu cầu</button>
          </span>
          <b class="au-num" :class="{ 'au-plus': t.kind === 'in' }">{{ t.kind === "in" ? "+" : "−" }}{{ formatMinor(t.amount) }}</b>
        </div>
      </div>
      <p v-else-if="w" class="au-empty">Chưa có giao dịch nào.</p>
      <AuPager :pager="phonePager" />
    </div>
    <Teleport to="body">
    <div v-if="w?.member" class="au-dock"><button type="button" class="au-btn" :disabled="busy || Boolean(blocker) || bal.available <= 0" @click="startWithdraw">Rút tiền</button></div>
    </Teleport>
    <Teleport to="body">
      <div v-if="open" class="au-sheet" role="dialog" aria-modal="true" aria-label="Rút tiền" @click.self="open = false">
        <section class="au-sheet__panel">
          <span class="au-sheet__grip" />
          <div class="au-sheet__head"><h2>Rút tiền</h2><button type="button" class="au-sheet__x" aria-label="Đóng" @click="open = false"><X :size="20" /></button></div>
          <label class="au-field">Số tiền muốn rút
            <span class="au-amount"><input :value="amount ? amount.toLocaleString('vi-VN') : ''" inputmode="numeric" @input="amount = Number(($event.target as HTMLInputElement).value.replace(/[^\d]/g, '')) || null" /><span class="au-muted">đ</span><button type="button" class="au-btn au-btn--glass mw2__max" @click="amount = bal.available">Tối đa</button></span>
          </label>
          <div class="au-calc">
            <div><span>Thuế TNCN{{ taxPctLabel ? ` (${taxPctLabel})` : "" }}</span><b style="color: var(--au-red)">{{ preview.tax ? `−${formatMinor(preview.tax)}` : formatMinor(0) }}</b></div>
            <div><span>Thực nhận</span><b style="font-size: 16px">{{ formatMinor(preview.net) }}</b></div>
            <div><span>Về tài khoản</span><b>{{ [bank?.bank_name, bank?.bank_account_number ? `••• ${bank.bank_account_number.slice(-4)}` : ""].filter(Boolean).join(" ") || "—" }}</b></div>
          </div>
          <small v-if="w?.min_amount" class="au-muted">Rút tối thiểu {{ formatMinor(w.min_amount) }}.</small>
          <button type="button" class="au-btn" :disabled="busy || !amount" @click="submit">Gửi lệnh rút</button>
        </section>
      </div>
    </Teleport>
  </div>
  <div v-else class="grid gap-4">
    <PageHeader eyebrow="Tài chính" title="Ví" description="Hoa hồng đã nhận theo từng kỳ và lịch sử rút tiền. Thuế TNCN (nếu có) được trừ khi rút." />
    <template v-if="w && !w.member">
      <section class="nova-card wl-note">Tài khoản này không có hồ sơ thành viên nên không có số dư.</section>
    </template>
    <template v-else-if="w">
      <FinStats :items="stats" />
      <section class="nova-card wl-top">
        <div class="wl-bank">
          <span><Landmark :size="15" /> Tài khoản nhận tiền</span>
          <b>{{ bankLabel || "Chưa có tài khoản ngân hàng" }}</b>
          <small v-if="blocker === 'kyc'">Bạn cần <NuxtLink to="/account/identity">định danh</NuxtLink> trước khi rút tiền.</small>
          <small v-else-if="blocker === 'bank'">Nhập đủ thông tin ở <NuxtLink to="/account/payment">Tài khoản → Thanh toán</NuxtLink> để rút tiền.</small>
          <small v-else>Đổi tài khoản ở <NuxtLink to="/account/payment">Tài khoản → Thanh toán</NuxtLink>.</small>
        </div>
        <button type="button" class="btn btn--primary wl-go" :disabled="busy || Boolean(blocker) || bal.available <= 0" @click="startWithdraw"><ArrowDownToLine :size="16" /> Rút tiền</button>
      </section>

      <section class="nova-card">
        <div class="wl-head">
          <h2 class="wl-h">Lịch sử</h2>
          <div class="fin-chips">
            <button type="button" :aria-pressed="histTab === 'all'" @click="histTab = 'all'">Tất cả</button>
            <button type="button" :aria-pressed="histTab === 'in'" @click="histTab = 'in'">Hoa hồng nhận</button>
            <button type="button" :aria-pressed="histTab === 'out'" @click="histTab = 'out'">Rút tiền</button>
          </div>
        </div>
        <p v-if="!hist.length" class="wl-empty">{{ histTab === "out" ? "Bạn chưa rút lần nào." : histTab === "in" ? "Chưa có kỳ nào được ghi nhận." : "Chưa có giao dịch nào." }}</p>
        <div v-else class="wl-scroll">
          <table class="wl-table">
            <thead><tr><th>Ngày</th><th>Nội dung</th><th class="num">Số tiền</th><th>Trạng thái</th><th /></tr></thead>
            <tbody>
              <tr v-for="t in histPager.rows" :key="t.id">
                <td>{{ formatStamp(t.at) }}</td>
                <td><b>{{ t.title }}</b><small v-if="t.sub" class="wl-sub">{{ t.sub }}</small><small v-if="t.w?.note" class="wl-sub">{{ t.w.note }}</small></td>
                <td class="num"><b :class="t.kind === 'in' ? 'wl-plus' : 'wl-minus'">{{ t.kind === "in" ? "+" : "−" }}{{ formatMinor(t.amount) }}</b></td>
                <td><b v-if="t.status" :style="{ color: statusLabel[t.status].tone }">{{ statusLabel[t.status].text }}</b><b v-else-if="t.heldUntil" class="wl-held">Tạm tính · cho rút từ {{ dayOf(t.heldUntil) }}</b><b v-else class="wl-plus">Đã vào số dư</b><small v-if="t.w?.decided_at" class="wl-sub">{{ formatStamp(t.w.decided_at) }}</small></td>
                <td><button v-if="t.w && t.status === 'pending'" type="button" class="wl-link" :disabled="busy" @click="cancel(t.w)">Hủy</button></td>
              </tr>
            </tbody>
          </table>
          <ListPager :pager="histPager" />
        </div>
      </section>
    </template>

    <FormDialog v-if="open && !phone" :open="open" title="Rút tiền" :description="`Về ${bankLabel}`" @update:open="(v) => (open = v)">
      <div class="wl-form">
        <Field :label="`Số tiền (được rút ${formatMinor(bal.available)})`"><RateInput v-model="amount" kind="fixed" /><p v-if="amount && preview.tax" class="mw-tax">Thuế TNCN {{ taxPctLabel }}: −{{ formatMinor(preview.tax) }} · <b>Thực nhận {{ formatMinor(preview.net) }}</b></p></Field>
        <div class="wl-acts">
          <button type="button" class="btn" :disabled="busy" @click="amount = bal.available">Rút hết</button>
          <button type="button" class="btn btn--primary" :disabled="busy || !amount" @click="submit">Gửi yêu cầu</button>
        </div>
      </div>
    </FormDialog>
  </div>
</template>
<style scoped>
.wl-top { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 20px; align-items: center; }
.wl-head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 8px; }
.wl-head .wl-h { margin: 0; }
.wl-plus { color: #059669; }
.wl-held { color: #b45309; }
.wl-minus { color: var(--hub-text, inherit); }
.wl-main, .wl-bank { display: grid; gap: 4px; min-width: 0; }
.wl-main span, .wl-bank span { display: inline-flex; gap: 6px; align-items: center; font-size: .82rem; color: var(--hub-muted, var(--color-body-subtle)); }
.wl-main b { font-size: 1.7rem; color: var(--hub-text, inherit); }
.wl-bank b { font-size: 1rem; color: var(--hub-text, inherit); overflow-wrap: anywhere; }
.wl-main small, .wl-bank small { font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle)); }
.wl-bank small a { color: var(--hub-accent, #6d4aff); font-weight: 600; }
.wl-go { width: auto !important; display: inline-flex; gap: 6px; align-items: center; white-space: nowrap; }
.wl-h { margin: 0 0 10px; font-size: 1rem; color: var(--hub-text, inherit); }
.wl-empty, .wl-note { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .9rem; }
.wl-scroll { overflow-x: auto; }
.wl-table { width: 100%; border-collapse: collapse; font-size: .88rem; }
.wl-table th, .wl-table td { padding: 8px; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); text-align: left; vertical-align: top; }
.wl-table th { font-size: .74rem; text-transform: uppercase; letter-spacing: .04em; color: var(--hub-muted, var(--color-body-subtle)); }
.wl-table .num { text-align: right; white-space: nowrap; }
.wl-sub { display: block; color: var(--hub-muted, var(--color-body-subtle)); font-size: .74rem; }
.wl-link { border: 0; background: transparent; color: #dc2626; font: inherit; font-weight: 600; cursor: pointer; padding: 0; }
.wl-form { display: grid; gap: 12px; }
.wl-acts { display: flex; gap: 8px; justify-content: flex-end; }
.wl-acts .btn { width: auto !important; }
@media (max-width: 760px) {
  .wl-top { grid-template-columns: 1fr; }
  .wl-go { justify-self: stretch; justify-content: center; width: 100% !important; }
  .wl-table thead { display: none; }
  .wl-table tr { display: grid; grid-template-columns: 1fr 1fr; gap: 2px 12px; padding: 10px 0; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); }
  .wl-table td { border: 0; padding: 2px 0; }
  .wl-table .num { text-align: left; }
}
</style>
<style scoped>
/* Giao diện 2.0 (2026-10-24, canvas "Zalo Mini App — Ví & rút tiền"): one flat accent card, the two side amounts in it. */
.mw2__card { margin-top: 0; }
.mw2__note { margin: -4px 2px 0; font-size: 13px; }
.mw2__link { color: var(--au-cyan) !important; font-weight: 600; }
.mw2__ico { display: grid; place-items: center; width: 42px; height: 42px; flex: none; border-radius: 14px; color: var(--au-green); background: rgba(74, 222, 155, .15); }
.mw2__ico--pending { color: var(--au-yellow); background: rgba(255, 200, 87, .15); }
.mw2__ico--rejected, .mw2__ico--cancelled { color: var(--au-red); background: rgba(255, 122, 138, .15); }
.mw2__ico--paid { color: var(--au-blue); background: rgba(157, 184, 255, .15); }
.mw2__pend { color: var(--au-yellow) !important; }
.mw2__why { font-size: 12px; color: var(--au-soft); white-space: normal !important; }
.mw2__cancel { justify-self: start; margin-top: 2px; padding: 0; border: 0; background: none; color: var(--au-red); font: inherit; font-size: 12.5px; font-weight: 600; cursor: pointer; }
.mw2__max { height: 36px; padding: 0 14px; border-radius: 10px; font-size: 12px; }
.mw-card { position: relative; z-index: 2; overflow: hidden; margin: -48px 16px 0; padding: 18px; border-radius: 20px; color: #fff; background: var(--hub-accent, #6d4aff); display: flex; flex-direction: column; gap: 12px; box-shadow: 0 10px 24px rgba(40, 20, 90, .18); }
.mw-card > * { position: relative; }
.mw-card__top { display: flex; justify-content: space-between; align-items: flex-start; gap: 10px; }
.mw-kyc { color: #fff; background: rgba(255, 255, 255, .2); }
.mw-card__bal { display: flex; flex-direction: column; gap: 2px; }
.mw-card__bal small { font-size: 12.5px; opacity: .85; }
.mw-card__bal b { font-size: 30px; font-weight: 800; letter-spacing: -.01em; line-height: 1.15; }
.mw-card__subs { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.mw-card__subs > span { display: grid; gap: 2px; padding: 10px 12px; border-radius: 12px; background: rgba(255, 255, 255, .14); min-width: 0; }
.mw-card__subs small { font-size: 11.5px; opacity: .88; }
.mw-card__subs b { font-size: 15px; font-weight: 800; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.mw-card__acts { display: grid; }
.mw-card__note { font-size: 12.5px; opacity: .9; }
.mw-card__note a { color: #fff; font-weight: 800; text-decoration: underline; }
.mw-tile { background: var(--mx-card); border: 1px solid var(--mx-line); }
.mw-tile b { font-size: 13.5px; white-space: normal; overflow-wrap: anywhere; }
.mw-ico { width: 32px; height: 32px; border-radius: 10px; display: grid; place-items: center; }
.mw-bank { flex-direction: row; align-items: center; gap: 12px; text-decoration: none; color: inherit; padding: 14px; }
.mw-cancel { border: 0; background: none; color: var(--mx-red); font: inherit; font-size: 12.5px; font-weight: 700; padding: 0; cursor: pointer; }
.mw-held { color: var(--mx-orange) !important; font-weight: 700; }
.mw-none { margin: 4px 0 8px; font-size: 13.5px; color: var(--mx-muted); }
.mw-sub { font-size: 13px; color: var(--mx-muted); }
.mw-x { background: var(--mx-violet-t); color: var(--mx-violet); }
.mw-acts { display: grid; grid-template-columns: 1fr 1.4fr; gap: 10px; }
.mw-tax { margin: 6px 0 0; font-size: .85rem; color: var(--hub-muted, var(--color-body-subtle)); }
.mw-tax b { color: var(--hub-text, var(--color-heading)); }
/* Phone history: a long period / status wraps to a second line instead of "…" (Prod review, 2026-11-12). */
.mw2 .au-row__main b, .mw2 .au-row__main small { white-space: normal; overflow: visible; overflow-wrap: anywhere; }
</style>
