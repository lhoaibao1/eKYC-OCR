<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { format, subDays } from "date-fns"
import { ArrowDownRight, ArrowUpRight, CircleCheck, Coins, FileDown, MousePointerClick, Percent, ShoppingCart, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { toast } from "~/stores/toast"
import { statusLabel } from "~/lib/affiliate/present"
import { chartShort, chartValue, type ChartFormat } from "~/lib/format/compact"
import { initials, quickRanges, quickWindow, type QuickRange } from "~/lib/mx"

// Tổng quan (owner approved concepts A + B, 2026-10-12): B in light mode, A in dark mode — same layout. The
// commission of approved orders is the big card; clicks, orders, approved orders and the approval rate beside it;
// clicks & orders over time; orders by status; top campaigns; newest orders. Numbers from GET /dashboard/overview
// and /dashboard/series, within the viewer's data scope, by order date; the change is against the period before.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { can } = useAccess()
// Phones get the app home (components/affiliate/MobileHome.vue), known before the first paint.
const phone = ref(import.meta.client && window.matchMedia("(max-width: 767px)").matches)
const session = useSessionStore()

// Range: Hôm nay first (owner, 2026-10-11), the quick ranges, or a pair of days.
const ranges = [...quickRanges, { key: "custom", label: "Tùy chọn" }] as const
const range = ref<QuickRange | "custom">("today")
const ymd = (d: Date) => format(d, "yyyy-MM-dd")
const from = ref(ymd(subDays(new Date(), 6)))
const to = ref(ymd(new Date()))
// Filters (owner, 2026-10-18): one campaign, one member (for people who see a team).
const campaign = ref("")
const member = ref("")
// Team (a TeamLead's people) and Nhánh (an AM's people), owner 2026-10-18; the lists hold only who the viewer may see.
const team = ref("")
const branch = ref("")
type LineOption = { id: string; name: string; sub?: string }
const lines = useQuery({
  queryKey: ["/api/v1/dashboard/lines"],
  queryFn: () => api<{ data: { teams: LineOption[]; branches: LineOption[] } }>("/api/v1/dashboard/lines"),
  enabled: computed(() => !phone.value && can("publishers.read")),
  staleTime: 60_000,
})
const lineLabel = (o: LineOption) => (o.sub ? `${o.name} · ${o.sub}` : o.name)
const branchOptions = computed(() => [{ value: "", label: "Mọi nhánh" }, ...(lines.data.value?.data.branches ?? []).map((o) => ({ value: o.id, label: lineLabel(o) }))])
const names = useNetworkNames()
const campaignOptions = computed(() => [{ value: "", label: "Mọi chiến dịch" }, ...(names.campaigns.data.value?.data ?? []).map((c) => ({ value: String(c.id), label: String(c.name) })).sort((a, b) => a.label.localeCompare(b.label, "vi"))])
const memberOptions = computed(() => [{ value: "", label: "Mọi thành viên" }, ...(names.publishers.data.value?.data ?? []).map((p) => ({ value: String(p.id), label: String(p.name) })).sort((a, b) => a.label.localeCompare(b.label, "vi"))])
const rangeQuery = computed(() => {
  const filter = `${campaign.value ? `&campaign=${campaign.value}` : ""}${member.value ? `&publisher=${member.value}` : ""}${team.value ? `&team=${team.value}` : ""}${branch.value ? `&branch=${branch.value}` : ""}`
  if (range.value === "custom") return `from=${from.value}&to=${to.value}${filter}`
  const w = quickWindow(range.value)
  return `from=${ymd(w.from)}&to=${ymd(subDays(w.to, 1))}${filter}`
})
const beforeText = computed(() => ({ today: "hôm qua", yesterday: "hôm kia", "7d": "7 ngày trước", month: "kỳ trước", custom: "kỳ trước" })[range.value])


type Totals = { clicks: number; orders: number; approved: number; commission: number; sale: number; approval_rate: number | null }
type Series = { key: string; label: string; values: number[]; total: number }
type Overview = { buckets: string[]; hourly: boolean; totals: Totals; previous: Totals; spark: Record<string, number[]>; by_status: Series[] }
const overview = useQuery({
  queryKey: computed(() => ["/api/v1/dashboard/overview", rangeQuery.value]),
  queryFn: () => api<{ data: Overview }>(`/api/v1/dashboard/overview?${rangeQuery.value}`),
  placeholderData: (prev) => prev,
  enabled: computed(() => !phone.value),
})
const ov = computed(() => overview.data.value?.data)
type SeriesData = { buckets: string[]; hourly: boolean; series: Series[] }
const series = (metric: string, group: string, on: () => boolean = () => true) => useQuery({
  queryKey: computed(() => ["/api/v1/dashboard/series", rangeQuery.value, metric, group]),
  queryFn: () => api<{ data: SeriesData }>(`/api/v1/dashboard/series?${rangeQuery.value}&metric=${metric}&group=${group}`),
  placeholderData: (prev) => prev,
  enabled: computed(() => !phone.value && on()),
})

// The line: clicks & orders, commission, or the value of approved orders.
const tab = ref<"flow" | "commission" | "sale">("flow")
const clicksS = series("clicks", "none", () => tab.value === "flow")
const ordersS = series("orders", "none", () => tab.value === "flow")
const commissionS = series("commission", "none", () => tab.value === "commission")
const saleS = series("sale", "none", () => tab.value === "sale")
const sum = (d?: SeriesData) => (d?.series[0]?.values ?? d?.buckets.map(() => 0) ?? [])
const line = computed(() => {
  if (tab.value === "flow") {
    const c = clicksS.data.value?.data
    const o = ordersS.data.value?.data
    if (!c) return null
    return { buckets: c.buckets, hourly: c.hourly, main: { label: "click", values: sum(c), format: "count" as ChartFormat }, second: o ? { label: "đơn", values: sum(o), format: "count" as ChartFormat } : null }
  }
  const d = (tab.value === "commission" ? commissionS : saleS).data.value?.data
  if (!d) return null
  return { buckets: d.buckets, hourly: d.hourly, main: { label: tab.value === "commission" ? "hoa hồng" : "giá trị đơn duyệt", values: sum(d), format: "money" as ChartFormat }, second: null }
})

// Number cards.
type Kpi = { key: "clicks" | "orders" | "approved" | "approval_rate"; label: string; icon: unknown; tone: string }
const kpis: Kpi[] = [
  { key: "clicks", label: "Lượt click", icon: MousePointerClick, tone: "click" },
  { key: "orders", label: "Đơn hàng", icon: ShoppingCart, tone: "order" },
  { key: "approved", label: "Đơn đã duyệt", icon: CircleCheck, tone: "ok" },
  { key: "approval_rate", label: "Tỷ lệ duyệt", icon: Percent, tone: "rate" },
]
function change(key: keyof Totals) {
  const now = ov.value?.totals[key]
  const before = ov.value?.previous[key]
  if (now == null || before == null) return null
  if (key === "approval_rate") return { v: (now as number) - (before as number), points: true }
  if (!before) return null
  return { v: (((now as number) - (before as number)) / (before as number)) * 100, points: false }
}
const changeText = (c: { v: number; points: boolean }) => `${new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 1 }).format(Math.abs(c.v))}${c.points ? " điểm" : "%"}`
const kpiValue = (k: Kpi) => {
  const v = ov.value?.totals[k.key]
  if (v == null) return "—"
  return k.key === "approval_rate" ? chartValue(v, "percent") : chartShort(v, "count")
}

// Orders by status.
const statusTone: Record<string, string> = { pending: "#F59E0B", approved: "#10B981", paid: "#14B8A6", hold: "#8B5CF6", rejected: "#F43F5E", cancelled: "#94A3B8" }
const statuses = computed(() => (ov.value?.by_status ?? []).filter((s) => s.total > 0).map((s) => ({ key: s.key, label: statusLabel(s.key), value: s.total, color: statusTone[s.key] ?? "#94A3B8" })))
const statusSum = computed(() => statuses.value.reduce((n, s) => n + s.value, 0))

// Top campaigns: orders and commission per campaign.
const topOrders = series("orders", "campaign")
const topCommission = series("commission", "campaign")
const tones = ["#6D4BFF", "#F59E0B", "#0EA5E9", "#10B981", "#F43F5E"]
const top = computed(() => {
  const list = (topOrders.data.value?.data.series ?? []).filter((s) => s.key !== "other" && s.total > 0).slice(0, 5)
  const money = new Map((topCommission.data.value?.data.series ?? []).map((s) => [s.key, s.total]))
  const max = Math.max(1, ...list.map((s) => s.total))
  return list.map((s, i) => ({ key: s.key, name: s.label, orders: s.total, money: money.get(s.key) ?? 0, w: (s.total / max) * 100, color: tones[i % tones.length]! }))
})

// Doanh số: one row per member, team or branch (GET /dashboard/sales), for people who see more than themselves.
type SalesRow = { key: string; name: string; sub?: string; members?: number; clicks: number; orders: number; approved: number; sale: number; commission: number; approval_rate: number | null }
const salesBy = ref<"member" | "team" | "branch">("member")
const salesTabs = computed(() => [
  { key: "member" as const, label: "Thành viên" },
  // No Team tab (owner, 2026-10-23: "có nhánh r thì đâu cần thiết team").
  ...((lines.data.value?.data.branches.length ?? 0) ? [{ key: "branch" as const, label: "Nhánh" }] : []),
])
const sales = useQuery({
  queryKey: computed(() => ["/api/v1/dashboard/sales", rangeQuery.value, salesBy.value]),
  queryFn: () => api<{ data: { rows: SalesRow[] } }>(`/api/v1/dashboard/sales?${rangeQuery.value}&by=${salesBy.value}`),
  placeholderData: (prev) => prev,
  enabled: computed(() => !phone.value && can("publishers.read")),
})
const salesAll = computed(() => sales.data.value?.data.rows ?? [])
const salesOpen = ref(false)
watch(salesBy, () => { salesOpen.value = false })
const salesRows = computed(() => (salesOpen.value ? salesAll.value : salesAll.value.slice(0, 10)))
const salesMax = computed(() => Math.max(1, ...salesAll.value.map((r) => r.commission)))
const noneKey = "00000000-0000-0000-0000-000000000000"
const salesSum = computed(() => salesAll.value.reduce((t, r) => ({ clicks: t.clicks + r.clicks, orders: t.orders + r.orders, approved: t.approved + r.approved, sale: t.sale + r.sale, commission: t.commission + r.commission }), { clicks: 0, orders: 0, approved: 0, sale: 0, commission: 0 }))
const rate = (r: SalesRow) => (r.approval_rate == null ? "—" : chartValue(r.approval_rate, "percent"))
// A row narrows the whole dashboard to that member / team / branch.
function pickRow(r: SalesRow) {
  if (r.key === noneKey) return
  if (salesBy.value === "member") member.value = member.value === r.key ? "" : r.key
  else if (salesBy.value === "team") team.value = team.value === r.key ? "" : r.key
  else branch.value = branch.value === r.key ? "" : r.key
}
const picked = (r: SalesRow) => r.key === (salesBy.value === "member" ? member.value : salesBy.value === "team" ? team.value : branch.value)
const filtered = computed(() => Boolean(campaign.value || member.value || team.value || branch.value))
function clearFilters() {
  campaign.value = member.value = team.value = branch.value = ""
}
const salesExporting = ref(false)
async function exportSales() {
  if (salesExporting.value) return
  salesExporting.value = true
  try {
    const tab = salesTabs.value.find((t) => t.key === salesBy.value)?.label ?? ""
    const first = salesBy.value === "member" ? ["Thành viên", "Mã RD · quản lý"] : salesBy.value === "team" ? ["TeamLead", "Team", "Số thành viên"] : ["AM", "Vùng", "Số thành viên"]
    const columns = [...first, "Lượt click", "Đơn", "Đơn đã duyệt", "Tỷ lệ duyệt (%)", "Giá trị đơn duyệt", "Hoa hồng"]
    const rows = salesAll.value.map((r) => [r.name, r.sub ?? "", ...(salesBy.value === "member" ? [] : [r.members ?? 0]), r.clicks, r.orders, r.approved, r.approval_rate == null ? "" : Math.round(r.approval_rate * 10) / 10, r.sale, r.commission])
    const res = await fetch("/api/v1/export.xlsx", { method: "POST", credentials: "include", headers: { "content-type": "application/json" }, body: JSON.stringify({ name: `Doanh số theo ${tab.toLowerCase()}`, columns, rows }) })
    if (!res.ok) throw new Error("Không xuất được file")
    const file = /filename="([^"]+)"/.exec(res.headers.get("content-disposition") ?? "")?.[1] ?? "doanh-so.xlsx"
    const url = URL.createObjectURL(await res.blob())
    const a = document.createElement("a")
    a.href = url
    a.download = file
    a.click()
    setTimeout(() => URL.revokeObjectURL(url), 2000)
  } catch (err) {
    toast({ tone: "error", title: err instanceof Error ? err.message : "Không xuất được file" })
  } finally {
    salesExporting.value = false
  }
}

