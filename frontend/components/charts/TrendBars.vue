<script setup lang="ts">
const props = defineProps<{ points: { label: string; value: number }[] }>()
const max = computed(() => Math.max(1, ...props.points.map((point) => point.value)))
const width = 640
const height = 180
const pad = 16
</script>
<template>
  <svg :viewBox="`0 0 ${width} ${height}`" class="h-44 w-full" role="img" aria-label="Biểu đồ theo ngày">
    <line :x1="pad" :x2="width - pad" :y1="height - 28" :y2="height - 28" class="stroke-border" />
    <g v-for="(point, index) in points" :key="point.label">
      <rect
        :x="pad + index * ((width - pad * 2) / Math.max(points.length, 1)) + 4"
        :y="height - 28 - (point.value / max) * (height - 48)"
        :width="Math.max(4, (width - pad * 2) / Math.max(points.length, 1) - 8)"
        :height="Math.max(point.value > 0 ? 2 : 0, (point.value / max) * (height - 48))"
        rx="2"
        class="fill-accent"
      />
      <text
        v-if="points.length <= 16"
        :x="pad + index * ((width - pad * 2) / Math.max(points.length, 1)) + ((width - pad * 2) / Math.max(points.length, 1)) / 2"
        :y="height - 10"
        text-anchor="middle"
        class="fill-muted text-[10px]"
      >
        {{ point.label.slice(5) }}
      </text>
    </g>
  </svg>
</template>
