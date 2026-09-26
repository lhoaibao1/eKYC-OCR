<script setup lang="ts">
defineProps<{ label: string; error?: string }>()
</script>
<template>
  <label class="grid gap-1 text-sm">
    <span class="font-semibold">{{ label }}</span>
    <slot />
    <span v-if="error" class="text-warn">{{ error }}</span>
  </label>
</template>