const art = useCampaignArt()
// Newest orders.
type Order = { id: string; campaign_id?: string; campaign_name?: string; external_order_id?: string; status: string; created_at: string; publisher_commission: number }
const recent = useQuery({
  queryKey: ["/api/v1/conversions", "recent"],
  queryFn: () => api<{ data: Order[] }>("/api/v1/conversions?limit=5"),
  enabled: computed(() => !phone.value && can("conversions.read")),
})
const orders = computed(() => recent.data.value?.data ?? [])
const campaignTone = (name: string) => tones[[...name].reduce((h, c) => (h * 31 + c.charCodeAt(0)) >>> 0, 0) % tones.length]!
const at = (iso: string) => { const d = new Date(iso); return Number.isNaN(d.getTime()) ? "" : format(d, "HH:mm dd/MM") }
const todayText = new Intl.DateTimeFormat("vi-VN", { weekday: "long", day: "2-digit", month: "2-digit", year: "numeric" }).format(new Date())
const hello = computed(() => {
  const h = new Date().getHours()
  return h < 11 ? "Chào buổi sáng" : h < 14 ? "Chào buổi trưa" : h < 18 ? "Chào buổi chiều" : "Chào buổi tối"
})
const vnd = (n: number) => new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 0 }).format(Math.round(n || 0))
const firstName = computed(() => (session.user?.display_name || "").trim().split(/\s+/).pop() || "")
</script>
<template>
  <MobileHome v-if="phone" />
  <div v-else class="dsh">
    <header class="dsh-head">
      <div>
        <small>{{ hello }}{{ firstName ? `, ${firstName}` : "" }} · {{ todayText }}</small>
        <h1>Tổng quan</h1>
      </div>
      <div class="dsh-range">
        <div class="dsh-filters">
          <Combobox v-model="campaign" :options="campaignOptions" placeholder="Mọi chiến dịch" class="dsh-filter" />
          <Combobox v-if="branchOptions.length > 1" v-model="branch" :options="branchOptions" placeholder="Mọi nhánh" class="dsh-filter" />
          <Combobox v-if="can('publishers.read')" v-model="member" :options="memberOptions" placeholder="Mọi thành viên" class="dsh-filter" />
          <button v-if="filtered" type="button" class="dsh-clear" title="Bỏ lọc" @click="clearFilters"><X :size="15" /> Bỏ lọc</button>
        </div>
        <nav class="dsh-seg" aria-label="Khoảng thời gian">
          <button v-for="r in ranges" :key="r.key" type="button" :aria-pressed="range === r.key" @click="range = r.key">{{ r.label }}</button>
        </nav>
        <div v-if="range === 'custom'" class="dsh-custom"><DateRangePicker :from="from" :to="to" @update:from="from = $event" @update:to="to = $event" /></div>
      </div>
    </header>

    <section class="dsh-top">
      <article class="dsh-hero">
        <div class="dsh-hero__row">
          <span class="dsh-hero__label"><span class="dsh-hero__ic"><Coins :size="18" /></span>Hoa hồng đơn đã duyệt</span>
          <span v-if="change('commission')" class="dsh-hero__chg"><component :is="change('commission')!.v >= 0 ? ArrowUpRight : ArrowDownRight" :size="14" />{{ changeText(change("commission")!) }}</span>
        </div>
        <div class="dsh-hero__money">{{ ov ? vnd(ov.totals.commission) : "—" }}<span>đ</span></div>
        <div class="dsh-hero__sub">{{ ov ? `${ov.totals.approved.toLocaleString("vi-VN")} đơn duyệt · giá trị đơn ${chartShort(ov.totals.sale, "money")} · ${beforeText} ${chartShort(ov.previous.commission, "money")}` : "" }}</div>
        <DashSpark class="dsh-hero__spark" :values="ov?.spark.commission ?? []" :width="600" :height="120" strong />
      </article>
      <article v-for="k in kpis" :key="k.key" class="dsh-kpi" :class="`dsh-kpi--${k.tone}`">
        <div class="dsh-kpi__row">
          <span class="dsh-kpi__label"><span class="dsh-kpi__ic"><component :is="k.icon" :size="18" /></span>{{ k.label }}</span>
          <span v-if="change(k.key)" class="dsh-chg" :class="change(k.key)!.v >= 0 ? 'dsh-chg--up' : 'dsh-chg--down'"><component :is="change(k.key)!.v >= 0 ? ArrowUpRight : ArrowDownRight" :size="13" />{{ changeText(change(k.key)!) }}</span>
        </div>
        <div class="dsh-kpi__row dsh-kpi__row--end">
          <b>{{ kpiValue(k) }}</b>
          <DashSpark class="dsh-kpi__spark" :values="ov?.spark[k.key] ?? []" />
        </div>
      </article>
    </section>

    <section class="dsh-mid">
      <article class="dsh-card">
        <div class="dsh-card__head">
          <nav class="dsh-tabs">
            <button type="button" :aria-pressed="tab === 'flow'" @click="tab = 'flow'">Click &amp; đơn</button>
            <button type="button" :aria-pressed="tab === 'commission'" @click="tab = 'commission'">Hoa hồng</button>
            <button type="button" :aria-pressed="tab === 'sale'" @click="tab = 'sale'">Giá trị đơn</button>
          </nav>
          <div v-if="tab === 'flow'" class="dsh-legend"><span><i class="dsh-legend__main" />Click (trục trái)</span><span><i class="dsh-legend__second" />Đơn (trục phải)</span></div>
        </div>
        <DashLine v-if="line" :buckets="line.buckets" :hourly="line.hourly" :main="line.main" :second="line.second" :height="330" />
        <div v-else class="dsh-blank" />
      </article>
      <article class="dsh-card">
        <div class="dsh-card__head"><b>Đơn theo trạng thái</b><NuxtLink v-if="can('conversions.read')" to="/report/orders">Xem đơn</NuxtLink></div>
        <div class="dsh-ringwrap">
          <DashRing :parts="statuses" :size="176" :thick="16">
            <div><b class="dsh-ring__n">{{ statusSum.toLocaleString("vi-VN") }}</b><small>đơn</small></div>
          </DashRing>
        </div>
        <div class="dsh-status">
          <div v-for="s in statuses" :key="s.key"><i :style="{ background: s.color, color: s.color }" /><span>{{ s.label }}</span><b>{{ s.value.toLocaleString("vi-VN") }}</b><small>{{ statusSum ? Math.round((s.value / statusSum) * 100) : 0 }}%</small></div>
          <p v-if="ov && !statuses.length" class="dsh-none">Chưa có đơn trong khoảng này.</p>
        </div>
      </article>
    </section>

    <section v-if="can('publishers.read')" class="dsh-card dsh-sales">
      <div class="dsh-card__head">
        <div class="dsh-sales__title">
          <b>Doanh số</b>
          <nav class="dsh-tabs">
            <button v-for="t in salesTabs" :key="t.key" type="button" :aria-pressed="salesBy === t.key" @click="salesBy = t.key">{{ t.label }}</button>
          </nav>
        </div>
        <button v-if="salesAll.length" type="button" class="dsh-export" :disabled="salesExporting" @click="exportSales"><FileDown :size="15" /> Xuất Excel</button>
      </div>
      <div class="dsh-sales__scroll">
        <table class="dsh-table">
          <thead>
            <tr>
              <th class="dsh-table__rank">#</th>
              <th class="dsh-table__name">{{ salesBy === "member" ? "Thành viên" : salesBy === "team" ? "TeamLead · Team" : "AM · Vùng" }}</th>
              <th v-if="salesBy !== 'member'">Thành viên</th>
              <th>Click</th>
              <th>Đơn</th>
              <th>Đã duyệt</th>
              <th>Tỷ lệ duyệt</th>
              <th>Giá trị đơn duyệt</th>
              <th class="dsh-table__money">Hoa hồng</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(r, i) in salesRows" :key="r.key" :class="{ 'is-none': r.key === noneKey, 'is-picked': picked(r) }" :title="r.key === noneKey ? '' : picked(r) ? 'Bấm để bỏ lọc' : 'Bấm để lọc cả trang theo dòng này'" @click="pickRow(r)">
              <td class="dsh-table__rank">{{ r.key === noneKey ? "" : i + 1 }}</td>
              <td class="dsh-table__name">
                <span class="dsh-who"><span class="dsh-ava" :style="{ '--c': campaignTone(r.name) }">{{ initials(r.name) }}</span><span><b>{{ r.name || "—" }}</b><small v-if="r.sub">{{ r.sub }}</small></span></span>
              </td>
              <td v-if="salesBy !== 'member'">{{ (r.members ?? 0).toLocaleString("vi-VN") }}</td>
              <td>{{ r.clicks.toLocaleString("vi-VN") }}</td>
              <td>{{ r.orders.toLocaleString("vi-VN") }}</td>
              <td>{{ r.approved.toLocaleString("vi-VN") }}</td>
              <td>{{ rate(r) }}</td>
              <td>{{ vnd(r.sale) }}</td>
              <td class="dsh-table__money"><b>{{ vnd(r.commission) }}</b><span class="dsh-bar"><i :style="{ width: `${(r.commission / salesMax) * 100}%`, '--c': 'var(--d-line1)' }" /></span></td>
            </tr>
          </tbody>
          <tfoot v-if="salesAll.length > 1">
            <tr>
              <td />
              <td class="dsh-table__name"><b>Tổng {{ salesAll.length.toLocaleString("vi-VN") }} dòng</b></td>
              <td v-if="salesBy !== 'member'" />
              <td>{{ salesSum.clicks.toLocaleString("vi-VN") }}</td>
              <td>{{ salesSum.orders.toLocaleString("vi-VN") }}</td>
              <td>{{ salesSum.approved.toLocaleString("vi-VN") }}</td>
              <td />
              <td>{{ vnd(salesSum.sale) }}</td>
              <td class="dsh-table__money"><b>{{ vnd(salesSum.commission) }}</b></td>
            </tr>
          </tfoot>
        </table>
      </div>
      <p v-if="sales.data.value && !salesAll.length" class="dsh-none">Chưa có click hay đơn trong khoảng này.</p>
      <button v-if="salesAll.length > 10" type="button" class="dsh-more" @click="salesOpen = !salesOpen">{{ salesOpen ? "Thu gọn" : `Xem tất cả ${salesAll.length.toLocaleString("vi-VN")} dòng` }}</button>
    </section>

    <section class="dsh-bottom">
      <article class="dsh-card">
        <div class="dsh-card__head"><b>Top chiến dịch</b><NuxtLink to="/report/orders">Báo cáo</NuxtLink></div>
        <div v-for="(c, i) in top" :key="c.key" class="dsh-toprow">
          <span class="dsh-logo" :style="{ '--c': c.color }"><img v-if="art(c.key)" :src="art(c.key)" alt="" loading="lazy" /><template v-else>{{ initials(c.name) }}</template></span>
          <b class="dsh-toprow__name" :title="c.name">{{ c.name }}</b>
          <span class="dsh-bar"><i :style="{ width: `${c.w}%`, '--c': c.color }" /></span>
          <b class="dsh-toprow__n">{{ c.orders.toLocaleString("vi-VN") }} đơn</b>
          <small class="dsh-toprow__m">{{ chartShort(c.money, "money") }}</small>
          <span class="sr-only">{{ i + 1 }}</span>
        </div>
        <p v-if="topOrders.data.value && !top.length" class="dsh-none">Chưa có đơn trong khoảng này.</p>
      </article>
      <article v-if="can('conversions.read')" class="dsh-card">
        <div class="dsh-card__head"><b>Đơn mới nhất</b><NuxtLink to="/report/orders">Tất cả đơn</NuxtLink></div>
        <NuxtLink v-for="o in orders" :key="o.id" to="/report/orders" class="dsh-order">
          <span class="dsh-logo" :style="{ '--c': campaignTone(o.campaign_name || '?') }"><img v-if="art(o.campaign_id)" :src="art(o.campaign_id)" alt="" loading="lazy" /><template v-else>{{ initials(o.campaign_name || "Đơn") }}</template></span>
          <span class="dsh-order__main"><b>{{ o.campaign_name || "Đơn hàng" }}</b><small>{{ o.external_order_id ? `#${o.external_order_id} · ` : "" }}{{ at(o.created_at) }}</small></span>
          <span class="dsh-pill" :style="{ '--c': statusTone[o.status] ?? '#94A3B8' }"><i />{{ statusLabel(o.status) }}</span>
        </NuxtLink>
        <p v-if="recent.data.value && !orders.length" class="dsh-none">Chưa có đơn.</p>
      </article>
    </section>
  </div>
