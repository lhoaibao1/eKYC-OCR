<script setup lang="ts">
import { CircleAlert, CircleCheck, CircleX, Info, X } from "lucide-vue-next"
// Messages: a small dark capsule with the tone's icon, like a phone's system notice (owner, 2026-10-27: the old
// card with a thick coloured edge looked cheap — "báo phèn"). Bottom right on a computer, top centre on a phone.
// Nothing moves (owner, 2026-10-08: no loading / animation effects); they appear and go after a few seconds.
const store = useToastStore()
const icons = { success: CircleCheck, error: CircleX, warning: CircleAlert, info: Info }
</script>
<template>
  <div class="hub-toasts">
    <article v-for="item in store.items" :key="item.id" class="hub-toast" :class="`hub-toast--${item.tone}`" role="status">
      <component :is="icons[item.tone] || Info" :size="20" class="hub-toast__ico" />
      <div class="hub-toast__text">
        <p class="hub-toast__title">{{ item.title }}</p>
        <p v-if="item.description" class="hub-toast__desc">{{ item.description }}</p>
      </div>
      <button class="hub-toast__close" type="button" aria-label="Đóng" @click="store.dismiss(item.id)"><X :size="14" /></button>
    </article>
  </div>
</template>
<style scoped>
.hub-toasts { pointer-events: none; position: fixed; right: 20px; bottom: 44px; z-index: 600; display: flex; flex-direction: column; align-items: flex-end; gap: 8px; width: min(100% - 32px, 380px); }
.hub-toast {
  --tone: #a78bfa;
  pointer-events: auto; display: flex; align-items: center; gap: 10px; max-width: 100%; padding: 10px 8px 10px 12px;
  border: 1px solid rgba(255, 255, 255, .08); border-radius: 14px;
  background: rgba(24, 22, 40, .94); color: #f4f3fa;
  -webkit-backdrop-filter: blur(14px) saturate(1.4); backdrop-filter: blur(14px) saturate(1.4);
  box-shadow: 0 10px 30px rgba(10, 8, 25, .28), 0 1px 0 rgba(255, 255, 255, .06) inset;
}
.hub-toast--success { --tone: #4ade80; }
.hub-toast--error { --tone: #f87171; }
.hub-toast--warning { --tone: #fbbf24; }
.hub-toast__ico { flex: none; color: var(--tone); }
.hub-toast__text { min-width: 0; flex: 1; }
.hub-toast__title { margin: 0; font-size: 14px; font-weight: 600; line-height: 1.35; }
.hub-toast__desc { margin: 2px 0 0; font-size: 12.5px; line-height: 1.4; color: rgba(244, 243, 250, .66); }
.hub-toast__close { flex: none; display: grid; place-items: center; width: 26px; height: 26px; border: 0; border-radius: 8px; background: transparent; color: rgba(244, 243, 250, .5); cursor: pointer; }
.hub-toast__close:hover { background: rgba(255, 255, 255, .08); color: #fff; }
@media (max-width: 767px) {
  .hub-toasts { left: 16px; right: 16px; top: calc(10px + env(safe-area-inset-top, 0px)); bottom: auto; width: auto; align-items: center; }
  .hub-toast { width: 100%; }
}
</style>
