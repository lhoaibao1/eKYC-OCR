<script setup lang="ts">
// Power BI opening screen (owner, 2026-11-01: "hiệu ứng animation loading hoặc login đâu? t bảo như powerBI mà"):
// growing report bars over the app name and the running dots, while the first report data loads; fades out.
defineProps<{ show: boolean }>()
</script>

<template>
  <Transition name="bi-splash">
    <div v-if="show" class="bi-splash" role="status" aria-label="Đang mở báo cáo đối soát">
      <div class="bi-splash__mark" aria-hidden="true"><i /><i /><i /><i /></div>
      <b class="bi-splash__name">3RDHub <span>Vietnam</span></b>
      <small class="bi-splash__product">Đối soát</small>
      <div class="bi-splash__dots" aria-hidden="true"><i /><i /><i /><i /><i /></div>
    </div>
  </Transition>
</template>

<style scoped>
.bi-splash { position: fixed; inset: 0; z-index: 2000; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 6px; background: #fff; font-family: "Segoe UI", Arial, sans-serif; color: #252423; }
.bi-splash__mark { display: flex; align-items: flex-end; gap: 6px; height: 64px; margin-bottom: 18px; }
.bi-splash__mark i { width: 14px; border-radius: 2px; background: #F2C811; transform-origin: bottom; animation: bi-splash-bar 1.2s ease-in-out infinite; }
.bi-splash__mark i:nth-child(1) { height: 30%; animation-delay: 0s; opacity: .55; }
.bi-splash__mark i:nth-child(2) { height: 55%; animation-delay: .15s; opacity: .7; }
.bi-splash__mark i:nth-child(3) { height: 80%; animation-delay: .3s; opacity: .85; }
.bi-splash__mark i:nth-child(4) { height: 100%; animation-delay: .45s; }
.bi-splash__name { font-size: 22px; font-weight: 600; letter-spacing: -.3px; }
.bi-splash__name span { color: #E8590C; }
.bi-splash__product { font-size: 13px; color: #605E5C; }
.bi-splash__dots { position: relative; width: 220px; height: 4px; margin-top: 22px; overflow: hidden; }
.bi-splash__dots i { position: absolute; top: 0; left: -8px; width: 4px; height: 4px; border-radius: 50%; background: #252423; animation: bi-splash-dot 2.2s cubic-bezier(.2, .6, .8, .4) infinite; }
.bi-splash__dots i:nth-child(2) { animation-delay: .12s; }
.bi-splash__dots i:nth-child(3) { animation-delay: .24s; }
.bi-splash__dots i:nth-child(4) { animation-delay: .36s; }
.bi-splash__dots i:nth-child(5) { animation-delay: .48s; }
@keyframes bi-splash-bar { 0%, 100% { transform: scaleY(.35); } 50% { transform: scaleY(1); } }
@keyframes bi-splash-dot { 0% { left: -8px; opacity: 0; } 15% { opacity: 1; } 85% { opacity: 1; } 100% { left: 228px; opacity: 0; } }
.bi-splash-leave-active { transition: opacity .35s ease, transform .35s ease; }
.bi-splash-leave-to { opacity: 0; transform: scale(1.02); }
@media (prefers-reduced-motion: reduce) { .bi-splash__mark i, .bi-splash__dots i { animation-duration: 0s; } }
</style>