</template>
<style scoped>
/* Light = concept B (white cards, pastel number cards); dark = concept A (glass cards, glowing accents). */
.dsh {
  --d-text: #1a1530; --d-muted: #6e6a85; --d-soft: #a6a2bc; --d-line: #ece9f6; --d-track: #f1eff8;
  --d-card: #fff; --d-cardbd: transparent; --d-shadow: 0 1px 2px rgba(40, 20, 90, .04), 0 14px 40px -12px rgba(60, 30, 140, .14);
  --d-line1: #6d4bff; --d-second: #0ea5e9; --d-area: .26; --d-tip: #1a1530; --d-tipbd: transparent; --d-accent: #6d4bff;
  position: relative; display: grid; gap: 18px; min-width: 0; color: var(--d-text);
  font-variant-numeric: tabular-nums;
}
html[data-mode="dark"] .dsh {
  --d-text: #fff; --d-muted: rgba(255, 255, 255, .58); --d-soft: rgba(255, 255, 255, .38); --d-line: rgba(255, 255, 255, .07); --d-track: rgba(255, 255, 255, .06);
  --d-card: linear-gradient(180deg, rgba(255, 255, 255, .055), rgba(255, 255, 255, .025)); --d-cardbd: rgba(255, 255, 255, .08); --d-shadow: inset 0 1px 0 rgba(255, 255, 255, .06);
  --d-line1: #8b6cff; --d-second: #22d3ee; --d-area: .42; --d-tip: rgba(20, 18, 40, .92); --d-tipbd: rgba(255, 255, 255, .12); --d-accent: #b9a8ff;
}
.dsh::before { content: ""; position: absolute; inset: -40px -40px auto; height: 520px; z-index: -1; pointer-events: none;
  background: radial-gradient(700px 380px at 30% -10%, rgba(155, 92, 255, .16), transparent 70%), radial-gradient(520px 360px at 100% 20%, rgba(255, 111, 168, .1), transparent 70%); }
