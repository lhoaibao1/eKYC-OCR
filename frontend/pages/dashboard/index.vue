<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { format, subDays } from "date-fns"
import { ArrowDownRight, ArrowUpRight } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { statusLabel } from "~/lib/affiliate/present"
import { chartColors, chartShort, chartValue, statusColors, type ChartFormat } from "~/lib/format/compact"
import type { ChartSeries } from "~/components/charts/TimeChart.vue"

// Tổng quan (owner, 2026-10-08: "làm lại dashboard kiểu này" — Cloudflare analytics): KPI cards with a sparkline and
// the change against the period before; clicks and commission over time, groupable; orders stacked by status and
// by project. Numbers come from GET /dashboard/overview and /dashboard/series, within the viewer's data scope.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type Totals = { clicks: number; orders: number; approved: number; commission: number; sale: number; approval_rate: number | null }
type Series = { key: string; label: string; values: number[]; total: number }
type Overview = { buckets: string[]; hourly: boolean; totals: Totals; previous: Totals; spark: Record<string, number[]>; by_status: Series[]; by_project: Series[] }

// Range: presets or a custom pair of days; remembered on this device.
const presets = [["24h", "24 giờ"], ["7d", "7 ngày"], ["30d", "30 ngày"], ["90d", "90 ngày"]] as const
const range = ref<string>("7d")
const from = ref(format(subDays(new Date(), 6), "yyyy-MM-dd"))
const to = ref(format(new Date(), "yyyy-MM-dd"))
onMounted(() => {
  try {
    const saved = JSON.parse(localStorage.getItem("hub_dash_range") || "null")
    if (saved?.range) range.value = saved.range
    if (saved?.from && saved?.to) {
      from.value = saved.from
      to.value = saved.to
    }
  } catch {}
})
watch([range, from, to], () => {
  try { localStorage.setItem("hub_dash_range", JSON.stringify({ range: range.value, from: from.value, to: to.value })) } catch {}
})
const rangeQuery = computed(() => (range.value === "custom" ? `from=${from.value}&to=${to.value}` : `range=${range.value}`))
function pickDays(which: "from" | "to", v: string) {
  if (which === "from") from.value = v
  else to.value = v
  range.value = "custom"
}

const overview = useQuery({
  queryKey: computed(() => ["/api/v1/dashboard/overview", rangeQuery.value]),
  queryFn: () => api<{ data: Overview }>(`/api/v1/dashboard/overview?${rangeQuery.value}`),
  placeholderData: (prev) => prev,
})
const ov = computed(() => overview.data.value?.data)

// KPI cards.
type Kpi = { key: keyof Totals; spark: string; label: string; format: ChartFormat }
const kpis: Kpi[] = [
  { key: "clicks", spark: "clicks", label: "Lượt click", format: "count" },
  { key: "orders", spark: "orders", label: "Đơn hàng", format: "count" },
  { key: "approved", spark: "approved", label: "Đơn đã duyệt", format: "count" },
  { key: "commission", spark: "commission", label: "Hoa hồng", format: "money" },
  { key: "approval_rate", spark: "approval_rate", label: "Tỷ lệ duyệt", format: "percent" },
]
function delta(k: Kpi) {
  const now = ov.value?.totals[k.key]
  const before = ov.value?.previous[k.key]
  if (now == null || before == null) return null
  if (k.format === "percent") return { pct: (now as number) - (before as number), points: true }
  if (!before) return now ? null : { pct: 0, points: false }
  return { pct: (((now as number) - (before as number)) / (before as number)) * 100, points: false }
}
const kpiValue = (k: Kpi) => {
  const v = ov.value?.totals[k.key]
  if (v == null) return "—"
  return k.format === "money" ? chartShort(v as number, "money") : k.format === "percent" ? chartValue(v as number, "percent") : chartShort(v as number, "count")
}
const pctText = (d: { pct: number; points: boolean }) => `${new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 1 }).format(Math.abs(d.pct))}${d.points ? " điểm" : "%"}`

