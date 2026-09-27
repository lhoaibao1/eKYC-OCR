<script setup lang="ts">
import { cva, type VariantProps } from "class-variance-authority"
import { Slot } from "reka-ui"
import { cn } from "~/utils/cn"

const button = cva(
  "inline-flex shrink-0 items-center justify-center gap-2 rounded-md font-medium transition-colors disabled:pointer-events-none disabled:opacity-50",
  {
    variants: {
      variant: {
        default: "bg-accent text-accent-foreground hover:bg-accent/90",
        secondary: "bg-accent-soft text-accent hover:bg-accent-soft/80",
        outline: "border border-border bg-surface text-foreground hover:bg-background",
        ghost: "text-foreground hover:bg-background",
        destructive: "bg-danger text-white hover:bg-danger/90",
      },
      size: {
        default: "h-9 px-3 text-sm",
        sm: "h-8 px-2.5 text-xs",
        icon: "size-9",
      },
    },
    defaultVariants: { variant: "default", size: "default" },
  },
)

type Props = VariantProps<typeof button>
const props = withDefaults(
  defineProps<{ variant?: Props["variant"]; size?: Props["size"]; type?: "button" | "submit"; asChild?: boolean }>(),
  { variant: "default", size: "default", type: "button", asChild: false },
)
</script>
<template>
  <Slot v-if="asChild" :class="cn(button({ variant, size }))"><slot /></Slot>
  <button v-else :type="type" :class="cn(button({ variant: props.variant, size: props.size }))"><slot /></button>
</template>