html[data-mode="dark"] .dsh::before { background: radial-gradient(640px 400px at 25% -8%, rgba(124, 92, 255, .32), transparent 70%), radial-gradient(520px 380px at 100% 30%, rgba(34, 211, 238, .12), transparent 70%), radial-gradient(520px 320px at 60% 110%, rgba(255, 95, 162, .1), transparent 70%); }

.dsh-head { display: flex; flex-wrap: wrap; align-items: flex-end; justify-content: space-between; gap: 12px 24px; }
.dsh-head small { font-size: 13px; color: var(--d-soft); }
.dsh-head h1 { margin: 4px 0 0; font-size: 28px; font-weight: 800; letter-spacing: -.02em; color: var(--d-text) !important; }
.dsh-range { display: grid; gap: 8px; justify-items: end; }
.dsh-seg { display: inline-flex; gap: 2px; padding: 4px; border-radius: 14px; background: var(--d-card); border: 1px solid var(--d-cardbd); box-shadow: 0 6px 18px -8px rgba(60, 30, 140, .18); }
.dsh-seg button { padding: 8px 15px; border: 0; border-radius: 10px; background: transparent; color: var(--d-muted); font: inherit; font-size: 13px; font-weight: 500; cursor: pointer; }
.dsh-seg button[aria-pressed="true"] { background: linear-gradient(135deg, #6d4bff, #9b5cff); color: #fff; font-weight: 700; }
html[data-mode="dark"] .dsh-seg button[aria-pressed="true"] { background: #fff; color: #0b0a1a; }
.dsh-custom { min-width: 300px; }
.dsh-filters { display: flex; gap: 8px; justify-content: flex-end; }
.dsh-filter { width: 210px !important; }
.dsh-filters { flex-wrap: wrap; align-items: center; }
.dsh-clear, .dsh-export, .dsh-more { display: inline-flex; align-items: center; gap: 6px; height: 36px; padding: 0 12px; border-radius: 10px; border: 1px solid var(--d-line); background: var(--d-card); color: var(--d-muted); font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.dsh-clear:hover, .dsh-export:hover, .dsh-more:hover { color: var(--d-accent); border-color: color-mix(in srgb, var(--d-accent) 40%, transparent); }

.dsh-sales__title { display: flex; align-items: center; gap: 22px; flex-wrap: wrap; }
.dsh-sales__title > b { font-size: 16px; font-weight: 700; }
.dsh-sales__title .dsh-tabs button { padding-bottom: 4px; }
.dsh-sales__scroll { overflow-x: auto; margin: 0 -6px; }
.dsh-table { width: 100%; min-width: 880px; border-collapse: collapse; font-size: 13.5px; }
.dsh-table th { padding: 10px 10px; font-size: 12px; font-weight: 600; color: var(--d-soft); text-align: right; white-space: nowrap; border-bottom: 1px solid var(--d-line); }
.dsh-table td { padding: 10px 10px; text-align: right; white-space: nowrap; border-top: 1px solid var(--d-line); }
.dsh-table tbody tr:first-child td { border-top: 0; }
.dsh-table tbody tr { cursor: pointer; }
.dsh-table tbody tr:hover td { background: color-mix(in srgb, var(--d-line1) 5%, transparent); }
.dsh-table tbody tr.is-picked td { background: color-mix(in srgb, var(--d-line1) 10%, transparent); }
.dsh-table tbody tr.is-none { cursor: default; color: var(--d-muted); }
.dsh-table tbody tr.is-none:hover td { background: none; }
.dsh-table tfoot td { border-top: 1px solid var(--d-line); font-weight: 700; padding-top: 12px; }
.dsh-table__rank { width: 28px; text-align: left !important; color: var(--d-soft); font-size: 12.5px; }
.dsh-table__name { text-align: left !important; max-width: 340px; }
.dsh-table__money { width: 170px; }
.dsh-table__money b { display: block; }
.dsh-table__money .dsh-bar { display: block; height: 5px; margin-top: 6px; }
.dsh-who { display: flex; align-items: center; gap: 10px; min-width: 0; }
.dsh-who > span:last-child { display: flex; flex-direction: column; min-width: 0; }
.dsh-who b { font-weight: 600; overflow: hidden; text-overflow: ellipsis; }
.dsh-who small { font-size: 12px; color: var(--d-soft); overflow: hidden; text-overflow: ellipsis; }
.dsh-ava { flex-shrink: 0; width: 32px; height: 32px; border-radius: 10px; display: grid; place-items: center; font-size: 11.5px; font-weight: 800; color: var(--c); background: color-mix(in srgb, var(--c) 12%, transparent); }
.dsh-more { margin-top: 12px; width: 100%; justify-content: center; }

.dsh-top { display: grid; grid-template-columns: 1.25fr 1fr 1fr; grid-template-rows: auto auto; gap: 16px; }
.dsh-hero { grid-row: span 2; position: relative; overflow: hidden; display: flex; flex-direction: column; padding: 22px 24px 0; border-radius: 26px; color: #fff;
  background: linear-gradient(140deg, #6d4bff 0%, #8e54ff 45%, #e2549c 100%); box-shadow: 0 22px 50px -16px rgba(109, 75, 255, .6); min-height: 250px; }
.dsh-hero::before { content: ""; position: absolute; right: -60px; top: -80px; width: 260px; height: 260px; border-radius: 50%; background: radial-gradient(circle, rgba(255, 255, 255, .3), transparent 65%); }
.dsh-hero > * { position: relative; }
.dsh-hero__row { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.dsh-hero__label { display: flex; align-items: center; gap: 10px; font-size: 14px; font-weight: 600; }
.dsh-hero__ic { width: 34px; height: 34px; border-radius: 11px; background: rgba(255, 255, 255, .22); display: grid; place-items: center; }
.dsh-hero__chg { display: inline-flex; align-items: center; gap: 3px; height: 24px; padding: 0 9px; border-radius: 8px; background: rgba(255, 255, 255, .22); font-size: 12.5px; font-weight: 700; }
.dsh-hero__money { margin-top: 18px; font-size: 46px; font-weight: 800; letter-spacing: -.035em; line-height: 1; overflow-wrap: anywhere; }
.dsh-hero__money span { margin-left: 6px; font-size: 24px; opacity: .8; }
.dsh-hero__sub { margin-top: 8px; font-size: 13px; opacity: .85; }
.dsh-hero__spark { color: #fff; width: calc(100% + 48px) !important; height: 110px; margin: auto -24px 0; }

.dsh-kpi { position: relative; overflow: hidden; display: flex; flex-direction: column; justify-content: space-between; gap: 16px; padding: 18px 20px; border-radius: 24px; min-width: 0;
  color: var(--k); background: linear-gradient(150deg, var(--k1), var(--k2)); }
.dsh-kpi::after { content: ""; position: absolute; right: -30px; bottom: -40px; width: 130px; height: 130px; border-radius: 50%; background: rgba(255, 255, 255, .45); }
.dsh-kpi > * { position: relative; z-index: 1; }
.dsh-kpi--click { --k: #4f46e5; --k1: #eef0ff; --k2: #dce0ff; }
.dsh-kpi--order { --k: #0284c7; --k1: #e6f7fe; --k2: #cbeffd; }
.dsh-kpi--ok { --k: #059669; --k1: #e7f8f0; --k2: #c9f0dd; }
.dsh-kpi--rate { --k: #d97706; --k1: #fff5e5; --k2: #ffe6bf; }
html[data-mode="dark"] .dsh-kpi { background: var(--d-card); border: 1px solid var(--d-cardbd); box-shadow: var(--d-shadow); }
html[data-mode="dark"] .dsh-kpi::after { display: none; }
html[data-mode="dark"] .dsh-kpi--click { --k: #8b6cff; }
html[data-mode="dark"] .dsh-kpi--order { --k: #22d3ee; }
html[data-mode="dark"] .dsh-kpi--ok { --k: #34d399; }
html[data-mode="dark"] .dsh-kpi--rate { --k: #fbbf24; }
.dsh-kpi__row { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.dsh-kpi__row--end { align-items: flex-end; }
.dsh-kpi__label { display: flex; align-items: center; gap: 10px; font-size: 13.5px; font-weight: 600; }
html[data-mode="dark"] .dsh-kpi__label { color: var(--d-muted); }
.dsh-kpi__ic { width: 34px; height: 34px; border-radius: 11px; background: #fff; display: grid; place-items: center; box-shadow: 0 4px 12px color-mix(in srgb, var(--k) 18%, transparent); }
html[data-mode="dark"] .dsh-kpi__ic { background: color-mix(in srgb, var(--k) 16%, transparent); box-shadow: 0 0 18px color-mix(in srgb, var(--k) 30%, transparent); color: var(--k); }
.dsh-kpi b { font-size: 32px; font-weight: 800; letter-spacing: -.03em; line-height: 1; color: var(--d-text); }
.dsh-kpi__spark { color: var(--k); }
.dsh-chg { display: inline-flex; align-items: center; gap: 2px; height: 22px; padding: 0 8px 0 5px; border-radius: 7px; font-size: 12px; font-weight: 700; white-space: nowrap; background: rgba(255, 255, 255, .75); }
.dsh-chg--up { color: #059669; }
.dsh-chg--down { color: #e11d48; }
html[data-mode="dark"] .dsh-chg--up { color: #34d399; background: rgba(52, 211, 153, .14); }
html[data-mode="dark"] .dsh-chg--down { color: #fb7185; background: rgba(251, 113, 133, .14); }

.dsh-card { min-width: 0; padding: 20px 22px; border-radius: 24px; background: var(--d-card); border: 1px solid var(--d-cardbd); box-shadow: var(--d-shadow); }
.dsh-card__head { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 12px; }
.dsh-card__head > b { font-size: 16px; font-weight: 700; }
.dsh-card__head a { font-size: 13px; font-weight: 600; color: var(--d-accent); text-decoration: none; }
.dsh-tabs { display: flex; gap: 18px; }
.dsh-tabs button { padding: 0 0 6px; border: 0; border-bottom: 2px solid transparent; background: none; font: inherit; font-size: 14px; font-weight: 500; color: var(--d-soft); cursor: pointer; }
.dsh-tabs button[aria-pressed="true"] { color: var(--d-text); font-weight: 700; border-bottom-color: var(--d-line1); }
.dsh-legend { display: flex; gap: 16px; font-size: 12.5px; color: var(--d-muted); }
.dsh-legend span { display: inline-flex; align-items: center; gap: 6px; }
.dsh-legend i { width: 16px; height: 3px; border-radius: 2px; }
.dsh-legend__main { background: linear-gradient(90deg, var(--d-line1), #ff5fa2); }
.dsh-legend__second { background: var(--d-second); }
.dsh-blank { height: 330px; }

.dsh-mid { display: grid; grid-template-columns: minmax(0, 1fr) 360px; gap: 16px; }
.dsh-ringwrap { display: flex; justify-content: center; margin: 6px 0 14px; }
.dsh-ring__n { display: block; font-size: 30px; font-weight: 800; letter-spacing: -.02em; line-height: 1.1; }
.dsh-ringwrap small { font-size: 12px; color: var(--d-soft); }
.dsh-status > div { display: grid; grid-template-columns: 10px minmax(0, 1fr) auto 44px; align-items: center; gap: 10px; padding: 9px 0; border-top: 1px solid var(--d-line); }
.dsh-status > div:first-child { border-top: 0; }
.dsh-status i { width: 10px; height: 10px; border-radius: 3px; }
html[data-mode="dark"] .dsh-status i { border-radius: 50%; box-shadow: 0 0 8px currentColor; }
.dsh-status span { font-size: 13.5px; color: var(--d-muted); }
.dsh-status b { font-size: 14px; }
.dsh-status small { text-align: right; font-size: 12.5px; color: var(--d-soft); }

.dsh-bottom { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; }
.dsh-logo { flex-shrink: 0; width: 36px; height: 36px; border-radius: 11px; display: grid; place-items: center; font-size: 12px; font-weight: 800; color: var(--c); background: color-mix(in srgb, var(--c) 12%, transparent); }
.dsh-logo { overflow: hidden; }
.dsh-logo img { width: 100%; height: 100%; object-fit: contain; padding: 3px; background: #fff; }
html[data-mode="dark"] .dsh-logo { background: color-mix(in srgb, var(--c) 18%, transparent); }
.dsh-toprow { display: grid; grid-template-columns: 36px minmax(0, 1fr) minmax(80px, 150px) 72px 64px; align-items: center; gap: 12px; padding: 10px 0; border-top: 1px solid var(--d-line); }
.dsh-toprow:nth-child(2) { border-top: 0; }
.dsh-toprow__name { font-size: 13.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dsh-toprow__n { text-align: right; font-size: 13.5px; }
.dsh-toprow__m { text-align: right; font-size: 12.5px; color: var(--d-soft); }
.dsh-bar { height: 7px; border-radius: 999px; background: var(--d-track); overflow: hidden; }
.dsh-bar i { display: block; height: 100%; border-radius: 999px; background: linear-gradient(90deg, color-mix(in srgb, var(--c) 60%, transparent), var(--c)); }
html[data-mode="dark"] .dsh-bar i { box-shadow: 0 0 10px var(--c); }
.dsh-order { display: flex; align-items: center; gap: 12px; padding: 10px 0; border-top: 1px solid var(--d-line); color: inherit; text-decoration: none; }
.dsh-order:nth-child(2) { border-top: 0; }
.dsh-order__main { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.dsh-order__main b { font-size: 13.5px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.dsh-order__main small { font-size: 12px; color: var(--d-soft); }
.dsh-pill { display: inline-flex; align-items: center; gap: 6px; height: 24px; padding: 0 10px; border-radius: 999px; font-size: 12px; font-weight: 700; white-space: nowrap; color: var(--c); background: color-mix(in srgb, var(--c) 12%, transparent); }
.dsh-pill i { width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
.dsh-none { margin: 8px 0 0; font-size: 13px; color: var(--d-soft); }
.sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }

@media (max-width: 1280px) {
  .dsh-top { grid-template-columns: 1fr 1fr; }
  .dsh-hero { grid-column: 1 / -1; grid-row: auto; }
  .dsh-mid, .dsh-bottom { grid-template-columns: 1fr; }
}
</style>
