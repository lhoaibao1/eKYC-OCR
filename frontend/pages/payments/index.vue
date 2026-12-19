<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { h } from "vue"
import type { ColumnDef } from "@tanstack/vue-table"
import { Banknote, CheckCheck, Clock, FileSpreadsheet, Receipt, Search, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { formatMinor } from "~/lib/format/money"
import { formatStamp } from "~/lib/format/date"
import { toneVar } from "~/lib/mx"
import { toast } from "~/stores/toast"
import { errorMessage } from "~/lib/feedback"
import type { PayWithdrawal } from "~/composables/usePayoutAdmin"
import "~/assets/payments.css"

// Tài chính → Duyệt rút tiền (/payment/payouts; owner, 2026-10-20: Tài chính split by task). Members ask to withdraw
// (Rút tiền); here the admin transfers the money and marks the request done, or refuses it with a reason (the amount
// returns to the balance). Loading commission is Nạp hoa hồng; who holds what is Số dư thành viên.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type OldSlip = { id: string; name: string; email: string; amount: number; status: string; created_at: string; paid_at: string | null }
const { admin, data, total, busy, run, refresh } = usePayoutAdmin()
const oldSlips = useQuery({ queryKey: ["/api/v1/payouts"], queryFn: () => api<{ data: OldSlip[] }>("/api/v1/payouts") })
const outs = computed(() => data.value?.withdrawals ?? [])

type Tab = "pending" | "paid" | "closed" | "old"
const tab = ref<Tab>("pending")
const tabs = computed(() => {
  const list: [Tab, string, number][] = [
    ["pending", "Chờ chuyển", outs.value.filter((x) => x.status === "pending").length],
    ["paid", "Đã chuyển", outs.value.filter((x) => x.status === "paid").length],
    ["closed", "Từ chối / hủy", outs.value.filter((x) => x.status === "rejected" || x.status === "cancelled").length],
  ]
  if ((oldSlips.data.value?.data ?? []).length) list.push(["old", "Phiếu HUB cũ", oldSlips.data.value!.data.length])
  return list
})
// Search across the tab (owner, 2026-10-22: "dễ xài").
const q = ref("")
const shownRows = computed(() => {
  const needle = q.value.trim().toLowerCase()
  return needle ? rows.value.filter((r) => `${r.name ?? ""} ${r.code ?? ""} ${r.email ?? ""} ${r.bank ?? ""} ${r.note ?? ""}`.toLowerCase().includes(needle)) : rows.value
})
const pendingN = computed(() => outs.value.filter((x) => x.status === "pending").length)
const stats = computed(() => [
  { label: "Chờ chuyển", value: formatMinor(total.value.pending), hint: pendingN.value ? `${pendingN.value} yêu cầu đang chờ anh chuyển khoản` : "Không có yêu cầu nào đang chờ", icon: Clock, tone: "orange" as const, main: true },
  { label: "Đã chuyển (thực nhận)", value: formatMinor(total.value.received ?? total.value.withdrawn), hint: "Tổng tiền thành viên đã nhận về tài khoản", icon: Banknote, tone: "green" as const },
  { label: "Thuế TNCN đã khấu trừ", value: formatMinor(total.value.tax_withheld ?? 0), hint: "Đã trừ trước khi chuyển", icon: Receipt, tone: "blue" as const },
])
const statusText: Record<string, string> = { pending: "Chờ chuyển", paid: "Đã chuyển", rejected: "Từ chối", cancelled: "Thành viên hủy" }
const rows = computed<Record<string, unknown>[]>(() => {
  switch (tab.value) {
    case "pending": return outs.value.filter((x) => x.status === "pending")
    case "paid": return outs.value.filter((x) => x.status === "paid")
    case "closed": return outs.value.filter((x) => x.status === "rejected" || x.status === "cancelled")
    default: return oldSlips.data.value?.data ?? []
  }
})

// Rút tiền tự động (Cài đặt → Rút tiền tự động): when a payout gateway is on, a pending request can be transferred
// through it; it is marked paid when the gateway confirms.
const gateway = useQuery({ queryKey: ["/api/v1/payout-gateway"], queryFn: () => api<{ data: { active: string; gateways: { key: string; label: string }[] } }>("/api/v1/payout-gateway"), retry: false })
const gatewayLabel = computed(() => { const d = gateway.data.value?.data; return d?.active ? d.gateways.find((g) => g.key === d.active)?.label ?? d.active : "" })
async function sendAuto(row: PayWithdrawal) {
  if (!(await askConfirm({ kind: "money", title: `Chuyển ${formatMinor(row.net ?? row.amount)} cho ${row.name} qua ${gatewayLabel.value} (đã trừ thuế TNCN ${formatMinor(row.tax ?? 0)})? Tiền thật sẽ được chuyển về ${row.bank}.` }))) return
  void run(() => api(`/api/v1/withdrawals/${row.id}/send`, { method: "POST" }), "Đã gửi lệnh chuyển; tự đánh dấu Đã chuyển khi cổng báo thành công")
}
const gatewayCell = (row: PayWithdrawal) => {
  if (row.gateway_state === "processing") return h("span", { class: "pay-gw pay-gw--run" }, "Chuyển tự động: chờ cổng báo")
  if (row.gateway_state === "failed") return h("span", { class: "pay-gw pay-gw--bad", title: row.gateway_error }, `Chuyển lỗi: ${row.gateway_error || "không rõ"}`)
  if (row.gateway_state === "succeeded") return h("span", { class: "pay-gw pay-gw--ok" }, "Đã chuyển tự động")
  return "—"
}
const columns = computed(() => {
  const t = tab.value
  if (t === "old") return [
    { accessorKey: "name", header: "Thành viên", cell: (i: { row: { original: OldSlip } }) => h("span", { class: "pay-who" }, [h("b", i.row.original.name), h("small", i.row.original.email)]) },
    { accessorKey: "amount", header: "Số tiền", cell: payMoney },
    { accessorKey: "status", header: "Trạng thái", cell: (i: { getValue: () => unknown }) => ({ draft: "Nháp", paid: "Đã chi", cancelled: "Đã hủy" } as Record<string, string>)[String(i.getValue())] ?? String(i.getValue()) },
    { accessorKey: "created_at", header: "Lập lúc", cell: payStamp },
    { accessorKey: "paid_at", header: "Chi lúc", cell: payStamp },
  ]
  return [
    { accessorKey: "name", header: "Thành viên", cell: (i: { row: { original: PayWithdrawal } }) => payWho(i.row.original.name, i.row.original.code) },
    { accessorKey: "amount", header: "Số tiền rút", cell: payMoney },
    { accessorKey: "tax", header: "Thuế TNCN", cell: payMoney },
    { accessorKey: "net", header: "Chuyển cho thành viên", cell: (i: { getValue: () => unknown }) => h("b", formatMinor(Number(i.getValue()) || 0)) },
    { accessorKey: "bank", header: "Về tài khoản", cell: (i: { getValue: () => unknown }) => String(i.getValue() || "—") },
    { accessorKey: "requested_at", header: "Yêu cầu lúc", cell: payStamp },
    ...(t === "pending"
      ? [
          { id: "gw", header: "Chuyển tự động", cell: (i: { row: { original: PayWithdrawal } }) => gatewayCell(i.row.original) },
          { id: "act", header: "", cell: (i: { row: { original: PayWithdrawal } }) => i.row.original.gateway_state === "processing" ? "" : h("span", { class: "pay-acts-row" }, [
            gatewayLabel.value ? h("button", { type: "button", class: "pay-btn pay-btn--ok", disabled: busy.value, onClick: () => sendAuto(i.row.original) }, i.row.original.gateway_state === "failed" ? "Chuyển lại" : `Chuyển qua ${gatewayLabel.value}`) : null,
            h("button", { type: "button", class: gatewayLabel.value ? "pay-btn" : "pay-btn pay-btn--ok", disabled: busy.value, onClick: () => decide(i.row.original, "paid") }, "Đã chuyển tay"),
            h("button", { type: "button", class: "pay-btn", disabled: busy.value, onClick: () => decide(i.row.original, "reject") }, "Từ chối"),
          ]) },
        ]
      : [
          { accessorKey: "status", header: "Trạng thái", cell: (i: { getValue: () => unknown }) => statusText[String(i.getValue())] ?? String(i.getValue()) },
          { accessorKey: "decided_at", header: "Xử lý lúc", cell: payStamp },
          { accessorKey: "note", header: t === "paid" ? "Mã giao dịch / ghi chú" : "Lý do", cell: (i: { getValue: () => unknown }) => String(i.getValue() || "—") },
        ]),
  ]
})

// Mark a request transferred (optional bank reference) or refuse it (reason required).
const deciding = ref<{ row: PayWithdrawal; action: "paid" | "reject" } | null>(null)
const decideNote = ref("")
function decide(row: PayWithdrawal, action: "paid" | "reject") {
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

const minAmount = ref<number | null>(null)
watch(() => data.value?.min_amount, (v) => { minAmount.value = v ?? 0 }, { immediate: true })
// File chuyển khoản (owner, 2026-11-18: "làm luôn file đánh lệnh … để t down về ck cho lẹ"): the pending requests in
// this list (the search narrows it) as Techcombank's batch-transfer file. Downloading changes nothing — after the bank
// runs it, each request is still marked Đã chuyển.
const { feature } = useFeatures()
const fileRows = computed(() => shownRows.value.filter((r) => r.status === "pending" && r.gateway_state !== "processing"))
// Đã chuyển tất cả (owner, 2026-12-19: "Thêm nút duyệt rút tiền tất cả coi, bắt bấm duyệt từng cái vậy"): marks every pending
// request in this list (the search narrows it; not those the gateway is still sending) as Đã chuyển, one by one through the
// same route as the single button, so each member is told as usual. It stops at the first one HUB refuses and says how many went.
const payAllTotal = computed(() => fileRows.value.reduce((n, r) => n + Number(r.net ?? r.amount), 0))
async function payAll() {
  const list = fileRows.value.slice()
  if (!list.length || busy.value) return
  if (!(await askConfirm({ kind: "money", title: `Đánh dấu Đã chuyển cho ${list.length} yêu cầu, tổng thực nhận ${formatMinor(payAllTotal.value)}?`, body: "Chỉ bấm khi đã chuyển khoản xong cho tất cả. Mỗi thành viên được báo là đã chuyển tiền.", ok: "Đã chuyển tất cả" }))) return
  busy.value = true
  let done = 0
  try {
    for (const r of list) {
      try {
        await api(`/api/v1/withdrawals/${r.id}/paid`, { method: "POST", body: { note: "" } })
        done++
      } catch (err) {
        toast({ tone: "error", title: `Đã ghi ${done}/${list.length}, dừng ở ${r.name}`, description: errorMessage(err, "Không ghi nhận được") })
        return
      }
    }
    toast({ tone: "success", title: `Đã ghi nhận đã chuyển ${done} yêu cầu` })
  } finally {
    busy.value = false
    await refresh()
  }
}
async function bankFile() {
  const ids = fileRows.value.map((r) => String(r.id))
  if (!ids.length) return
  busy.value = true
  try {
    const res = await fetch(`/api/v1/withdrawals/bank-file.xlsx?ids=${ids.join(",")}`, { credentials: "include" })
    if (!res.ok) throw new Error((await res.json().catch(() => ({})))?.error?.message || "Không tạo được file chuyển khoản")
    const link = document.createElement("a")
    link.href = URL.createObjectURL(await res.blob())
    link.download = /filename="([^"]+)"/.exec(res.headers.get("content-disposition") || "")?.[1] || "rut_tien_TCB.xlsx"
    link.click()
    setTimeout(() => URL.revokeObjectURL(link.href), 2000)
    toast({ tone: "success", title: `Đã tải file chuyển khoản ${ids.length} yêu cầu`, description: "Ngân hàng chuyển xong thì bấm Đã chuyển từng yêu cầu." })
  } catch (e) {
    toast({ tone: "error", title: e instanceof Error ? e.message : "Không tạo được file chuyển khoản" })
  } finally {
    busy.value = false
  }
}
const saveMin = () => run(() => api("/api/v1/payout-settings", { method: "PUT", body: { min_amount: minAmount.value ?? 0 } }), "Đã lưu số tiền rút tối thiểu")

