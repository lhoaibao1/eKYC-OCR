<script setup lang="ts">
// Power BI style placeholder while a visual has no data yet: grey blocks with a soft shimmer and the three dots.
// kind "report" draws the overview (cards + charts), "table" a table of rows.
withDefaults(defineProps<{ kind?: "report" | "table"; rows?: number }>(), { kind: "table", rows: 6 })
</script>

<template>
  <div class="bsk" :class="`bsk--${kind}`" role="status" aria-label="Đang tải dữ liệu">
    <span class="bsk__dots" aria-hidden="true"><i /><i /><i /></span>
    <template v-if="kind === 'report'">
      <div class="bsk__cards"><b v-for="n in 6" :key="n" /></div>
      <div class="bsk__charts"><b class="w9" /><b class="w5" /><b class="w7" /><b class="w7" /></div>
    </template>
    <div v-else class="bsk__table"><b class="head" /><b v-for="n in rows" :key="n" /></div>
  </div>
</template>

<style scoped>
.bsk { position: relative; display: grid; gap: 12px; padding: 12px 0; }
.bsk b { display: block; border-radius: 2px; background: linear-gradient(90deg, #EDEBE9 25%, #F8F7F6 37%, #EDEBE9 63%); background-size: 400% 100%; animation: bsk-shine 1.4s ease infinite; }
.bsk__cards { display: grid; grid-template-columns: repeat(6, minmax(0, 1fr)); gap: 12px; }
.bsk__cards b { height: 96px; }
.bsk__charts { display: grid; grid-template-columns: repeat(14, minmax(0, 1fr)); gap: 12px; }
.bsk__charts b { height: 300px; }
.bsk__charts .w9 { grid-column: span 9; } .bsk__charts .w5 { grid-column: span 5; } .bsk__charts .w7 { grid-column: span 7; }
.bsk__table { display: grid; gap: 8px; }
.bsk__table b { height: 28px; } .bsk__table .head { height: 34px; background: #E1DFDD; animation: none; }
.bsk__dots { position: absolute; top: -2px; left: 0; display: flex; gap: 4px; }
.bsk__dots i { width: 5px; height: 5px; border-radius: 50%; background: #F2C811; animation: bsk-dot 1s ease-in-out infinite; }
.bsk__dots i:nth-child(2) { animation-delay: .15s; } .bsk__dots i:nth-child(3) { animation-delay: .3s; }
@keyframes bsk-shine { 0% { background-position: 100% 50%; } 100% { background-position: 0 50%; } }
@keyframes bsk-dot { 0%, 100% { opacity: .25; transform: translateY(0); } 50% { opacity: 1; transform: translateY(-3px); } }
@media (prefers-reduced-motion: reduce) { .bsk b, .bsk__dots i { animation: none; } }
</style>
