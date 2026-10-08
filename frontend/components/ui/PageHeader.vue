<script setup lang="ts">
defineProps<{ eyebrow?: string; title: string; description?: string }>()
</script>
<template>
  <div class="min-w-0">
    <p v-if="eyebrow" class="nova-sidebar__group-label">{{ eyebrow }}</p>
    <h1 class="nova-pagehead__title">{{ title }}</h1>
    <p v-if="description" class="nova-pagehead__desc">{{ description }}</p>
  </div>
</template>
