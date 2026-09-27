<script setup lang="ts">
defineProps<{ label: string; error?: string }>()
</script>
<template>
  <div class="grid gap-1.5 text-sm">
    <span class="font-medium text-foreground">{{ label }}</span>
    <slot />
    <span v-if="error" class="text-xs text-danger">{{ error }}</span>
  </div>
</template>

