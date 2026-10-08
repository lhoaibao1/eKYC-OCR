<script setup lang="ts">
import { MorphIcon as MorphSvg, type IconInput, type SpringPreset } from "morphicons/vue"

withDefaults(defineProps<{
  icon: IconInput
  size?: number | string
  strokeWidth?: number | string
  spring?: SpringPreset
}>(), { size: 18, strokeWidth: 2, spring: "snappy" })
</script>

<template>
  <MorphSvg :icon="icon" :size="size" :stroke-width="strokeWidth" :spring="spring" reduced-motion="user" class="hub-morph-icon" />
</template>

<style scoped>
.hub-morph-icon {
  flex-shrink: 0;
  vertical-align: middle;
  /* The path owns its rotation; older chevron/sidebar CSS must not rotate it again. */
  transform: none !important;
}
</style>
