<script setup lang="ts">
import { X } from "lucide-vue-next"
// Messages in the corner: a coloured edge, the text, a close button. Nothing moves (owner, 2026-10-08: no
// loading / animation effects), they simply appear and go after a few seconds.
const store = useToastStore()
</script>
<template>
  <div class="hub-toasts">
    <article v-for="item in store.items" :key="item.id" class="hub-toast" :class="`hub-toast--${item.tone}`" role="status">
        <div class="hub-toast__text">
          <p class="hub-toast__title">{{ item.title }}</p>
          <p v-if="item.description" class="hub-toast__desc">{{ item.description }}</p>
        </div>
        <button class="hub-toast__close" type="button" aria-label="Đóng" @click="store.dismiss(item.id)"><X :size="14" /></button>
    </article>
  </div>
</template>
<style scoped>
.hub-toasts { pointer-events: none; position: fixed; right: 14px; bottom: 14px; z-index: 600; display: flex; flex-direction: column; gap: 10px; width: min(100% - 28px, 24rem); }
.hub-toast {
  --tone: #6d4aff;
  pointer-events: auto; position: relative; overflow: hidden; display: flex; align-items: center; gap: 10px; padding: 10px 10px 10px 14px; border-left-width: 4px !important; border-left-color: var(--tone) !important;
  border: 1px solid color-mix(in srgb, var(--tone) 28%, var(--hub-line, #e4e4e7)); border-radius: 14px;
  background: var(--hub-card, var(--color-neutral-primary, #fff)); color: var(--hub-text, var(--color-heading, #111));
  box-shadow: 0 14px 34px rgba(15, 10, 40, .16);
}
.hub-toast--success { --tone: #16a34a; }
.hub-toast--error { --tone: #dc2626; }
.hub-toast--warning { --tone: #d97706; }
.hub-toast__text { min-width: 0; flex: 1; }
.hub-toast__title { margin: 0; font-size: .9rem; font-weight: 600; }
.hub-toast__desc { margin: 2px 0 0; font-size: .8rem; color: var(--hub-muted, var(--color-body-subtle, #71717a)); }
.hub-toast__close { align-self: flex-start; display: grid; place-items: center; width: 24px; height: 24px; border: 0; border-radius: 6px; background: transparent; color: var(--hub-muted, #71717a); cursor: pointer; }
.hub-toast__close:hover { background: color-mix(in srgb, currentColor 10%, transparent); }
</style>