// Lines over time, each with its own "Nhóm theo".
const groupOptions = [
  { value: "none", label: "Không" },
  { value: "campaign", label: "Chiến dịch" },
  { value: "project", label: "Dự án" },
  { value: "member", label: "Thành viên" },
]
const clickGroup = ref("none")
const moneyGroup = ref("none")
const moneyMetric = ref<"commission" | "sale" | "approved">("commission")
const metricOptions = [
  { value: "commission", label: "Hoa hồng" },
  { value: "sale", label: "Giá trị đơn duyệt" },
  { value: "approved", label: "Số đơn duyệt" },
]
function seriesQuery(metric: Ref<string> | string, group: Ref<string>) {
  return useQuery({
    queryKey: computed(() => ["/api/v1/dashboard/series", rangeQuery.value, unref(metric), group.value]),
    queryFn: () => api<{ data: { buckets: string[]; hourly: boolean; series: Series[] } }>(`/api/v1/dashboard/series?${rangeQuery.value}&metric=${unref(metric)}&group=${group.value}`),
    placeholderData: (prev) => prev,
  })
}
const clickSeries = seriesQuery("clicks", clickGroup)
const moneySeries = seriesQuery(moneyMetric, moneyGroup)
const colored = (list: Series[] | undefined, single: string, palette?: Record<string, string>): ChartSeries[] =>
  (list ?? []).map((s, i) => ({ ...s, label: s.label || single, color: palette?.[s.key] ?? (s.key === "other" ? "#8a94a6" : chartColors[i % chartColors.length]!) }))
