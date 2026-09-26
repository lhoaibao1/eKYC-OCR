<script setup lang="ts">
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "~/utils/cn"
const button = cva("inline-flex items-center justify-center rounded-md px-3 py-2 text-sm font-semibold disabled:opacity-50", {
  variants: {
    tone: {
      primary: "bg-accent text-accent-ink",
      quiet: "border border-line bg-panel text-ink",
    },
  },
  defaultVariants: { tone: "primary" },
})
type Props = VariantProps<typeof button>
withDefaults(defineProps<{ tone?: Props["tone"]; type?: "button" | "submit" }>(), { tone: "primary", type: "button" })
</script>
<template>
  <button :type="type" :class="cn(button({ tone }))"><slot /></button>
</template>
