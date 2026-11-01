<script setup lang="ts">
import { bucketLabel, chartShort, chartValue, niceTicks, type ChartFormat } from "~/lib/format/compact"
import { smoothPath, toPoints } from "~/lib/dashChart"

// The big line of the dashboard: the main series as a glowing gradient line over a soft area, an optional second
// series dotted on its own scale (right axis), a tooltip under the finger / pointer. The plot stretches to the
// card; axis labels are HTML so they keep their size.
type S = { label: string; values: number[]; format: ChartFormat }
const props = withDefaults(defineProps<{ buckets: string[]; hourly: boolean; main: S; second?: S | null; height?: number; axis?: boolean }>(), { height: 260, second: null, axis: true })
const W = 1000
const H = 300
const uid = `dl${Math.random().toString(36).slice(2, 8)}`
const ticks = computed(() => niceTicks(Math.max(...props.main.values, 0), 4))
const ticks2 = computed(() => (props.second ? niceTicks(Math.max(...props.second.values, 0), ticks.value.length - 1) : []))
const top1 = computed(() => ticks.value[ticks.value.length - 1] || 1)
const top2 = computed(() => ticks2.value[ticks2.value.length - 1] || 1)
const p1 = computed(() => toPoints(props.main.values, W, H, top1.value, 4, 0))
const p2 = computed(() => (props.second ? toPoints(props.second.values, W, H, top2.value, 4, 0) : []))
const d1 = computed(() => smoothPath(p1.value))
const d2 = computed(() => smoothPath(p2.value))
const yPct = (k: number, n: number) => (4 + (H - 4) * (1 - k / Math.max(n - 1, 1))) / H * 100
const every = computed(() => Math.max(1, Math.ceil(props.buckets.length / (props.axis ? 7 : 5))))
const xLabels = computed(() => props.buckets.map((b, i) => ({ i, left: props.buckets.length === 1 ? 50 : (i / (props.buckets.length - 1)) * 100, t: bucketLabel(b, props.hourly) })).filter((l) => l.i % every.value === 0 || l.i === props.buckets.length - 1).filter((l, k, all) => !(k === all.length - 2 && all[all.length - 1]!.i - l.i < every.value / 2)))
const hover = ref<number | null>(null)
const plot = ref<HTMLElement | null>(null)
function move(e: PointerEvent) {
  const el = plot.value
  const n = props.buckets.length
  if (!el || !n) return
  const r = el.getBoundingClientRect()
  hover.value = Math.min(n - 1, Math.max(0, Math.round(((e.clientX - r.left) / r.width) * (n - 1))))
}
const tip = computed(() => {
  const i = hover.value
  const p = i == null ? undefined : p1.value[i]
  if (!p) return null
  return { left: (p[0] / W) * 100, top: (p[1] / H) * 100, when: bucketLabel(props.buckets[i!]!, props.hourly, true) }
})
</script>
<template>
  <div class="dline" :class="{ 'dline--axis': axis, 'dline--two': axis && second }" :style="{ height: `${height}px` }" @pointermove="move" @pointerleave="hover = null">
    <div ref="plot" class="dline__plot">
      <template v-if="axis">
        <i v-for="(t, k) in ticks" :key="`g${k}`" class="dline__grid" :style="{ top: `${yPct(k, ticks.length)}%` }" />
        <span v-for="(t, k) in ticks" :key="`y${k}`" class="dline__y" :style="{ top: `${yPct(k, ticks.length)}%` }">{{ chartShort(t, main.format) }}</span>
        <span v-for="(t, k) in ticks2" :key="`r${k}`" class="dline__y dline__y--r" :style="{ top: `${yPct(k, ticks2.length)}%` }">{{ chartShort(t, second!.format) }}</span>
      </template>
      <svg :viewBox="`0 0 ${W} ${H}`" preserveAspectRatio="none" class="dline__svg" aria-hidden="true">
        <defs>
          <linearGradient :id="`${uid}l`" x1="0" x2="1"><stop offset="0" class="dline__c1" /><stop offset="1" stop-color="#FF5FA2" /></linearGradient>
          <linearGradient :id="`${uid}a`" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="dline__c1 dline__a0" /><stop offset="1" class="dline__c1" stop-opacity="0" /></linearGradient>
          <filter :id="`${uid}g`" x="-5%" y="-30%" width="110%" height="160%"><feGaussianBlur stdDeviation="5" result="b" /><feMerge><feMergeNode in="b" /><feMergeNode in="SourceGraphic" /></feMerge></filter>
        </defs>
        <path v-if="d1" :d="`${d1} L${W} ${H} L0 ${H}Z`" :fill="`url(#${uid}a)`" />
        <path v-if="second && d2" :d="d2" fill="none" class="dline__second" stroke-width="2.4" stroke-dasharray="1 7" stroke-linecap="round" vector-effect="non-scaling-stroke" />
        <path v-if="d1" :d="d1" fill="none" :stroke="`url(#${uid}l)`" stroke-width="3.2" stroke-linecap="round" :filter="`url(#${uid}g)`" vector-effect="non-scaling-stroke" />
      </svg>
      <span v-for="l in xLabels" :key="l.i" class="dline__x" :class="{ 'dline__x--first': l.left === 0, 'dline__x--last': l.left === 100 }" :style="{ left: `${l.left}%` }">{{ l.t }}</span>
      <template v-if="tip">
        <i class="dline__cursor" :style="{ left: `${tip.left}%` }" />
        <i class="dline__dot" :style="{ left: `${tip.left}%`, top: `${tip.top}%` }" />
        <div class="dline__tip" :class="{ 'dline__tip--left': tip.left > 60 }" :style="{ left: `${tip.left}%`, top: `${tip.top}%` }">
          <small>{{ tip.when }}</small>
          <div><b>{{ chartValue(main.values[hover!] ?? 0, main.format) }}</b> {{ main.label }}<template v-if="second"> · <b>{{ chartValue(second.values[hover!] ?? 0, second.format) }}</b> {{ second.label }}</template></div>
        </div>
      </template>
    </div>
  </div>
