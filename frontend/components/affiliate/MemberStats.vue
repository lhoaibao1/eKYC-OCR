<script setup lang="ts">
import { h } from "vue"
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { statusBadge } from "~/lib/affiliate/present"
import { formatMinor } from "~/lib/format/money"
import { formatStamp } from "~/lib/format/date"
import { coverColors, initials, quickRanges, quickWindow, statusTone, toneVar, type QuickRange, type Tone } from "~/lib/mx"
import { statusLabel } from "~/lib/affiliate/present"
import { feDocOrder, feShown } from "~/lib/affiliate/feFields"
import { toast } from "~/stores/toast"

// Thành viên → Hiệu suất (owner, 2026-10-11: "link toàn ra mã, không biết chiến dịch nào; đơn có mã nhưng không có
// chiến dịch"): every list names the campaign, each link shows its own clicks / orders / commission, a per-campaign
// summary, FE Credit leads, and the member's wallet (what was credited, withdrawn and the tax withheld).
// One time filter for all of it (Hôm nay first, like every filter); links and wallet are listed whatever the range.
type Row = Record<string, unknown> & { fe?: Record<string, string> }
type Credit = { id: string; publisher_id: string; period: string; gross: number; tax: number; amount: number; note: string; created_at: string }
type Withdrawal = { id: string; publisher_id: string; amount: number; tax?: number; net?: number; status: string; bank: string; note: string; requested_at: string; decided_at: string | null }
type WalletAdmin = { credits: Credit[]; withdrawals: Withdrawal[] }

const props = defineProps<{ id: string; row: Record<string, string> }>()
const { can } = useAccess()
const names = useNetworkNames()
const orderStatuses = useOrderStatuses()
const list = (path: string, on = true) => useQuery({ queryKey: [path], queryFn: () => api<{ data: Row[] }>(path), enabled: on })
const links = list("/api/v1/tracking-links", can("tracking.manage"))
const clicks = list(`/api/v1/clicks?publisher=${props.id}`, can("clicks.read"))
const conversions = list("/api/v1/conversions", can("conversions.read"))
const feLeads = list("/api/v1/deeplink-leads", can("fe_leads.read"))
const wallet = useQuery({ queryKey: ["/api/v1/wallet-admin"], queryFn: () => api<{ data: WalletAdmin }>("/api/v1/wallet-admin"), enabled: can("payments.manage") })

const range = ref<QuickRange | "all">("today")
const ranges = [...quickRanges, { key: "all", label: "Tất cả" }] as const
const win = computed(() => (range.value === "all" ? null : quickWindow(range.value)))
const inWin = (v: unknown) => {
  if (!win.value) return true
  const t = new Date(String(v ?? ""))
  return t >= win.value.from && t < win.value.to
}
const mine = (q: ReturnType<typeof list>) => computed(() => (q.data.value?.data ?? []).filter((r) => r.publisher_id === props.id))
const ownLinks = mine(links)
const ownClicks = computed(() => mine(clicks).value.filter((r) => inWin(r.occurred_at)))
const ownOrders = computed(() => mine(conversions).value.filter((r) => inWin(r.created_at)))
const ownFe = computed(() => mine(feLeads).value.filter((r) => inWin(r.created_at)))
const credits = computed(() => (wallet.data.value?.data.credits ?? []).filter((c) => c.publisher_id === props.id))
const withdrawals = computed(() => (wallet.data.value?.data.withdrawals ?? []).filter((x) => x.publisher_id === props.id))

const approved = (r: Row) => r.status === "approved" || r.status === "paid"
const sum = (rows: Row[], f: string) => rows.reduce((t, r) => t + (Number(r[f]) || 0), 0)
const pct = (a: number, b: number) => (b ? `${(Math.round((a / b) * 1000) / 10).toLocaleString("vi-VN")}%` : "—")
const linkCode = computed(() => new Map(ownLinks.value.map((l) => [String(l.id), String(l.code)])))

