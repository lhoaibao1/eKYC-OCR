<script setup lang="ts">
import { h } from "vue"
import type { ColumnDef } from "@tanstack/vue-table"
import { ArrowDownToLine, Banknote, Clock, Hourglass, Search, Wallet } from "lucide-vue-next"
import { formatMinor } from "~/lib/format/money"
import { formatStamp } from "~/lib/format/date"
import type { PayMemberBalance } from "~/composables/usePayoutAdmin"
import "~/assets/payments.css"
import WithdrawForDialog from "~/components/payment/WithdrawForDialog.vue"

// Tài chính → Số dư thành viên (owner, 2026-10-20: Tài chính split by task): per member, what was loaded, what waits
// to be transferred, what was withdrawn and what is left to withdraw. A row opens the member's ledger (sổ chi tiết,
// 2026-10-22): every load and withdrawal in date order with the running balance.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { admin, data, total, refresh } = usePayoutAdmin()
// Rút tiền hộ (owner, 2026-11-30: "Thêm cái nút admin tự bấm rút tiền hộ user như bữa t bảo"): a button on each row for the people who manage payments, behind the
// release item rut_tien_ho; the request then waits on Duyệt rút tiền.
const { can } = useAccess()
const { feature } = useFeatures()
const canWithdrawFor = computed(() => feature("rut_tien_ho") && can("payments.manage"))
const withdrawFor = ref<PayMemberBalance | null>(null)
const withdrawOpen = computed({ get: () => Boolean(withdrawFor.value), set: (v: boolean) => { if (!v) withdrawFor.value = null } })
const balances = computed(() => data.value?.balances ?? [])
const q = ref("")
const onlyLeft = ref(false)
const shown = computed(() => {
  const needle = q.value.trim().toLowerCase()
  return balances.value.filter((b) => (!onlyLeft.value || b.available > 0 || b.pending > 0 || (b.held ?? 0) > 0) && (!needle || `${b.name} ${b.code}`.toLowerCase().includes(needle)))
})
const dayOf = (v?: string | null) => (v ? new Date(v).toLocaleDateString("vi-VN", { timeZone: "Asia/Ho_Chi_Minh" }) : "")
const stats = computed(() => [
  { label: "Số dư được rút", value: formatMinor(total.value.available), hint: "Thành viên rút được ngay", icon: Wallet, tone: "violet" as const, main: true },
  { label: "Hoa hồng tạm tính", value: formatMinor(total.value.held ?? 0), hint: total.value.next_release ? `Chờ tới ngày được rút · gần nhất ${dayOf(total.value.next_release)}` : "Không có khoản nào đang chờ", icon: Hourglass, tone: "orange" as const },
  { label: "Đã nạp", value: formatMinor(total.value.credited), hint: "Tổng hoa hồng đã vào số dư", icon: Banknote, tone: "green" as const },
  { label: "Chờ chuyển", value: formatMinor(total.value.pending), hint: "Đã yêu cầu rút, chưa chuyển", icon: Clock, tone: "red" as const },
  { label: "Đã rút", value: formatMinor(total.value.withdrawn), hint: "Đã chuyển cho thành viên", icon: ArrowDownToLine, tone: "blue" as const },
])

