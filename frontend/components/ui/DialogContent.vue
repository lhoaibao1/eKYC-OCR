<script setup lang="ts">
import { X } from "lucide-vue-next"
import { DialogClose, DialogContent as RekaDialogContent, DialogOverlay, DialogPortal, DialogTitle } from "reka-ui"
import { cn } from "~/utils/cn"

withDefaults(defineProps<{ title: string; description?: string; size?: "md" | "lg" }>(), { size: "md" })
</script>
<template>
  <DialogPortal>
    <DialogOverlay class="fixed inset-0 z-50 bg-foreground/40" />
    <RekaDialogContent :class="cn('fixed top-1/2 left-1/2 z-50 grid max-h-[min(85dvh,44rem)] w-[min(calc(100%-2rem),32rem)] -translate-x-1/2 -translate-y-1/2 gap-4 overflow-y-auto rounded-lg border border-border bg-surface p-5 shadow-md', size === 'lg' && 'w-[min(calc(100%-2rem),42rem)]')">
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <DialogTitle class="text-base font-semibold tracking-tight">{{ title }}</DialogTitle>
          <p v-if="description" class="mt-1 text-sm text-muted">{{ description }}</p>
        </div>
        <DialogClose class="grid size-8 shrink-0 place-items-center rounded-md text-muted hover:bg-background" aria-label="Đóng">
          <X :size="16" />
        </DialogClose>
      </div>
      <slot />
    </RekaDialogContent>
  </DialogPortal>
</template>
