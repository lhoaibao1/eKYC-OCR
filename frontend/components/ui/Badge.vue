<script setup lang="ts">
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "~/utils/cn"

const badge = cva("inline-flex max-w-full items-center rounded-sm px-1.5 py-0.5 text-[11px] font-medium normal-case tracking-normal", {
  variants: {
    tone: {
      neutral: "bg-background text-muted",
      accent: "bg-accent-soft text-accent",
      success: "bg-success-soft text-success",
      warning: "bg-warning-soft text-warning",
      danger: "bg-danger-soft text-danger",
      info: "bg-info-soft text-info",
    },
  },
  defaultVariants: { tone: "neutral" },
})
type Props = VariantProps<typeof badge>
withDefaults(defineProps<{ tone?: Props["tone"] }>(), { tone: "neutral" })
</script>
<template>
  <span :class="cn(badge({ tone }))"><slot /></span>
</template>
