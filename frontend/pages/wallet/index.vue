<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowDownToLine, Landmark } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { formatStamp } from "~/lib/format/date"
import { toast } from "~/stores/toast"

// Rút tiền (owner, 2026-10-08): the member sees the commission the owner's files credited them, period by period,
// and withdraws from the available balance to their own bank account. The admin transfers and confirms.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type Balance = { credited: number; pending: number; withdrawn: number; available: number }
type Bank = { bank_name: string; bank_account_number: string; bank_account_name: string; ready: boolean; kyc_done: boolean }
type Credit = { id: string; period: string; gross: number; tax: number; amount: number; note: string; created_at: string }
type Withdrawal = { id: string; amount: number; status: "pending" | "paid" | "rejected" | "cancelled"; bank: string; note: string; requested_at: string; decided_at: string | null }
type Wallet = { member: boolean; balance?: Balance; bank?: Bank; min_amount?: number; credits?: Credit[]; withdrawals?: Withdrawal[] }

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
const busy = ref(false)
function startWithdraw() {
  amount.value = bal.value.available
  open.value = true
}
async function submit() {
  const n = amount.value ?? 0
  if (n <= 0) return toast({ tone: "error", title: "Nhập số tiền muốn rút" })
  if (n > bal.value.available) return toast({ tone: "error", title: `Số dư khả dụng chỉ còn ${formatMinor(bal.value.available)}` })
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
async function cancel(x: Withdrawal) {
  if (!window.confirm(`Hủy yêu cầu rút ${formatMinor(x.amount)}? Số tiền trở lại số dư.`)) return
  busy.value = true
  try {
    await api(`/api/v1/wallet/withdrawals/${x.id}/cancel`, { method: "POST", body: {} })
    toast({ tone: "success", title: "Đã hủy yêu cầu" })
    await client.invalidateQueries({ queryKey: key })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không hủy được") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Tài chính" title="Rút tiền" description="Hoa hồng của bạn theo từng kỳ và số dư có thể rút về tài khoản ngân hàng." />
    <template v-if="w && !w.member">
      <section class="nova-card wl-note">Tài khoản này không có hồ sơ thành viên nên không có số dư.</section>
    </template>
    <template v-else-if="w">
      <section class="nova-card wl-top">
        <div class="wl-main">
          <span>Số dư khả dụng</span>
          <b>{{ formatMinor(bal.available) }}</b>
          <small>Đã nhận {{ formatMinor(bal.credited) }} · Chờ chuyển {{ formatMinor(bal.pending) }} · Đã rút {{ formatMinor(bal.withdrawn) }}</small>
        </div>
        <div class="wl-bank">
          <span><Landmark :size="15" /> Tài khoản nhận</span>
          <b>{{ bankLabel || "Chưa có tài khoản ngân hàng" }}</b>
          <small v-if="blocker === 'kyc'">Bạn cần <NuxtLink to="/account/identity">định danh</NuxtLink> trước khi rút tiền.</small>
          <small v-else-if="blocker === 'bank'">Nhập đủ thông tin ở <NuxtLink to="/account/payment">Tài khoản → Thanh toán</NuxtLink> để rút tiền.</small>
          <small v-else-if="w.min_amount">Rút tối thiểu {{ formatMinor(w.min_amount) }}.</small>
        </div>
        <button type="button" class="btn btn--primary wl-go" :disabled="busy || Boolean(blocker) || bal.available <= 0" @click="startWithdraw"><ArrowDownToLine :size="16" /> Rút tiền</button>
      </section>

      <section class="nova-card">
        <h2 class="wl-h">Yêu cầu rút tiền</h2>
        <p v-if="!(w.withdrawals ?? []).length" class="wl-empty">Bạn chưa rút lần nào.</p>
        <div v-else class="wl-scroll">
          <table class="wl-table">
            <thead><tr><th>Ngày yêu cầu</th><th class="num">Số tiền</th><th>Về tài khoản</th><th>Trạng thái</th><th>Ghi chú</th><th /></tr></thead>
            <tbody>
              <tr v-for="x in w.withdrawals" :key="x.id">
                <td>{{ formatStamp(x.requested_at) }}</td>
                <td class="num">{{ formatMinor(x.amount) }}</td>
                <td>{{ x.bank || "—" }}</td>
                <td><b :style="{ color: statusLabel[x.status].tone }">{{ statusLabel[x.status].text }}</b><small v-if="x.decided_at" class="wl-sub">{{ formatStamp(x.decided_at) }}</small></td>
                <td>{{ x.note || "—" }}</td>
                <td><button v-if="x.status === 'pending'" type="button" class="wl-link" :disabled="busy" @click="cancel(x)">Hủy</button></td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <section class="nova-card">
        <h2 class="wl-h">Hoa hồng theo kỳ</h2>
        <p v-if="!(w.credits ?? []).length" class="wl-empty">Chưa có kỳ nào được ghi nhận.</p>
        <div v-else class="wl-scroll">
          <table class="wl-table">
            <thead><tr><th>Kỳ</th><th class="num">Trước thuế</th><th class="num">Thuế TNCN</th><th class="num">Khả dụng</th><th>Ghi nhận lúc</th><th>Ghi chú</th></tr></thead>
            <tbody>
              <tr v-for="c in w.credits" :key="c.id">
                <td><b>{{ c.period }}</b></td>
                <td class="num">{{ c.gross ? formatMinor(c.gross) : "—" }}</td>
                <td class="num">{{ c.gross || c.tax ? formatMinor(c.tax) : "—" }}</td>
                <td class="num"><b>{{ formatMinor(c.amount) }}</b></td>
                <td>{{ formatStamp(c.created_at) }}</td>
                <td>{{ c.note || "—" }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </template>

    <FormDialog v-if="open" :open="open" title="Rút tiền" :description="`Về ${bankLabel}`" @update:open="(v) => (open = v)">
      <div class="wl-form">
        <Field :label="`Số tiền (khả dụng ${formatMinor(bal.available)})`"><RateInput v-model="amount" kind="fixed" /></Field>
        <div class="wl-acts">
          <button type="button" class="btn" :disabled="busy" @click="amount = bal.available">Rút hết</button>
          <button type="button" class="btn btn--primary" :disabled="busy || !amount" @click="submit">Gửi yêu cầu</button>
        </div>
      </div>
    </FormDialog>
  </div>
</template>
<style scoped>
.wl-top { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.3fr) auto; gap: 20px; align-items: center; }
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
