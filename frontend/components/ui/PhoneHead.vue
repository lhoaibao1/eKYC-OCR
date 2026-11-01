<script setup lang="ts">
// The phone header for pages that keep their own computer header (settings and the like): on a phone it is the
// gradient header with a back button, and the page's own title block is hidden (assets/mobile-app.css). Nothing
// on a computer.
withDefaults(defineProps<{ title: string; sub?: string; fallback?: string }>(), { fallback: "/setting" })
const phone = usePhone()
</script>
<template>
  <MxHero v-if="phone" :title="title" :sub="sub" short :fallback="fallback" class="ph-hero" />
</template>
