<script setup lang="ts">
import { TooltipProvider as RekaTooltipProvider } from "reka-ui"

withDefaults(defineProps<{ delayDuration?: number }>(), { delayDuration: 300 })
</script>
<template>
  <RekaTooltipProvider :delay-duration="delayDuration"><slot /></RekaTooltipProvider>
</template>
