<script setup lang="ts">
import { bucketLabel, chartShort, chartValue, niceTicks, type ChartFormat } from "~/lib/format/compact"

// One chart over time: lines (several series overlaid) or bars stacked per bucket. Dashed grid, y axis on the left,
// a crosshair and a tooltip on hover — the Cloudflare analytics look the owner asked for (2026-10-08).
export type ChartSeries = { key: string; label: string; values: number[]; total: number; color: string }
const props = withDefaults(defineProps<{ buckets: string[]; hourly: boolean; series: ChartSeries[]; kind?: "line" | "bars"; format?: ChartFormat; height?: number }>(), {
  kind: "line",
  format: "count",
  height: 280,
})

const wrap = ref<HTMLElement | null>(null)
const width = ref(640)
let ro: ResizeObserver | undefined
onMounted(() => {
  if (!wrap.value) return
  width.value = wrap.value.clientWidth || 640
  ro = new ResizeObserver(([e]) => { if (e) width.value = Math.max(240, Math.round(e.contentRect.width)) })
  ro.observe(wrap.value)
})
onBeforeUnmount(() => ro?.disconnect())

const left = 56
const right = 12
const top = 12
const bottom = 28
const n = computed(() => props.buckets.length)
const plotW = computed(() => Math.max(10, width.value - left - right))
const plotH = computed(() => props.height - top - bottom)
const max = computed(() => {
  if (props.kind === "bars") {
    let m = 0
    for (let i = 0; i < n.value; i++) m = Math.max(m, props.series.reduce((a, s) => a + (s.values[i] ?? 0), 0))
    return m
  }
  return Math.max(0, ...props.series.flatMap((s) => s.values))
})
const ticks = computed(() => niceTicks(max.value, 5))
const top_ = computed(() => ticks.value[ticks.value.length - 1] || 1)
const y = (v: number) => top + plotH.value - (v / top_.value) * plotH.value
const slot = computed(() => plotW.value / Math.max(1, n.value))
const x = (i: number) => (props.kind === "bars" ? left + slot.value * i + slot.value / 2 : left + (n.value <= 1 ? plotW.value / 2 : (plotW.value * i) / (n.value - 1)))

// About six labels along the bottom.
const xLabels = computed(() => {
  const want = Math.max(2, Math.min(n.value, Math.floor(plotW.value / 90)))
  const step = Math.max(1, Math.round(n.value / want))
  const out: { i: number; text: string }[] = []
  for (let i = 0; i < n.value; i += step) out.push({ i, text: bucketLabel(props.buckets[i]!, props.hourly) })
  return out
})

