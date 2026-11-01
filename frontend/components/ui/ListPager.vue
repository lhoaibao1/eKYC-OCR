<script setup lang="ts">
// The pager bar under a hand-drawn list (usePager); hidden for a handful of rows (5 = the smallest page size).
defineProps<{ pager: { total: number; size: number; bar: { start: number; end: number; total: number; pageSize: number; canPrevious: boolean; canNext: boolean }; prev: () => void; next: () => void; setSize: (n: number) => void } }>()
</script>
<template>
  <Pagination v-if="pager.total > 5" class="list-pager" v-bind="pager.bar" @previous="pager.prev" @next="pager.next" @update:page-size="pager.setSize" />
</template>
<style scoped>
.list-pager { margin-top: 10px; }
</style>
