<script setup lang="ts">
import { cn } from "~/utils/cn"

defineOptions({ inheritAttrs: false })
const model = defineModel<string | number>()
const attrs = useAttrs()
</script>
<template>
  <input
    v-model="model"
    v-bind="attrs"
    :class="cn('h-9 w-full rounded-md border border-border bg-surface px-3 text-sm text-foreground placeholder:text-muted disabled:opacity-50', attrs.class as string)"
  />
</template>