// Sổ chi tiết of one member.
type Line = { at: string; kind: string; text: string; plus: number; minus: number; balance: number }
const ledgerOf = ref<PayMemberBalance | null>(null)
watch(ledgerOf, () => ledgerPager.reset())
const ledgerOpen = computed({ get: () => ledgerOf.value !== null, set: (v) => { if (!v) ledgerOf.value = null } })
const ledger = computed<Line[]>(() => {
  const m = ledgerOf.value
  if (!m) return []
  const lines: Omit<Line, "balance">[] = []
  for (const c of data.value?.credits ?? []) {
    if (c.publisher_id !== m.publisher_id) continue
    const held = c.release_at && new Date(c.release_at).getTime() > Date.now()
    lines.push({ at: c.created_at, kind: held ? "Nạp (tạm)" : "Nạp", text: `Hoa hồng kỳ ${c.period}${c.tax ? ` (đã trừ thuế ${formatMinor(c.tax)})` : ""}${held ? ` · được rút từ ${dayOf(c.release_at)}` : ""}${c.note ? ` · ${c.note}` : ""}`, plus: c.amount, minus: 0 })
  }
  for (const w of data.value?.withdrawals ?? []) {
    if (w.publisher_id !== m.publisher_id || w.status === "cancelled" || w.status === "rejected") continue
    lines.push({ at: w.requested_at, kind: w.status === "paid" ? "Rút" : "Chờ chuyển", text: `${w.bank || "Rút tiền"}${w.note ? ` · ${w.note}` : ""}`, plus: 0, minus: w.amount })
  }
  lines.sort((a, b) => String(a.at).localeCompare(String(b.at)))
  let bal = 0
  return lines.map((l) => ({ ...l, balance: (bal += l.plus - l.minus) }))
})
const columns = computed(() => [
  { accessorKey: "name", header: "Thành viên", cell: (i: { row: { original: PayMemberBalance } }) => h("button", { type: "button", class: "fin-name", title: "Xem sổ chi tiết", onClick: () => (ledgerOf.value = i.row.original) }, [h("b", i.row.original.name), h("small", i.row.original.code || "—")]) },
  { accessorKey: "credited", header: "Đã nạp", cell: payMoney },
  { accessorKey: "held", header: "Tạm tính", cell: (i: { row: { original: PayMemberBalance } }) => (i.row.original.held ? h("span", { class: "fin-held" }, [h("b", formatMinor(i.row.original.held)), h("small", `rút từ ${dayOf(i.row.original.next_release)}`)]) : "—") },
  { accessorKey: "pending", header: "Chờ chuyển", cell: payMoney },
  { accessorKey: "withdrawn", header: "Đã rút", cell: payMoney },
  { accessorKey: "available", header: "Được rút", cell: (i: { getValue: () => unknown }) => h("b", formatMinor(Number(i.getValue()) || 0)) },
  ...(canWithdrawFor.value ? [{ id: "withdraw_for", header: "", enableSorting: false, cell: (i: { row: { original: PayMemberBalance } }) =>
    h("button", { type: "button", class: "fin-wf", disabled: !(i.row.original.available > 0), title: i.row.original.available > 0 ? "Tạo lệnh rút thay thành viên" : "Chưa có số dư được rút", onClick: () => (withdrawFor.value = i.row.original) }, "Rút hộ") }] : []),
])
const phone = usePhone()
const shownN = ref(30)
const ledgerPager = usePager(ledger)
</script>
<template>
  <div v-if="phone" class="mx-page payp">
    <MxHero title="Số dư thành viên" fallback="/menu">
      <div class="mx-hero__big"><small>Còn trong số dư</small><b>{{ formatMinor(total.available) }}</b></div>
    </MxHero>
    <section class="mx-card mx-overlap payp-sum">
      <div><small>Đã nạp</small><b>{{ formatMinor(total.credited) }}</b></div>
      <div><small>Chờ chuyển</small><b>{{ formatMinor(total.pending) }}</b></div>
      <div><small>Đã rút</small><b class="payp-ok">{{ formatMinor(total.withdrawn) }}</b></div>
    </section>
    <div class="mx-body">
      <label class="fin-search"><Search :size="15" /><input v-model="q" placeholder="Tìm tên, mã NV" /></label>
      <section class="mx-card">
        <button v-for="r in shown.slice(0, shownN)" :key="r.publisher_id" type="button" class="mx-row fin-rowbtn" @click="ledgerOf = r">
          <span class="mx-row__main"><b>{{ r.name }}</b><small>{{ r.code || "—" }} · nạp {{ formatMinor(r.credited) }} · rút {{ formatMinor(r.withdrawn) }}</small><small v-if="r.held" class="payp-sub">tạm {{ formatMinor(r.held) }} · rút từ {{ dayOf(r.next_release) }}</small></span>
          <span class="mx-row__end"><span class="mx-money">{{ formatMinor(r.available) }}</span><small v-if="r.pending" class="payp-sub">chờ {{ formatMinor(r.pending) }}</small></span>
        </button>
        <p v-if="!shown.length" class="payp-none">Chưa ai có số dư. Nạp hoa hồng ở trang Nạp hoa hồng.</p>
      </section>
      <button v-if="shown.length > shownN" type="button" class="mx-btn mx-btn--ghost mx-btn--sm payp-more" @click="shownN += 30">Xem thêm · còn {{ shown.length - shownN }}</button>
    </div>
    <FormDialog v-model:open="ledgerOpen" size="lg" :title="`Sổ chi tiết · ${ledgerOf?.name ?? ''}`" :description="ledgerOf ? `${ledgerOf.code || '—'} · còn ${formatMinor(ledgerOf.available)}${ledgerOf.pending ? ` · chờ chuyển ${formatMinor(ledgerOf.pending)}` : ''}` : ''">
      <div class="imp-wrap">
        <table class="slip__table fin-ledger">
          <thead><tr><th>Ngày</th><th>Loại</th><th>Diễn giải</th><th class="num">Nạp</th><th class="num">Rút</th><th class="num">Số dư</th></tr></thead>
          <tbody>
            <tr v-for="(l, i) in ledgerPager.rows" :key="i">
              <td>{{ formatStamp(l.at) }}</td>
              <td><span class="fin-kind" :class="`fin-kind--${l.kind === 'Nạp (tạm)' ? 'wait' : l.plus ? 'in' : l.kind === 'Rút' ? 'out' : 'wait'}`">{{ l.kind }}</span></td>
              <td>{{ l.text }}</td>
              <td class="num">{{ l.plus ? formatMinor(l.plus) : "" }}</td>
              <td class="num">{{ l.minus ? formatMinor(l.minus) : "" }}</td>
              <td class="num"><b>{{ formatMinor(l.balance) }}</b></td>
            </tr>
          </tbody>
        </table>
        <ListPager :pager="ledgerPager" />
        <p v-if="!ledger.length" class="slip__note">Chưa có giao dịch nào.</p>
      </div>
    </FormDialog>
  </div>
  <div v-else class="grid gap-4">
    <PageHeader eyebrow="Tài chính" title="Số dư thành viên" description="Mỗi thành viên đã được nạp bao nhiêu, đang chờ chuyển, đã rút và còn rút được bao nhiêu. Bấm tên để xem sổ chi tiết." />
    <FinStats :items="stats" />
    <div class="fin-bar">
      <label class="fin-search"><Search :size="15" /><input v-model="q" placeholder="Tìm tên, mã NV" /></label>
      <div class="fin-chips"><button type="button" :aria-pressed="onlyLeft" @click="onlyLeft = !onlyLeft">Chỉ người còn số dư / chờ chuyển</button></div>
    </div>
    <WithdrawForDialog v-if="withdrawFor" v-model:open="withdrawOpen" :publisher-id="withdrawFor.publisher_id" :name="withdrawFor.name" @done="refresh()" />
    <DataTable export-name="Số dư thành viên" :rows="shown as unknown as Record<string, unknown>[]" :columns="columns as unknown as ColumnDef<Record<string, unknown>, unknown>[]" :loading="admin.isPending.value" empty-title="Chưa ai có số dư" :empty-body="q || onlyLeft ? 'Không có ai khớp bộ lọc.' : 'Nạp hoa hồng ở trang Nạp hoa hồng.'" />
    <FormDialog v-model:open="ledgerOpen" size="lg" :title="`Sổ chi tiết · ${ledgerOf?.name ?? ''}`" :description="ledgerOf ? `${ledgerOf.code || '—'} · còn ${formatMinor(ledgerOf.available)}${ledgerOf.pending ? ` · chờ chuyển ${formatMinor(ledgerOf.pending)}` : ''}` : ''">
      <div class="imp-wrap">
        <table class="slip__table fin-ledger">
          <thead><tr><th>Ngày</th><th>Loại</th><th>Diễn giải</th><th class="num">Nạp</th><th class="num">Rút</th><th class="num">Số dư</th></tr></thead>
          <tbody>
            <tr v-for="(l, i) in ledgerPager.rows" :key="i">
              <td>{{ formatStamp(l.at) }}</td>
              <td><span class="fin-kind" :class="`fin-kind--${l.kind === 'Nạp (tạm)' ? 'wait' : l.plus ? 'in' : l.kind === 'Rút' ? 'out' : 'wait'}`">{{ l.kind }}</span></td>
              <td>{{ l.text }}</td>
              <td class="num">{{ l.plus ? formatMinor(l.plus) : "" }}</td>
              <td class="num">{{ l.minus ? formatMinor(l.minus) : "" }}</td>
              <td class="num"><b>{{ formatMinor(l.balance) }}</b></td>
            </tr>
          </tbody>
        </table>
        <ListPager :pager="ledgerPager" />
        <p v-if="!ledger.length" class="slip__note">Chưa có giao dịch nào.</p>
      </div>
    </FormDialog>
  </div>
</template>
