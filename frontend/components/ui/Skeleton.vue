<script setup lang="ts">
import { cn } from "~/utils/cn"

defineOptions({ inheritAttrs: false })
const attrs = useAttrs()
</script>
<template>
  <div :class="cn('animate-pulse rounded-md bg-border/80', attrs.class as string)" />
</template>
