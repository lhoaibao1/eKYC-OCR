<script setup lang="ts">
import { ChevronLeft, ChevronRight } from "lucide-vue-next"

// Phân trang on the phone (owner, 2026-10-24: "user này kia méo có phân trang"): Trước · "11–20 / 134" · Sau under a
// list drawn with usePager. Hidden while everything fits on one page.
const props = defineProps<{ pager: { total: number; bar: { start: number; end: number; total: number; canPrevious: boolean; canNext: boolean }; prev: () => void; next: () => void } }>()
function go(step: "prev" | "next") {
  if (step === "prev") props.pager.prev()
  else props.pager.next()
  window.scrollTo({ top: 0, behavior: "smooth" })
}
</script>
<template>
  <nav v-if="pager.bar.canPrevious || pager.bar.canNext" class="au-pager" aria-label="Phân trang">
    <button type="button" class="au-round" aria-label="Trang trước" :disabled="!pager.bar.canPrevious" @click="go('prev')"><ChevronLeft :size="20" /></button>
    <span class="au-num">{{ pager.bar.start.toLocaleString("vi-VN") }}–{{ pager.bar.end.toLocaleString("vi-VN") }} / {{ pager.bar.total.toLocaleString("vi-VN") }}</span>
    <button type="button" class="au-round" aria-label="Trang sau" :disabled="!pager.bar.canNext" @click="go('next')"><ChevronRight :size="20" /></button>
  </nav>
</template>
<style>
.au-pager { display: flex; align-items: center; justify-content: center; gap: 14px; padding: 6px 0 2px; color: var(--au-soft, #c9c6e0); font-size: 13px; font-weight: 600; }
.au-pager .au-round:disabled { opacity: .35; }
</style>
