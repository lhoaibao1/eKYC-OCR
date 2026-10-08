<script setup lang="ts">
import { DropdownMenuContent as RekaDropdownMenuContent, DropdownMenuPortal } from "reka-ui"
</script>
<template>
  <DropdownMenuPortal>
    <RekaDropdownMenuContent class="hub-pop z-50 min-w-48 rounded-md border border-border bg-surface p-1 shadow-md" align="end" :side-offset="6">
      <slot />
    </RekaDropdownMenuContent>
  </DropdownMenuPortal>
</template>
