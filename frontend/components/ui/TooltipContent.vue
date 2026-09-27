<script setup lang="ts">
import { TooltipContent as RekaTooltipContent, TooltipPortal } from "reka-ui"
</script>
<template>
  <TooltipPortal>
    <RekaTooltipContent class="z-50 rounded-md bg-foreground px-2 py-1 text-xs text-surface shadow-md" :side-offset="6">
      <slot />
    </RekaTooltipContent>
  </TooltipPortal>
</template>
