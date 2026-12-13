<script setup lang="ts">
import { X } from "lucide-vue-next"
import { DialogClose, DialogContent as RekaDialogContent, DialogOverlay, DialogPortal, DialogTitle } from "reka-ui"
import { cn } from "~/utils/cn"

withDefaults(defineProps<{ title: string; description?: string; size?: "md" | "lg" }>(), { size: "md" })
</script>
<template>
  <DialogPortal>
    <DialogOverlay class="nova-modal__backdrop" />
    <RekaDialogContent :class="cn('nova-modal__panel', size === 'lg' && 'nova-modal__panel--lg')">
      <div class="nova-modal__header">
        <div class="nova-modal__header-copy">
          <DialogTitle class="nova-modal__title">{{ title }}</DialogTitle>
          <p v-if="description" class="nova-modal__desc sr-only">{{ description }}</p> <!-- owner, 2026-12-13: no visible descriptions; kept for screen readers -->
        </div>
        <DialogClose class="nova-modal__close" aria-label="Đóng">
          <X :size="16" />
        </DialogClose>
      </div>
      <div class="nova-modal__body">
        <slot />
      </div>
    </RekaDialogContent>
  </DialogPortal>
</template>
