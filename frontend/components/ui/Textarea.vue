<script setup lang="ts">
import { useFieldId } from "~/lib/field"
import { cn } from "~/utils/cn"

defineOptions({ inheritAttrs: false })
const model = defineModel<string>()
const attrs = useAttrs()
const id = useFieldId(() => attrs.id)
</script>
<template>
  <textarea
    v-model="model"
    v-bind="attrs"
    :id="id"
    :class="cn('min-h-24 w-full rounded-md border border-border bg-surface px-3 py-2 text-sm text-foreground placeholder:text-muted disabled:opacity-50', attrs.class as string)"
  />
</template>
