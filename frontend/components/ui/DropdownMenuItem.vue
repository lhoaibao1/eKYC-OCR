<script setup lang="ts">
import { DropdownMenuItem as RekaDropdownMenuItem } from "reka-ui"

defineProps<{ disabled?: boolean }>()
</script>
<template>
  <RekaDropdownMenuItem
    :disabled="disabled"
    class="flex cursor-pointer items-center gap-2 rounded-sm px-2 py-1.5 text-sm outline-none data-[disabled]:pointer-events-none data-[disabled]:opacity-50 data-[highlighted]:bg-background"
  >
    <slot />
  </RekaDropdownMenuItem>
</template>
