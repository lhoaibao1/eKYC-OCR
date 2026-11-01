<script setup lang="ts">
// Zalo's mark: the blue rounded tile with the word "Zalo" (drawn here, no brand file shipped).
withDefaults(defineProps<{ size?: number }>(), { size: 22 })
</script>
<template>
  <svg :width="size" :height="size" viewBox="0 0 48 48" aria-hidden="true">
    <rect width="48" height="48" rx="12" fill="#0068FF" />
    <text x="24" y="30.5" text-anchor="middle" font-family="Arial, Helvetica, sans-serif" font-size="15" font-weight="800" fill="#fff">Zalo</text>
  </svg>
</template>