const paths = computed(() => props.series.map((s) => ({ ...s, d: s.values.map((v, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join("") })))
const bars = computed(() => {
  const w = Math.max(2, Math.min(42, slot.value * 0.62))
  const out: { key: string; x: number; y: number; h: number; w: number; color: string }[] = []
  for (let i = 0; i < n.value; i++) {
    let acc = 0
    for (const s of props.series) {
      const v = s.values[i] ?? 0
      if (v <= 0) continue
      const y0 = y(acc)
      acc += v
      const y1 = y(acc)
      out.push({ key: `${s.key}-${i}`, x: x(i) - w / 2, y: y1, h: Math.max(1, y0 - y1), w, color: s.color })
    }
  }
  return out
})

const hover = ref<number | null>(null)
function move(e: PointerEvent) {
  const box = (e.currentTarget as SVGElement).getBoundingClientRect()
  const px = e.clientX - box.left
  if (px < left - 6 || px > width.value - right + 6 || !n.value) return (hover.value = null)
  const i = props.kind === "bars" ? Math.floor((px - left) / slot.value) : Math.round(((px - left) / plotW.value) * (n.value - 1))
  hover.value = Math.min(n.value - 1, Math.max(0, i))
}
const tip = computed(() => {
  const i = hover.value
  if (i == null) return null
  const rows = props.series.map((s) => ({ label: s.label, color: s.color, value: s.values[i] ?? 0 }))
  const tx = x(i)
  return { i, x: tx, flip: tx > width.value * 0.62, title: bucketLabel(props.buckets[i]!, props.hourly, true), rows: props.kind === "bars" ? rows.filter((r) => r.value) : rows }
})
</script>
<template>
  <div ref="wrap" class="tc">
    <svg :width="width" :height="height" class="tc__svg" role="img" @pointermove="move" @pointerleave="hover = null">
      <g v-for="t in ticks" :key="t">
        <line :x1="left" :x2="width - right" :y1="y(t)" :y2="y(t)" class="tc__grid" />
        <text :x="left - 10" :y="y(t) + 4" text-anchor="end" class="tc__axis">{{ chartShort(t, format) }}</text>
        <line :x1="left - 6" :x2="left - 2" :y1="y(t)" :y2="y(t)" class="tc__tick" />
      </g>
      <g v-for="l in xLabels" :key="l.i">
        <line :x1="x(l.i)" :x2="x(l.i)" :y1="top + plotH" :y2="top + plotH + 4" class="tc__tick" />
        <text :x="x(l.i)" :y="height - 8" text-anchor="middle" class="tc__axis">{{ l.text }}</text>
      </g>
      <template v-if="kind === 'line'">
        <path v-for="p in paths" :key="p.key" :d="p.d" fill="none" :stroke="p.color" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />
      </template>
      <template v-else>
        <rect v-for="b in bars" :key="b.key" :x="b.x" :y="b.y" :width="b.w" :height="b.h" :fill="b.color" />
      </template>
      <g v-if="tip">
        <line :x1="tip.x" :x2="tip.x" :y1="top" :y2="top + plotH" class="tc__cross" />
        <template v-if="kind === 'line'">
          <circle v-for="s in series" :key="s.key" :cx="tip.x" :cy="y(s.values[tip.i] ?? 0)" r="4" fill="var(--hub-card, #fff)" :stroke="s.color" stroke-width="2" />
        </template>
      </g>
    </svg>
    <div v-if="tip" class="tc__tip" :style="{ left: `${tip.x}px`, transform: tip.flip ? 'translateX(calc(-100% - 14px))' : 'translateX(14px)' }">
      <b>{{ tip.title }}</b>
      <div v-for="r in tip.rows" :key="r.label" class="tc__row"><i :style="{ background: r.color }" /><span>{{ r.label }}</span><em>{{ chartValue(r.value, format) }}</em></div>
      <div v-if="!tip.rows.length" class="tc__row"><span>Không có</span></div>
    </div>
  </div>
</template>
<style scoped>
.tc { position: relative; width: 100%; min-width: 0; }
.tc__svg { display: block; overflow: visible; touch-action: pan-y; }
.tc__grid { stroke: var(--hub-line, #e5e7eb); stroke-dasharray: 4 4; }
.tc__tick { stroke: var(--hub-muted, #6b7280); }
.tc__axis { fill: var(--hub-muted, #6b7280); font-size: 12px; }
.tc__cross { stroke: var(--hub-muted, #9ca3af); stroke-width: 1; opacity: .6; }
.tc__tip { position: absolute; top: 14px; z-index: 2; min-width: 190px; padding: 10px 12px; border-radius: 10px; border: 1px solid var(--hub-line, #e5e7eb); background: var(--hub-card, #fff); box-shadow: 0 8px 24px rgba(15, 23, 42, .12); font-size: .84rem; pointer-events: none; color: var(--hub-text, #111827); }
.tc__tip b { display: block; margin-bottom: 6px; font-weight: 600; }
.tc__row { display: grid; grid-template-columns: 10px minmax(0, 1fr) auto; gap: 8px; align-items: center; padding: 2px 0; }
.tc__row i { width: 10px; height: 10px; border-radius: 50%; }
.tc__row span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tc__row em { font-style: normal; font-weight: 600; font-variant-numeric: tabular-nums; }
</style>