// Per link and per campaign, for the chosen range.
type Tally = { clicks: number; orders: number; approved: number; sale: number; commission: number }
const blank = (): Tally => ({ clicks: 0, orders: 0, approved: 0, sale: 0, commission: 0 })
const byLink = computed(() => {
  const m = new Map<string, Tally>()
  for (const c of ownClicks.value) {
    const k = String(c.link_id || "")
    const t = m.get(k) ?? blank()
    t.clicks++
    m.set(k, t)
  }
  return m
})
const linkRows = computed(() => ownLinks.value.map((l): Row & { clicks: number } => {
  const t = byLink.value.get(String(l.id)) ?? blank()
  return { ...l, clicks: t.clicks }
}))
const campaignRows = computed(() => {
  const m = new Map<string, Tally & { links: number }>()
  const get = (id: unknown) => {
    const k = String(id || "")
    const t = m.get(k) ?? { ...blank(), links: 0 }
    m.set(k, t)
    return t
  }
  for (const l of ownLinks.value) get(l.campaign_id).links++
  for (const c of ownClicks.value) get(c.campaign_id).clicks++
  for (const o of ownOrders.value) {
    const t = get(o.campaign_id)
    t.orders++
    t.sale += Number(o.sale_amount) || 0
    if (approved(o)) {
      t.approved++
      t.commission += Number(o.publisher_commission) || 0
    }
  }
  return [...m.entries()].map(([campaign_id, t]) => ({ campaign_id, ...t, rate: pct(t.orders, t.clicks) }))
    .filter((r) => r.links || r.clicks || r.orders)
    .sort((a, b) => b.orders - a.orders || b.clicks - a.clicks)
})

const kpis = computed(() => {
  const done = ownOrders.value.filter(approved)
  const out = [
    { label: "Lượt click", value: ownClicks.value.length.toLocaleString("vi-VN") },
    { label: "Đơn hàng", value: ownOrders.value.length.toLocaleString("vi-VN") },
    { label: "Đơn đã duyệt", value: done.length.toLocaleString("vi-VN") },
    { label: "Tỷ lệ chuyển đổi", value: pct(ownOrders.value.length, ownClicks.value.length), hint: "Đơn / click" },
    { label: "Giá trị đơn", value: formatMinor(sum(ownOrders.value, "sale_amount")) },
    { label: "Hoa hồng đơn đã duyệt", value: formatMinor(sum(done, "publisher_commission")) },
  ]
  if (ownFe.value.length) out.push({ label: "Lead FE Credit", value: ownFe.value.length.toLocaleString("vi-VN") })
  return out
})
const walletKpis = computed(() => {
  const paid = withdrawals.value.filter((x) => x.status === "paid")
  const pending = withdrawals.value.filter((x) => x.status === "pending")
  const credited = credits.value.reduce((t, c) => t + c.amount, 0)
  const out = paid.reduce((t, x) => t + x.amount, 0)
  const tax = paid.reduce((t, x) => t + (x.tax ?? 0), 0)
  const hold = pending.reduce((t, x) => t + x.amount, 0)
  return [
    { label: "Đã cộng vào ví", value: formatMinor(credited) },
    { label: "Đã rút", value: formatMinor(out), hint: `Thực nhận ${formatMinor(out - tax)}` },
    { label: "Thuế TNCN đã khấu trừ", value: formatMinor(tax) },
    { label: "Số dư khả dụng", value: formatMinor(credited - out - hold), hint: hold ? `Đang chờ rút ${formatMinor(hold)}` : undefined },
  ]
})

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast({ tone: "success", title: "Đã sao chép link" })
  } catch {
    toast({ tone: "error", title: "Không sao chép được" })
  }
}
type Cell = { getValue: () => unknown; row: { original: Row } }
const money = (info: Cell) => formatMinor(Number(info.getValue()) || 0)
const num = (info: Cell) => (Number(info.getValue()) || 0).toLocaleString("vi-VN")
const campaignCol = { id: "campaign", header: "Chiến dịch", accessorFn: (r: Row) => names.campaign(r.campaign_id) }
const subs = (r: Row) => ["sub1", "sub2", "sub3", "utm_source", "utm_medium", "utm_campaign", "utm_content", "utm_term"].map((k) => (r[k] ? `${k}=${r[k]}` : "")).filter(Boolean).join(" · ")

