<script setup lang="ts">
defineProps<{ label: string; value: string; hint?: string }>()
</script>
<template>
  <Card class="px-3 py-2.5">
    <p class="text-[11px] font-medium text-muted">{{ label }}</p>
    <p class="mt-0.5 text-[1.35rem] leading-tight font-semibold tracking-tight tabular-nums">{{ value }}</p>
    <p v-if="hint" class="mt-0.5 text-[11px] leading-4 text-muted">{{ hint }}</p>
  </Card>
</template>
