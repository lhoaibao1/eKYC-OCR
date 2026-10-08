<script setup lang="ts">
defineProps<{ title: string; body: string }>()
</script>
<template>
  <div class="hub-state hub-state--error" role="alert">
    <Mascot mood="error" :size="150" />
    <h2 class="hub-state__title">{{ title }}</h2>
    <p class="hub-state__text">{{ body }}</p>
  </div>
</template>