const statusSeries = computed(() => colored(ov.value?.by_status.map((s) => ({ ...s, label: statusLabel(s.key) })), "", statusColors))
const projectSeries = computed(() => colored(ov.value?.by_project, ""))
const moneyFormat = computed<ChartFormat>(() => (moneyMetric.value === "approved" ? "count" : "money"))
const moneyTitle = computed(() => metricOptions.find((m) => m.value === moneyMetric.value)?.label ?? "")
</script>
<template>
  <div class="dash">
    <header class="dash__head">
      <div>
        <h1>Tổng quan</h1>
        <p>Click, đơn hàng và hoa hồng trong phạm vi bạn được xem, tính theo ngày đơn về. So sánh với khoảng thời gian liền trước.</p>
      </div>
      <div class="dash__range">
        <nav class="dash__pills" role="tablist">
          <button v-for="p in presets" :key="p[0]" type="button" role="tab" :aria-selected="range === p[0]" @click="range = p[0]">{{ p[1] }}</button>
          <button type="button" role="tab" :aria-selected="range === 'custom'" @click="range = 'custom'">Tùy chọn</button>
        </nav>
        <div v-if="range === 'custom'" class="dash__custom"><DateRangePicker :from="from" :to="to" @update:from="pickDays('from', $event)" @update:to="pickDays('to', $event)" /></div>
      </div>
    </header>

    <section class="dash__kpis">
      <article v-for="k in kpis" :key="k.key" class="dash__kpi">
        <span class="dash__kpi-label">{{ k.label }}</span>
        <div class="dash__kpi-value">
          <b>{{ kpiValue(k) }}</b>
          <small v-if="delta(k)" :class="delta(k)!.pct > 0 ? 'up' : delta(k)!.pct < 0 ? 'down' : 'flat'">
            <ArrowUpRight v-if="delta(k)!.pct > 0" :size="14" /><ArrowDownRight v-else-if="delta(k)!.pct < 0" :size="14" />{{ pctText(delta(k)!) }}
          </small>
        </div>
        <Sparkline :values="ov?.spark[k.spark] ?? []" />
      </article>
    </section>

    <section class="dash__row">
      <article class="dash__panel">
        <header class="dash__panel-head">
          <h2>Lượt click theo thời gian</h2>
          <label class="dash__group">Nhóm theo <Select v-model="clickGroup" :options="groupOptions" :searchable="false" /></label>
        </header>
        <div class="dash__panel-body">
          <ul class="dash__legend">
            <li v-for="s in colored(clickSeries.data.value?.data.series, 'Lượt click')" :key="s.key"><i :style="{ background: s.color }" />{{ s.label }} <b>{{ chartShort(s.total, "count") }}</b></li>
          </ul>
          <TimeChart v-if="clickSeries.data.value" :buckets="clickSeries.data.value.data.buckets" :hourly="clickSeries.data.value.data.hourly" :series="colored(clickSeries.data.value.data.series, 'Lượt click')" />
        </div>
      </article>
      <article class="dash__panel">
        <header class="dash__panel-head">
          <h2><Select v-model="moneyMetric" :options="metricOptions" :searchable="false" class="dash__metric" /> theo thời gian</h2>
          <label class="dash__group">Nhóm theo <Select v-model="moneyGroup" :options="groupOptions" :searchable="false" /></label>
        </header>
        <div class="dash__panel-body">
          <ul class="dash__legend">
            <li v-for="s in colored(moneySeries.data.value?.data.series, moneyTitle)" :key="s.key"><i :style="{ background: s.color }" />{{ s.label }} <b>{{ chartShort(s.total, moneyFormat) }}</b></li>
          </ul>
          <TimeChart v-if="moneySeries.data.value" :buckets="moneySeries.data.value.data.buckets" :hourly="moneySeries.data.value.data.hourly" :series="colored(moneySeries.data.value.data.series, moneyTitle)" :format="moneyFormat" />
          <p class="dash__note">Đơn đã duyệt, tính theo ngày đơn về. Hoa hồng chỉ tính đơn đã gán thành viên.</p>
        </div>
      </article>
    </section>

    <section class="dash__row">
      <article class="dash__panel">
        <header class="dash__panel-head"><h2>Đơn hàng theo trạng thái</h2></header>
        <div class="dash__panel-body">
          <ul class="dash__legend">
            <li v-for="s in statusSeries" :key="s.key"><i :style="{ background: s.color }" />{{ s.label }} <b>{{ chartShort(s.total, "count") }}</b></li>
          </ul>
          <TimeChart v-if="ov" kind="bars" :buckets="ov.buckets" :hourly="ov.hourly" :series="statusSeries" />
          <p class="dash__note">Tính theo ngày đơn về.</p>
        </div>
      </article>
      <article class="dash__panel">
        <header class="dash__panel-head"><h2>Đơn hàng theo dự án</h2></header>
        <div class="dash__panel-body">
          <ul class="dash__legend">
            <li v-for="s in projectSeries" :key="s.key"><i :style="{ background: s.color }" />{{ s.label }} <b>{{ chartShort(s.total, "count") }}</b></li>
          </ul>
          <TimeChart v-if="ov" kind="bars" :buckets="ov.buckets" :hourly="ov.hourly" :series="projectSeries" />
        </div>
      </article>
    </section>
  </div>