</template>
<style scoped>
.dline { position: relative; width: 100%; padding: 0 0 22px; touch-action: pan-y; user-select: none; }
.dline--axis { padding-left: 44px; }
.dline--two { padding-right: 44px; }
.dline__plot { position: relative; width: 100%; height: 100%; }
.dline__svg { position: absolute; inset: 0; width: 100%; height: 100%; overflow: visible; }
.dline__c1 { stop-color: var(--d-line1, #6d4bff); }
.dline__a0 { stop-opacity: var(--d-area, .28); }
.dline__grid { position: absolute; left: 0; right: 0; height: 0; border-top: 1px dashed var(--d-line, #ece9f6); }
.dline__second { stroke: var(--d-second, #0ea5e9); }
.dline__y { position: absolute; right: calc(100% + 10px); transform: translateY(-50%); font-size: 11px; color: var(--d-soft, #a6a2bc); white-space: nowrap; }
.dline__y--r { right: auto; left: calc(100% + 10px); }
.dline__x { position: absolute; top: calc(100% + 6px); transform: translateX(-50%); font-size: 11px; color: var(--d-soft, #a6a2bc); white-space: nowrap; }
.dline__x--first { transform: none; }
.dline__x--last { transform: translateX(-100%); }
.dline__cursor { position: absolute; top: 0; bottom: 0; width: 0; border-left: 1px dashed color-mix(in srgb, var(--d-line1, #6d4bff) 55%, transparent); pointer-events: none; }
.dline__dot { position: absolute; width: 12px; height: 12px; margin: -6px 0 0 -6px; border-radius: 50%; background: #fff; border: 3px solid var(--d-line1, #6d4bff); box-shadow: 0 0 0 6px color-mix(in srgb, var(--d-line1, #6d4bff) 22%, transparent); pointer-events: none; }
.dline__tip { position: absolute; transform: translate(14px, -115%); padding: 9px 12px; border-radius: 12px; background: var(--d-tip, #1a1530); border: 1px solid var(--d-tipbd, transparent); color: #fff; font-size: 12px; white-space: nowrap; box-shadow: 0 12px 30px rgba(15, 12, 40, .3); pointer-events: none; z-index: 2; }
.dline__tip--left { transform: translate(calc(-100% - 14px), -115%); }
.dline__tip small { display: block; opacity: .6; font-size: 11px; }
.dline__tip div { margin-top: 2px; }
</style>
