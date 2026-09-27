<script setup lang="ts">
import { X } from "lucide-vue-next"
import { DialogClose, DialogContent, DialogDescription, DialogOverlay, DialogPortal, DialogTitle } from "reka-ui"

defineProps<{ panelClass?: string }>()
</script>
<template>
  <DialogPortal>
    <DialogOverlay class="fixed inset-0 z-50 bg-[#07110f]/50" />
    <DialogContent
      class="fixed inset-y-0 left-0 z-50 flex w-64 max-w-[86vw] flex-col border-r shadow-md outline-none"
      :class="panelClass || 'border-border bg-surface'"
    >
      <DialogTitle class="sr-only">Navigation</DialogTitle>
      <DialogDescription class="sr-only">Application sections</DialogDescription>
      <div class="flex h-11 shrink-0 items-center justify-end px-2">
        <DialogClose class="grid size-8 place-items-center rounded-md text-white/70 hover:bg-white/10" aria-label="Đóng menu">
          <X :size="16" />
        </DialogClose>
      </div>
      <div class="min-h-0 flex-1 overflow-hidden">
        <slot />
      </div>
    </DialogContent>
  </DialogPortal>
</template>
