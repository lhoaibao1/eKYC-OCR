<script setup lang="ts">
// The small area line under a KPI number.
const props = withDefaults(defineProps<{ values: number[]; color?: string }>(), { color: "#2f6fed" })
const w = 300
const h = 64
const d = computed(() => {
  const v = props.values.length ? props.values : [0]
  const max = Math.max(...v) || 1
  const pts = v.map((val, i) => [v.length === 1 ? w / 2 : (w * i) / (v.length - 1), h - 4 - (val / max) * (h - 10)] as const)
  const line = pts.map(([x, y], i) => `${i ? "L" : "M"}${x.toFixed(1)},${y.toFixed(1)}`).join("")
  return { line, area: `${line}L${w},${h}L0,${h}Z` }
})
</script>
<template>
  <svg :viewBox="`0 0 ${w} ${h}`" preserveAspectRatio="none" class="spark" aria-hidden="true">
    <path :d="d.area" :fill="color" fill-opacity=".12" />
    <path :d="d.line" fill="none" :stroke="color" stroke-width="1.6" vector-effect="non-scaling-stroke" />
  </svg>
</template>
<style scoped>
.spark { display: block; width: 100%; height: 64px; }
</style>
