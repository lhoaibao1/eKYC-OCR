<script setup lang="ts">
defineProps<{ title: string; body: string }>()
</script>
<template>
  <div class="hub-state">
    <Mascot mood="busy" :size="150" />
    <h2 class="hub-state__title">{{ title }}</h2>
    <p class="hub-state__text">{{ body }}</p>
  </div>
</template>