const linkColumns = [
  campaignCol,
  { accessorKey: "url", header: "Link", cell: (info: Cell) => h("span", { class: "ms-link" }, [h("span", { class: "ms-mono", title: String(info.getValue() ?? "") }, String(info.getValue() ?? "")), h("button", { type: "button", class: "ms-copy", onClick: () => copy(String(info.getValue() ?? "")) }, "Sao chép")]) },
  { id: "subs", header: "Sub / UTM", accessorFn: (r: Row) => subs(r) || "—" },
  { accessorKey: "created_at", header: "Ngày tạo", cell: (info: Cell) => formatStamp(info.getValue()) },
  { accessorKey: "clicks", header: "Click", cell: num },
  { accessorKey: "status", header: "Trạng thái", cell: (info: Cell) => statusBadge(info.getValue()) },
]
const clickColumns = [
  { accessorKey: "occurred_at", header: "Thời gian", cell: (info: Cell) => formatStamp(info.getValue()) },
  campaignCol,
  { id: "link", header: "Link", accessorFn: (r: Row) => linkCode.value.get(String(r.link_id)) || "—", cell: (info: Cell) => h("span", { class: "ms-mono" }, String(info.getValue())) },
  { accessorKey: "via", header: "Hình thức" },
  { id: "device", header: "Loại thiết bị", accessorFn: (r: Row) => r.device || "—" },
  { id: "ip", header: "IP", accessorFn: (r: Row) => r.ip || "—" },
  { accessorKey: "click_id", header: "Mã click", cell: (info: Cell) => h("span", { class: "ms-mono" }, String(info.getValue() ?? "")) },
]
const orderColumns = [
  { accessorKey: "created_at", header: "Ngày phát sinh", cell: (info: Cell) => formatStamp(info.getValue()) },
  { id: "order", header: "Mã đơn", accessorFn: (r: Row) => r.partner_order_id || r.external_order_id || "—", cell: (info: Cell) => h("span", { class: "ms-mono" }, String(info.getValue())) },
  campaignCol,
  { accessorKey: "sale_amount", header: "Giá trị đơn", cell: money },
  { accessorKey: "publisher_commission", header: "Hoa hồng", cell: money },
  { id: "status", header: "Trạng thái", accessorFn: (r: Row) => orderStatuses.label(r.biz_status) || r.status, cell: (info: Cell) => orderStatuses.badge(info.row.original) },
]
const campaignColumns = [
  campaignCol,
  { accessorKey: "links", header: "Link", cell: num },
  { accessorKey: "clicks", header: "Click", cell: num },
  { accessorKey: "orders", header: "Đơn", cell: num },
  { accessorKey: "approved", header: "Đã duyệt", cell: num },
  { accessorKey: "rate", header: "Tỷ lệ chuyển đổi" },
  { accessorKey: "sale", header: "Giá trị đơn", cell: money },
  { accessorKey: "commission", header: "Hoa hồng đã duyệt", cell: money },
]
const fe = (k: string) => (r: Row) => r.fe?.[k] || "—"
const feColumns = [
  { accessorKey: "created_at", header: "Thời gian", cell: (info: Cell) => formatStamp(info.getValue()) },
  campaignCol,
  { id: "trans_id", header: "trans_id", accessorFn: fe("trans_id") },
  { id: "full_name", header: "Khách hàng", accessorFn: fe("full_name") },
  { id: "phone", header: "SĐT", accessorFn: fe("phone_number") },
  { id: "fe_status", header: "Trạng thái FE", accessorFn: (r: Row) => (r.fe?.status_label && r.fe.status_label !== "--" ? r.fe.status_label : r.fe?.status) || "—" },
  { accessorKey: "publisher_commission", header: "Hoa hồng", cell: money },
]
const wdText: Record<string, string> = { pending: "Chờ chuyển", paid: "Đã chuyển", rejected: "Từ chối", cancelled: "Thành viên hủy" }
const creditColumns = [
  { accessorKey: "period", header: "Kỳ" },
  { accessorKey: "created_at", header: "Ngày cộng", cell: (info: Cell) => formatStamp(info.getValue()) },
  { accessorKey: "amount", header: "Số tiền", cell: money },
  { id: "note", header: "Ghi chú", accessorFn: (r: Row) => r.note || "—" },
]
const withdrawColumns = [
  { accessorKey: "requested_at", header: "Ngày yêu cầu", cell: (info: Cell) => formatStamp(info.getValue()) },
  { accessorKey: "amount", header: "Số tiền rút", cell: money },
  { accessorKey: "tax", header: "Thuế TNCN", cell: money },
  { id: "net", header: "Thực nhận", accessorFn: (r: Row) => r.net ?? (Number(r.amount) || 0) - (Number(r.tax) || 0), cell: money },
  { id: "status", header: "Trạng thái", accessorFn: (r: Row) => wdText[String(r.status)] ?? r.status },
  { accessorKey: "decided_at", header: "Ngày xử lý", cell: (info: Cell) => (info.getValue() ? formatStamp(info.getValue()) : "—") },
  { id: "bank", header: "Tài khoản nhận", accessorFn: (r: Row) => r.bank || "—" },
]

