<script setup lang="ts">
import { TabsTrigger as RekaTabsTrigger } from "reka-ui"

defineProps<{ value: string }>()
</script>
<template>
  <RekaTabsTrigger :value="value" class="shrink-0 rounded-sm px-2.5 py-1 text-sm text-muted data-[state=active]:bg-surface data-[state=active]:text-foreground data-[state=active]:shadow-xs">
    <slot />
  </RekaTabsTrigger>
</template>
