<script setup lang="ts">
import { TabsContent as RekaTabsContent } from "reka-ui"

defineProps<{ value: string }>()
</script>
<template>
  <RekaTabsContent :value="value" class="outline-none"><slot /></RekaTabsContent>
</template>