const tab = ref("campaigns")
const tabs = computed(() => [
  { key: "campaigns", label: "Theo chiến dịch", n: campaignRows.value.length, show: true },
  { key: "links", label: "Link theo dõi", n: ownLinks.value.length, show: can("tracking.manage") },
  { key: "clicks", label: "Lượt click", n: ownClicks.value.length, show: can("clicks.read") },
  { key: "orders", label: "Đơn hàng", n: ownOrders.value.length, show: can("conversions.read") },
  { key: "fe", label: "Lead FE Credit", n: ownFe.value.length, show: can("fe_leads.read") && mine(feLeads).value.length > 0 },
  { key: "wallet", label: "Ví", n: credits.value.length + withdrawals.value.length, show: can("payments.manage") },
].filter((t) => t.show))

// Phone (owner, 2026-10-12: "bê nguyên desktop qua"): the same numbers as tiles, each list as tappable rows with a
// detail sheet, 20 rows at a time.
const phone = usePhone()
const tileTones: Tone[] = ["blue", "violet", "green", "orange", "teal", "pink", "red"]
type Line = { key: string; title: string; sub: string; end?: string; endTone?: "plus" | "void"; pill?: [string, Tone]; cover?: string; copy?: string; detail: [string, string][] }
const when = (v: unknown) => (v ? formatStamp(v) : "—")
const orderNo = (r: Row) => String(r.partner_order_id || r.external_order_id || "—")
const orderState = (r: Row): [string, Tone] => [orderStatuses.label(r.biz_status) || statusLabel(String(r.status || "")), statusTone(String(r.status === "paid" ? "approved" : r.status || ""))]
const lines = computed<Line[]>(() => {
  switch (tab.value) {
    case "campaigns": return campaignRows.value.map((c) => ({
      key: c.campaign_id, title: names.campaign(c.campaign_id), cover: names.campaign(c.campaign_id),
      sub: `${c.links} link · ${c.clicks} click · ${c.orders} đơn${c.approved ? ` (${c.approved} duyệt)` : ""}`,
      end: formatMinor(c.commission), endTone: c.commission ? "plus" : undefined,
      detail: [["Chiến dịch", names.campaign(c.campaign_id)], ["Link", String(c.links)], ["Click", String(c.clicks)], ["Đơn", String(c.orders)], ["Đã duyệt", String(c.approved)], ["Tỷ lệ chuyển đổi", c.rate], ["Giá trị đơn", formatMinor(c.sale)], ["Hoa hồng đã duyệt", formatMinor(c.commission)]],
    }))
    case "links": return linkRows.value.map((l) => ({
      key: String(l.id), title: names.campaign(l.campaign_id), cover: names.campaign(l.campaign_id),
      sub: `${l.code} · ${l.clicks} click · tạo ${when(l.created_at)}`, pill: [statusLabel(String(l.status)), l.status === "active" ? "green" : "red"], copy: String(l.url || ""),
      detail: [["Chiến dịch", names.campaign(l.campaign_id)], ["Link", String(l.url || "")], ["Click (khoảng đang chọn)", String(l.clicks)], ["Sub / UTM", subs(l) || "—"], ["Ngày tạo", when(l.created_at)], ["Trạng thái", statusLabel(String(l.status))]],
    }))
    case "clicks": return ownClicks.value.map((c) => ({
      key: String(c.id), title: names.campaign(c.campaign_id),
      sub: [when(c.occurred_at), linkCode.value.get(String(c.link_id)), c.via, c.device].filter(Boolean).join(" · "),
      detail: [["Thời gian", when(c.occurred_at)], ["Chiến dịch", names.campaign(c.campaign_id)], ["Link", linkCode.value.get(String(c.link_id)) || "—"], ["Hình thức", String(c.via || "—")], ["Loại thiết bị", String(c.device || "—")], ["IP", String(c.ip || "—")], ["Mã click", String(c.click_id || "")]],
    }))
    case "orders": return ownOrders.value.map((o) => ({
      key: String(o.id), title: names.campaign(o.campaign_id), sub: `${when(o.created_at)} · #${orderNo(o)}`,
      end: formatMinor(Number(o.publisher_commission) || 0), endTone: approved(o) ? "plus" : undefined, pill: orderState(o),
      detail: [["Ngày phát sinh", when(o.created_at)], ["Mã đơn", orderNo(o)], ["Chiến dịch", names.campaign(o.campaign_id)], ["Giá trị đơn", formatMinor(Number(o.sale_amount) || 0)], ["Hoa hồng", formatMinor(Number(o.publisher_commission) || 0)], ["Trạng thái", orderState(o)[0]]],
    }))
    case "fe": return ownFe.value.map((r) => {
      const f = r.fe ?? {}
      const st = f.status_label && f.status_label !== "--" ? f.status_label : f.status || "—"
      const keys = [...feDocOrder, ...Object.keys(f).filter((k) => !feDocOrder.includes(k)).sort()].filter((k) => k !== "deeplink" && f[k] !== undefined && f[k] !== "")
      return { key: String(r.id), title: f.full_name || f.phone_number || String(f.trans_id || "Lead"), sub: `${when(r.created_at)} · ${st}`, end: formatMinor(Number(r.publisher_commission) || 0), copy: f.deeplink || undefined,
        detail: [["Chiến dịch", names.campaign(r.campaign_id)], ...keys.map((k) => [k, feShown(k, String(f[k]))] as [string, string])] }
    })
    default: return []
  }
})
// Paged (owner, 2026-10-24: "Hiệu suất cũng vậy… k có phân trang").
const linePager = usePager(lines, 20)
watch([tab, range], () => linePager.reset())
const open = ref<Line | null>(null)
const tabTitle = computed(() => tabs.value.find((t) => t.key === tab.value)?.label ?? "")
const wdTone = (s: string): Tone => (s === "paid" ? "green" : s === "pending" ? "orange" : "red")
</script>
<template>
  <div v-if="phone" class="msp">
    <div class="mx-chips" aria-label="Thời gian">
      <button v-for="r in ranges" :key="r.key" type="button" class="mx-chip" :aria-pressed="range === r.key" @click="range = r.key">{{ r.label }}</button>
    </div>
    <div class="mx-tiles mx-tiles--2">
      <div v-for="(k, i) in kpis" :key="k.label" class="mx-tile" :style="toneVar(tileTones[i % tileTones.length]!)">
        <small>{{ k.label }}</small><b>{{ k.value }}</b><span v-if="k.hint">{{ k.hint }}</span>
      </div>
    </div>
    <div class="mx-chips" aria-label="Mục">
      <button v-for="t in tabs" :key="t.key" type="button" class="mx-chip" :aria-pressed="tab === t.key" @click="tab = t.key">{{ t.label }} <b>{{ t.n }}</b></button>
    </div>
    <template v-if="tab === 'wallet'">
      <p class="mx-note">Ví tính từ trước đến nay, không theo bộ lọc thời gian.</p>
      <div class="mx-tiles mx-tiles--2">
        <div v-for="(k, i) in walletKpis" :key="k.label" class="mx-tile" :style="toneVar((['violet', 'green', 'orange', 'blue'] as const)[i]!)">
          <small>{{ k.label }}</small><b>{{ k.value }}</b><span v-if="k.hint">{{ k.hint }}</span>
        </div>
      </div>
      <section class="mx-card">
        <div class="mx-sect"><h2>Hoa hồng đã cộng</h2></div>
        <div v-for="c in credits" :key="c.id" class="mx-row">
          <span class="mx-row__main"><b>Kỳ {{ c.period }}</b><small>{{ when(c.created_at) }}{{ c.note ? ` · ${c.note}` : "" }}</small></span>
          <span class="mx-row__end"><span class="mx-money mx-money--plus">+{{ formatMinor(c.amount) }}</span></span>
        </div>
        <p v-if="!credits.length" class="msp-none">{{ wallet.isError.value ? "Không xem được ví." : "Chưa có file hoa hồng nào cộng cho thành viên này." }}</p>
      </section>
      <section class="mx-card">
        <div class="mx-sect"><h2>Lịch sử rút tiền</h2></div>
        <div v-for="x in withdrawals" :key="x.id" class="mx-row">
          <span class="mx-row__main"><b>{{ formatMinor(x.amount) }}</b><small>{{ when(x.requested_at) }} · thuế {{ formatMinor(x.tax ?? 0) }} · nhận {{ formatMinor(x.net ?? x.amount - (x.tax ?? 0)) }}</small></span>
          <span class="mx-pill" :style="toneVar(wdTone(x.status))">{{ wdText[x.status] ?? x.status }}</span>
        </div>
        <p v-if="!withdrawals.length" class="msp-none">Thành viên này chưa yêu cầu rút tiền.</p>
      </section>
    </template>
    <section v-else class="mx-card">
      <div class="mx-sect"><h2>{{ tabTitle }}</h2></div>
      <button v-for="l in linePager.rows" :key="l.key" type="button" class="mx-row" @click="open = l">
        <span v-if="l.cover" class="msp-cover" :style="{ background: `linear-gradient(140deg, ${coverColors(l.cover)[0]}, ${coverColors(l.cover)[1]})` }">{{ initials(l.cover) }}</span>
        <span class="mx-row__main"><b>{{ l.title }}</b><small>{{ l.sub }}</small></span>
        <span v-if="l.end || l.pill" class="mx-row__end">
          <span v-if="l.end" class="mx-money" :class="l.endTone ? `mx-money--${l.endTone}` : ''">{{ l.end }}</span>
          <span v-if="l.pill" class="mx-pill" :style="toneVar(l.pill[1])">{{ l.pill[0] }}</span>
        </span>
      </button>
      <p v-if="!lines.length" class="msp-none">Không có gì trong khoảng này.</p>
    </section>
    <AuPager v-if="tab !== 'wallet'" :pager="linePager" />
    <Teleport to="body">
      <div v-if="open" class="mx-sheet" role="dialog" aria-modal="true" @click.self="open = null">
        <div class="mx-sheet__panel">
          <span class="mx-sheet__grip" />
          <div class="mx-sheet__head"><b>{{ open.title }}</b></div>
          <dl class="mx-dl"><template v-for="[k, v] in open.detail" :key="k"><dt>{{ k }}</dt><dd>{{ v }}</dd></template></dl>
          <button v-if="open.copy" type="button" class="mx-btn" @click="copy(open.copy)">{{ tab === "fe" ? "Sao chép deeplink" : "Sao chép link" }}</button>
          <button type="button" class="mx-btn mx-btn--ghost" @click="open = null">Đóng</button>
        </div>
      </div>
    </Teleport>
  </div>
  <div v-else class="grid gap-4">
    <div class="ms-bar">
      <div class="ms-seg" role="group" aria-label="Thời gian">
        <button v-for="r in ranges" :key="r.key" type="button" :aria-pressed="range === r.key" @click="range = r.key">{{ r.label }}</button>
      </div>
    </div>
    <div class="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
      <KpiCard v-for="k in kpis" :key="k.label" :label="k.label" :value="k.value" :hint="k.hint" />
    </div>
    <Tabs v-model="tab">
      <TabsList class="flex h-auto flex-wrap">
        <TabsTrigger v-for="t in tabs" :key="t.key" :value="t.key">{{ t.label }} <span class="ms-n">{{ t.n }}</span></TabsTrigger>
      </TabsList>
      <TabsContent value="campaigns" class="mt-4">
        <DataTable :rows="campaignRows" :columns="campaignColumns" empty-title="Chưa có số liệu" empty-body="Trong khoảng này thành viên chưa có link, click hay đơn nào." />
      </TabsContent>
      <TabsContent value="links" class="mt-4">
        <p class="ms-note">Số click tính trong khoảng thời gian đang chọn.</p>
        <DataTable :rows="linkRows" :columns="linkColumns" empty-title="Chưa có link" empty-body="Thành viên này chưa có link theo dõi." />
      </TabsContent>
      <TabsContent value="clicks" class="mt-4">
        <DataTable :rows="ownClicks" :columns="clickColumns" empty-title="Chưa có lượt click" empty-body="Không có lượt click nào trong khoảng này." />
      </TabsContent>
      <TabsContent value="orders" class="mt-4">
        <DataTable :rows="ownOrders" :columns="orderColumns" empty-title="Chưa có đơn" empty-body="Không có đơn nào trong khoảng này." />
      </TabsContent>
      <TabsContent value="fe" class="mt-4">
        <DataTable :rows="ownFe" :columns="feColumns" empty-title="Chưa có lead" empty-body="Không có lead FE Credit nào trong khoảng này." />
      </TabsContent>
      <TabsContent value="wallet" class="mt-4">
        <div class="grid gap-4">
          <p class="ms-note">Ví tính từ trước đến nay, không theo bộ lọc thời gian.</p>
          <div class="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
            <KpiCard v-for="k in walletKpis" :key="k.label" :label="k.label" :value="k.value" :hint="k.hint" />
          </div>
          <h3 class="ms-h">Hoa hồng đã cộng vào ví</h3>
          <DataTable :rows="credits" :columns="creditColumns" :error="wallet.isError.value ? 'Không xem được ví.' : ''" empty-title="Chưa cộng lần nào" empty-body="Chưa có file hoa hồng nào cộng cho thành viên này." />
          <h3 class="ms-h">Lịch sử rút tiền</h3>
          <DataTable :rows="withdrawals" :columns="withdrawColumns" :error="wallet.isError.value ? 'Không xem được ví.' : ''" empty-title="Chưa rút lần nào" empty-body="Thành viên này chưa yêu cầu rút tiền." />
        </div>
      </TabsContent>
    </Tabs>
  </div>
