import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { h } from "vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { formatStamp } from "~/lib/format/date"
import { toast } from "~/stores/toast"

// Tài chính, by task (owner, 2026-10-20): Nạp hoa hồng, Duyệt rút tiền and Số dư thành viên are separate pages over
// the same GET /wallet-admin (totals, balances, credits, withdrawals).
export type PayBalance = { credited: number; held?: number; next_release?: string | null; pending: number; withdrawn: number; available: number; received?: number; tax_withheld?: number }
export type PayWithdrawal = { id: string; publisher_id: string; name: string; code: string; email: string; amount: number; tax?: number; net?: number; status: "pending" | "paid" | "rejected" | "cancelled"; bank: string; note: string; requested_at: string; decided_at: string | null; gateway?: string; gateway_state?: string; gateway_error?: string }
export type PayCredit = { id: string; publisher_id: string; name: string; code: string; period: string; gross: number; tax: number; amount: number; note: string; created_at: string; release_at?: string | null }
export type PayMemberBalance = PayBalance & { publisher_id: string; name: string; code: string }
type PayAdmin = { total: PayBalance; balances: PayMemberBalance[]; credits: PayCredit[]; withdrawals: PayWithdrawal[]; min_amount: number }

export function usePayoutAdmin() {
  const client = useQueryClient()
  const key = ["/api/v1/wallet-admin"]
  const admin = useQuery({ queryKey: key, queryFn: () => api<{ data: PayAdmin }>("/api/v1/wallet-admin") })
  const data = computed(() => admin.data.value?.data)
  const total = computed<PayBalance>(() => data.value?.total ?? { credited: 0, pending: 0, withdrawn: 0, available: 0 })
  const busy = ref(false)
  /** Runs an action, toasts the outcome and refreshes the data; true when it went through. */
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
  const refresh = () => client.invalidateQueries({ queryKey: key })
  return { admin, data, total, busy, run, refresh }
}

export const payWho = (name: string, code: string) => h("span", { class: "pay-who" }, [h("b", name), h("small", code || "—")])
export const payMoney = (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0)
export const payStamp = (info: { getValue: () => unknown }) => (info.getValue() ? formatStamp(info.getValue()) : "—")

/** Where each credit's money is now (owner, 2026-10-23: "t duyệt rút hết rồi h bảo được rút là sao"): a member's balance
 * is one pool, so withdrawals are matched to their credits oldest first — paid ones, then pending ones. */
export type CreditState = { kind: "held" | "paid" | "pending" | "partial" | "open"; left: number }
export function creditStates(credits: PayCredit[], withdrawals: PayWithdrawal[]) {
  const now = Date.now()
  const paid = new Map<string, number>()
  const pending = new Map<string, number>()
  for (const w of withdrawals) {
    const m = w.status === "paid" ? paid : w.status === "pending" ? pending : null
    if (m) m.set(w.publisher_id, (m.get(w.publisher_id) ?? 0) + w.amount)
  }
  const out = new Map<string, CreditState>()
  for (const c of [...credits].sort((a, b) => a.created_at.localeCompare(b.created_at))) {
    if (c.release_at && new Date(c.release_at).getTime() > now) {
      out.set(c.id, { kind: "held", left: c.amount })
      continue
    }
    const fromPaid = Math.min(c.amount, paid.get(c.publisher_id) ?? 0)
    paid.set(c.publisher_id, (paid.get(c.publisher_id) ?? 0) - fromPaid)
    const fromPending = Math.min(c.amount - fromPaid, pending.get(c.publisher_id) ?? 0)
    pending.set(c.publisher_id, (pending.get(c.publisher_id) ?? 0) - fromPending)
    const left = c.amount - fromPaid - fromPending
    out.set(c.id, { kind: fromPaid === c.amount ? "paid" : fromPending > 0 && left === 0 ? "pending" : left < c.amount ? "partial" : "open", left })
  }
  return out
}
