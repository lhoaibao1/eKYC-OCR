<script setup lang="ts">
defineProps<{ title: string; body: string }>()
</script>
<template>
  <section class="rounded-lg border border-dashed border-border bg-surface px-4 py-8 text-center">
    <h2 class="text-sm font-semibold">{{ title }}</h2>
    <p class="mx-auto mt-1 max-w-md text-sm leading-5 text-muted">{{ body }}</p>
  </section>
</template>
