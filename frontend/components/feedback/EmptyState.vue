<script setup lang="ts">
defineProps<{ title: string; body: string }>()
</script>
<template>
  <section class="rounded-lg border border-dashed border-line bg-panel p-6">
    <h2 class="text-lg font-semibold">{{ title }}</h2>
    <p class="mt-2 max-w-xl text-sm leading-6 text-ink/80">{{ body }}</p>
  </section>
</template>
