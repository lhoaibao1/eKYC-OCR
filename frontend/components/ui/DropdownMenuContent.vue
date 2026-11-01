<script setup lang="ts">
import { DropdownMenuContent as RekaDropdownMenuContent, DropdownMenuPortal } from "reka-ui"
// A class given here reaches the menu box itself (the portal has no element of its own), so a menu can size itself.
defineOptions({ inheritAttrs: false })
</script>
<template>
  <DropdownMenuPortal>
    <RekaDropdownMenuContent v-bind="$attrs" class="hub-pop z-50 min-w-48 rounded-md border border-border bg-surface p-1 shadow-md" align="end" :side-offset="6">
      <slot />
    </RekaDropdownMenuContent>
  </DropdownMenuPortal>
</template>