const phone = usePhone()
const wd = (r: Record<string, unknown>) => r as unknown as PayWithdrawal
const os = (r: Record<string, unknown>) => r as unknown as OldSlip
const shownN = ref(30)
watch(tab, () => { shownN.value = 30 })
</script>
<template>
  <div v-if="phone" class="mx-page payp">
    <MxHero title="Duyệt rút tiền" fallback="/menu">
      <div class="mx-hero__big"><small>Chờ chuyển cho thành viên</small><b>{{ formatMinor(total.pending) }}</b></div>
    </MxHero>
    <section class="mx-card mx-overlap payp-sum">
      <div><small>Đã chuyển (thực nhận)</small><b class="payp-ok">{{ formatMinor(total.received ?? total.withdrawn) }}</b></div>
      <div><small>Thuế TNCN đã khấu trừ</small><b>{{ formatMinor(total.tax_withheld ?? 0) }}</b></div>
    </section>
    <div class="mx-body">
      <div class="mx-chips">
        <button v-for="t in tabs" :key="t[0]" type="button" class="mx-chip" :aria-pressed="tab === t[0]" @click="tab = t[0]">{{ t[1] }} <b>{{ t[2] }}</b></button>
      </div>
      <template v-if="tab === 'pending'">
        <button v-if="fileRows.length > 1" type="button" class="mx-btn" :disabled="busy" @click="payAll"><CheckCheck :size="18" /> Đã chuyển tất cả · {{ fileRows.length }}</button>
        <section v-for="r in rows.slice(0, shownN).map(wd)" :key="r.id" class="mx-card payp-req">
          <div class="payp-req__head"><span class="mx-row__main"><b>{{ r.name }}</b><small>{{ r.code || "—" }} · {{ formatStamp(r.requested_at) }}</small></span><span class="mx-money">{{ formatMinor(r.net ?? r.amount) }}</span></div>
          <dl class="mx-dl">
            <dt>Số tiền rút</dt><dd>{{ formatMinor(r.amount) }}</dd>
            <dt>Thuế TNCN</dt><dd>{{ formatMinor(r.tax ?? 0) }}</dd>
            <dt>Về tài khoản</dt><dd>{{ r.bank || "—" }}</dd>
          </dl>
          <p v-if="r.gateway_state" class="mx-alert" :class="{ 'mx-alert--ok': r.gateway_state === 'succeeded', 'mx-alert--bad': r.gateway_state === 'failed' }">{{ r.gateway_state === "processing" ? "Chuyển tự động: chờ cổng báo" : r.gateway_state === "succeeded" ? "Đã chuyển tự động" : `Chuyển lỗi: ${r.gateway_error || "không rõ"}` }}</p>
          <div v-if="r.gateway_state !== 'processing'" class="payp-acts">
            <button v-if="gatewayLabel" type="button" class="mx-btn mx-btn--sm" :disabled="busy" @click="sendAuto(r)">{{ r.gateway_state === "failed" ? "Chuyển lại" : `Chuyển qua ${gatewayLabel}` }}</button>
            <button type="button" class="mx-btn mx-btn--sm" :class="{ 'mx-btn--soft': gatewayLabel }" :disabled="busy" @click="decide(r, 'paid')">Đã chuyển tay</button>
            <button type="button" class="mx-btn mx-btn--sm mx-btn--danger" :disabled="busy" @click="decide(r, 'reject')">Từ chối</button>
          </div>
        </section>
        <p v-if="!rows.length" class="mx-empty">Chưa có ai yêu cầu rút tiền.</p>
      </template>
      <section v-else class="mx-card">
        <template v-if="tab === 'old'">
          <div v-for="r in rows.slice(0, shownN).map(os)" :key="r.id" class="mx-row">
            <span class="mx-row__main"><b>{{ r.name }}</b><small>{{ formatStamp(r.created_at) }}</small></span>
            <span class="mx-row__end"><span class="mx-money">{{ formatMinor(r.amount) }}</span></span>
          </div>
        </template>
        <template v-else>
          <div v-for="r in rows.slice(0, shownN).map(wd)" :key="r.id" class="mx-row">
            <span class="mx-row__main"><b>{{ r.name }}</b><small>{{ formatStamp(r.decided_at || r.requested_at) }} · {{ r.note || r.bank || "—" }}</small></span>
            <span class="mx-row__end"><span class="mx-money">{{ formatMinor(r.net ?? r.amount) }}</span><span class="mx-pill" :style="toneVar(r.status === 'paid' ? 'green' : 'red')">{{ statusText[r.status] ?? r.status }}</span></span>
          </div>
        </template>
        <p v-if="!rows.length" class="payp-none">Không có mục nào.</p>
      </section>
      <button v-if="rows.length > shownN" type="button" class="mx-btn mx-btn--ghost mx-btn--sm payp-more" @click="shownN += 30">Xem thêm · còn {{ rows.length - shownN }}</button>
      <section class="mx-card payp-set">
        <label class="mx-field"><span>Rút tối thiểu (đ, 0 = không giới hạn)</span><span class="payp-line"><RateInput v-model="minAmount" kind="fixed" placeholder="0 = không giới hạn" /><button type="button" class="mx-btn mx-btn--soft mx-btn--sm" :disabled="busy" @click="saveMin">Lưu</button></span></label>
      </section>
    </div>
    <FormDialog v-if="deciding" :open="Boolean(deciding)" :title="deciding.action === 'paid' ? 'Xác nhận đã chuyển tiền' : 'Từ chối yêu cầu rút tiền'" :description="`${deciding.row.name} · chuyển ${formatMinor(deciding.row.net ?? deciding.row.amount)} · ${deciding.row.bank}`" @update:open="(v) => { if (!v) deciding = null }">
      <div class="mx-form">
        <label class="mx-field"><span>{{ deciding.action === "paid" ? "Mã giao dịch / ghi chú (không bắt buộc)" : "Lý do từ chối *" }}</span><input v-model="decideNote" /></label>
        <p v-if="deciding.action === 'reject'" class="mx-note">Số tiền trả lại số dư khả dụng của thành viên.</p>
        <button type="button" class="mx-btn" :class="{ 'mx-btn--danger': deciding.action === 'reject' }" :disabled="busy" @click="confirmDecide"><CheckCheck :size="18" /> {{ deciding.action === "paid" ? "Đã chuyển" : "Từ chối" }}</button>
      </div>
    </FormDialog>
  </div>
  <div v-else class="grid gap-4">
    <PageHeader eyebrow="Tài chính" title="Duyệt rút tiền" description="Thành viên bấm Rút tiền ở Ví. Chuyển khoản cho họ rồi bấm Đã chuyển, hoặc Từ chối kèm lý do (tiền trả lại số dư)." />
    <FinStats :items="stats" />
    <div class="fin-bar">
      <nav class="pay-tabs">
        <button v-for="t in tabs" :key="t[0]" type="button" :aria-pressed="tab === t[0]" @click="tab = t[0]">{{ t[1] }} · {{ t[2] }}</button>
      </nav>
      <label class="fin-search"><Search :size="15" /><input v-model="q" placeholder="Tìm tên, mã NV, tài khoản, ghi chú" /></label>
      <button v-if="tab === 'pending' && fileRows.length > 1" type="button" class="btn btn--primary" :disabled="busy" title="Ghi nhận Đã chuyển cho tất cả yêu cầu đang hiện" @click="payAll"><CheckCheck :size="15" /> Đã chuyển tất cả · {{ fileRows.length }}</button>
      <button v-if="tab === 'pending' && feature('rut_tien_file_ck') && fileRows.length" type="button" class="btn btn--primary pay-bankfile" :disabled="busy" title="File chuyển tiền theo lô Techcombank, số tiền thực nhận sau thuế" @click="bankFile"><FileSpreadsheet :size="15" /> File chuyển khoản TCB · {{ fileRows.length }}</button>
    </div>
    <DataTable :export-name="`Rút tiền - ${tabs.find((t) => t[0] === tab)?.[1] ?? ''}`" :rows="shownRows" :columns="columns as unknown as ColumnDef<Record<string, unknown>, unknown>[]" :loading="admin.isPending.value" empty-title="Chưa có gì ở đây" :empty-body="q ? 'Không có mục khớp tìm kiếm.' : tab === 'pending' ? 'Chưa có ai yêu cầu rút tiền.' : 'Không có mục nào.'" />
    <section class="nova-card fin-set">
      <span><b>Cài đặt rút tiền</b> · Rút tối thiểu mỗi lần (0 = không giới hạn)</span>
      <div class="pay-min__row"><RateInput v-model="minAmount" kind="fixed" placeholder="0 = không giới hạn" /><button type="button" class="btn btn--primary" :disabled="busy" @click="saveMin">Lưu</button></div>
    </section>

    <FormDialog v-if="deciding" :open="Boolean(deciding)" :title="deciding.action === 'paid' ? 'Xác nhận đã chuyển tiền' : 'Từ chối yêu cầu rút tiền'" :description="`${deciding.row.name} · chuyển ${formatMinor(deciding.row.net ?? deciding.row.amount)} (rút ${formatMinor(deciding.row.amount)} − thuế TNCN ${formatMinor(deciding.row.tax ?? 0)}) · ${deciding.row.bank}`" @update:open="(v) => { if (!v) deciding = null }">
      <div class="slip">
        <Field :label="deciding.action === 'paid' ? 'Mã giao dịch / ghi chú (không bắt buộc)' : 'Lý do từ chối *'"><Input v-model="decideNote" /></Field>
        <p v-if="deciding.action === 'reject'" class="slip__note">Số tiền trả lại số dư khả dụng của thành viên.</p>
        <div class="slip__acts">
          <button type="button" class="btn" :disabled="busy" @click="deciding = null"><X :size="15" /> Đóng</button>
          <button type="button" class="btn btn--primary" :disabled="busy" @click="confirmDecide"><CheckCheck :size="15" /> {{ deciding.action === "paid" ? "Đã chuyển" : "Từ chối" }}</button>
        </div>
      </div>
    </FormDialog>
  </div>
</template>
