<script setup lang="ts">
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "~/utils/cn"

const alert = cva("rounded-lg border px-3 py-2 text-sm", {
  variants: {
    tone: {
      info: "border-info/20 bg-info-soft text-foreground",
      success: "border-success/20 bg-success-soft text-foreground",
      warning: "border-warning/20 bg-warning-soft text-foreground",
      danger: "border-danger/20 bg-danger-soft text-foreground",
    },
  },
  defaultVariants: { tone: "info" },
})
type Props = VariantProps<typeof alert>
withDefaults(defineProps<{ tone?: Props["tone"]; title: string }>(), { tone: "info" })
</script>
<template>
  <div :class="cn(alert({ tone }))" role="status">
    <p class="font-medium">{{ title }}</p>
    <p v-if="$slots.default" class="mt-0.5 text-sm text-muted"><slot /></p>
  </div>
</template>
