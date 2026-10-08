<script setup lang="ts">
defineProps<{ label: string; value: string; hint?: string }>()
</script>
<template>
  <article class="nova-kpi">
    <div class="nova-kpi__top">
      <span class="nova-kpi__label">{{ label }}</span>
    </div>
    <div class="nova-kpi__value">{{ value }}</div>
    <div v-if="hint" class="nova-kpi__foot">
      <span class="nova-usage__meta">{{ hint }}</span>
    </div>
  </article>
</template>
