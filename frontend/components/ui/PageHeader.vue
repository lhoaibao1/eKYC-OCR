<script setup lang="ts">
defineProps<{ eyebrow?: string; title: string; description?: string }>()
</script>
<template>
  <div class="min-w-0">
    <p v-if="eyebrow" class="text-[11px] font-semibold text-accent">{{ eyebrow }}</p>
    <h1 class="text-xl font-semibold tracking-tight text-foreground">{{ title }}</h1>
    <p v-if="description" class="mt-1 max-w-3xl text-[13px] leading-5 text-muted">{{ description }}</p>
  </div>
</template>
