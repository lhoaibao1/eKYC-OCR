<script setup lang="ts">
import { TabsList as RekaTabsList } from "reka-ui"
</script>
<template>
  <RekaTabsList class="inline-flex h-9 max-w-full items-center gap-1 overflow-x-auto rounded-md border border-border bg-background p-1"><slot /></RekaTabsList>
</template>
