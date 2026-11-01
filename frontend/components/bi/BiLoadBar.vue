<script setup lang="ts">
import { useIsFetching } from "@tanstack/vue-query"

// Power BI style loading for the Đối soát app (owner, 2026-11-01: "k có hiệu ứng loading gì như powerBI luôn" — the
// app's own look, not the HUB's no-loading rule): a thin moving yellow line under the action bar while any data loads.
const busy = useIsFetching()
</script>

<template>
  <div class="bi-loadbar" :class="{ on: busy > 0 }" role="progressbar" :aria-hidden="busy === 0" aria-label="Đang tải dữ liệu"><i /></div>
</template>

<style scoped>
.bi-loadbar { position: relative; height: 2px; overflow: hidden; background: transparent; }
.bi-loadbar i { position: absolute; top: 0; bottom: 0; left: -30%; width: 30%; background: #F2C811; opacity: 0; }
.bi-loadbar.on i { opacity: 1; animation: bi-load 1.1s cubic-bezier(.4, 0, .2, 1) infinite; }
@keyframes bi-load { 0% { left: -30%; } 100% { left: 100%; } }
@media (prefers-reduced-motion: reduce) { .bi-loadbar.on i { animation: none; left: 0; width: 100%; opacity: .6; } }
</style>
