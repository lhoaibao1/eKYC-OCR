<script setup lang="ts">
const props = defineProps<{ points: { label: string; value: number }[] }>()
const max = computed(() => Math.max(1, ...props.points.map((point) => point.value)))
</script>
<template>
  <div class="grid gap-2" role="img" aria-label="Chuyển đổi theo trạng thái">
    <div v-for="point in points" :key="point.label" class="grid grid-cols-[8.5rem_1fr_auto] items-center gap-2 text-sm">
      <span class="truncate text-muted">{{ point.label }}</span>
      <span class="h-2 overflow-hidden rounded-full bg-background">
        <span class="block h-full rounded-full bg-accent" :style="{ width: `${(point.value / max) * 100}%` }" />
      </span>
      <span class="tabular-nums">{{ point.value }}</span>
    </div>
    <p v-if="points.length === 0" class="text-sm text-muted">Không có chuyển đổi trong khoảng này.</p>
  </div>
</template>