</template>
<style scoped>
.dash { display: grid; gap: 16px; min-width: 0; }
.dash__head { display: flex; flex-wrap: wrap; gap: 12px 24px; align-items: flex-end; justify-content: space-between; }
.dash__head h1 { margin: 0; font-size: 1.6rem; color: var(--hub-text, #111827); }
.dash__head p { margin: 4px 0 0; font-size: .9rem; color: var(--hub-muted, #6b7280); }
.dash__head > * { min-width: 0; }
.dash__range { display: grid; gap: 8px; justify-items: end; min-width: 0; max-width: 100%; }
.dash__pills { display: flex; flex-wrap: wrap; gap: 2px; padding: 3px; border-radius: 999px; border: 1px solid var(--hub-line, #e5e7eb); background: var(--hub-card, #fff); }
.dash__pills button { padding: 6px 14px; border: 0; border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .86rem; cursor: pointer; }
.dash__pills button[aria-selected="true"] { background: var(--hub-accent, #6d4aff); color: #fff !important; font-weight: 600; }
.dash__custom { min-width: 280px; }
.dash__kpis { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 16px; }
.dash__kpi { display: grid; gap: 6px; padding: 16px 0 0; border-radius: 12px; border: 1px solid var(--hub-line, #e5e7eb); background: var(--hub-card, #fff); overflow: hidden; min-width: 0; }
.dash__kpi-label { padding: 0 18px; font-size: .9rem; color: var(--hub-text, #374151); }
.dash__kpi-value { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; padding: 0 18px; }
.dash__kpi-value b { font-size: 1.75rem; font-weight: 600; color: var(--hub-text, #111827); font-variant-numeric: tabular-nums; }
.dash__kpi-value small { display: inline-flex; align-items: center; gap: 2px; font-size: .84rem; font-weight: 600; }
.dash__kpi-value .up { color: #15803d; }
.dash__kpi-value .down { color: #dc2626; }
.dash__kpi-value .flat { color: var(--hub-muted, #6b7280); }
.dash__row { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 16px; }
.dash__panel { border-radius: 12px; border: 1px solid var(--hub-line, #e5e7eb); background: color-mix(in srgb, var(--hub-text, #111827) 3%, var(--hub-card, #fff)); min-width: 0; overflow: hidden; }
.dash__panel-head { display: flex; flex-wrap: wrap; gap: 8px 16px; align-items: center; justify-content: space-between; padding: 12px 18px; }
.dash__panel-head h2 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: 1rem; font-weight: 500; color: var(--hub-text, #111827); white-space: nowrap; }
.dash__group { display: inline-flex; align-items: center; gap: 8px; font-size: .9rem; color: var(--hub-text, #374151); white-space: nowrap; }
.dash__group :deep(.hub-field) { width: 160px !important; min-width: 0; }
.dash__metric { width: 190px !important; flex: 0 0 auto; }
.dash__panel { display: flex; flex-direction: column; }
.dash__panel-head { min-height: 64px; }
.dash__panel-body { flex: 1; }
.dash__panel-body { padding: 14px 18px 12px; border-top: 1px solid var(--hub-line, #e5e7eb); background: var(--hub-card, #fff); min-height: 340px; }
.dash__legend { display: flex; flex-wrap: wrap; gap: 6px 18px; margin: 0 0 8px; padding: 0; list-style: none; font-size: .88rem; color: var(--hub-text, #374151); }
.dash__legend li { display: inline-flex; align-items: center; gap: 6px; }
.dash__legend i { width: 10px; height: 10px; border-radius: 50%; }
.dash__legend b { font-weight: 500; color: var(--hub-text, #111827); font-variant-numeric: tabular-nums; }
.dash__note { margin: 4px 0 0; font-size: .76rem; color: var(--hub-muted, #6b7280); }
@media (max-width: 1200px) { .dash__kpis { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
@media (max-width: 900px) { .dash__row { grid-template-columns: 1fr; } .dash__range { justify-items: start; } }
@media (max-width: 560px) {
  .dash__range { width: 100%; }
  .dash__pills { flex-wrap: nowrap; overflow-x: auto; max-width: 100%; scrollbar-width: none; }
  .dash__pills button { flex: 0 0 auto; padding: 6px 11px; }
  .dash__custom { min-width: 0; width: 100%; }
  .dash__kpis { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
  .dash__kpi:last-child { grid-column: 1 / -1; }
  .dash__kpi :deep(.spark) { height: 44px; }
  .dash__kpi-value b { font-size: 1.35rem; }
  .dash__panel-head, .dash__panel-body { padding-left: 12px; padding-right: 12px; }
}
</style>
