<script setup lang="ts">
// Holds the place of data that is on its way — nothing moving and nothing to read (owner, 2026-10-03 and again
// 2026-10-07: "dẹp luôn hiệu ứng loading"). The data simply appears when it arrives.
withDefaults(defineProps<{ label?: string }>(), { label: "Đang tải dữ liệu" })
</script>
<template>
  <div class="hub-state--loading" role="status" aria-busy="true" :aria-label="label" />
</template>