</template>
<style scoped>
.ms-bar { display: flex; justify-content: flex-end; }
.ms-seg { display: inline-flex; gap: 4px; padding: 4px; border-radius: 999px; background: var(--hub-soft, #f3f2f8); }
.ms-seg button { height: 32px; padding: 0 14px; border-radius: 999px; font-size: .85rem; font-weight: 600; color: var(--hub-muted, #6b6880); }
.ms-seg button[aria-pressed="true"] { background: var(--hub-card, #fff); color: var(--hub-accent, #6d4aff); box-shadow: 0 1px 3px rgb(0 0 0 / .08); }
.ms-n { margin-left: 4px; font-size: .75rem; opacity: .65; }
.ms-note { margin: 0 0 8px; font-size: .82rem; color: var(--hub-muted, #6b6880); }
.ms-h { margin: 4px 0 0; font-size: .95rem; font-weight: 700; }
:deep(.ms-mono) { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .8rem; }
:deep(.ms-link) { display: inline-flex; align-items: center; gap: 8px; max-width: 360px; }
:deep(.ms-link .ms-mono) { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
:deep(.ms-copy) { flex-shrink: 0; font-size: .8rem; font-weight: 600; color: var(--hub-accent, #6d4aff); }
.msp { display: flex; flex-direction: column; gap: 14px; min-width: 0; }
.msp .mx-tile b { font-size: 16px; }
.msp-cover { flex-shrink: 0; width: 44px; height: 44px; border-radius: 14px; display: grid; place-items: center; color: #fff; font-size: 13px; font-weight: 900; }
.msp-none { margin: 0; padding: 18px 0 6px; text-align: center; font-size: 13.5px; color: var(--mx-muted); }
.msp-more { margin-top: 10px; align-self: center; }
</style>
