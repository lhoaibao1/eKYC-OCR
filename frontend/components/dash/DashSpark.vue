<script setup lang="ts">
import { smoothPath, squeeze, toPoints } from "~/lib/dashChart"

// Small trend line under a number; takes its colour from the text colour (currentColor).
const props = withDefaults(defineProps<{ values: number[]; width?: number; height?: number; strong?: boolean }>(), { width: 96, height: 40, strong: false })
const uid = `sp${Math.random().toString(36).slice(2, 8)}`
const line = computed(() => {
  const raw = squeeze(props.values, 10)
  const v = raw.length > 1 ? raw : [0, ...(raw.length ? raw : [0])]
  return smoothPath(toPoints(v, props.width, props.height, Math.max(...v), 4, 2))
})
</script>
<template>
  <svg :width="width" :height="height" :viewBox="`0 0 ${width} ${height}`" class="dspark" preserveAspectRatio="none" aria-hidden="true">
    <defs>
      <linearGradient :id="uid" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stop-color="currentColor" :stop-opacity="strong ? 0.35 : 0.22" /><stop offset="1" stop-color="currentColor" stop-opacity="0" /></linearGradient>
    </defs>
    <path :d="`${line} L${width} ${height} L0 ${height}Z`" :fill="`url(#${uid})`" />
    <path :d="line" fill="none" stroke="currentColor" :stroke-width="strong ? 3 : 2" stroke-linecap="round" vector-effect="non-scaling-stroke" />
  </svg>
</template>
<style scoped>
.dspark { display: block; flex-shrink: 0; }
</style>
