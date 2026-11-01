<script setup lang="ts">
import { ChevronLeft } from "lucide-vue-next"
import { appBack, appHistoryMode } from "~/composables/useAppBack"

// Phones (owner, 2026-10-08): no desktop top bar. The installed app on iPhone has no browser Back button, so a
// page that is not one of the bottom tabs gets only a back button — nothing else.
const route = useRoute()
const router = useRouter()
const tabs = ["/dashboard", "/menu", "/report/orders", "/account", "/tracking"]
const show = computed(() => !tabs.includes(route.path.replace(/\/$/, "") || "/") || route.query.edit === "1")
function back() {
  if (appHistoryMode()) {
    if (!appBack()) navigateTo("/menu", { replace: true })
    return
  }
  if (window.history.length > 1) router.back()
  else navigateTo("/menu")
}
</script>

<template>
  <div v-if="show" class="m-back">
    <button type="button" class="m-back__btn" aria-label="Quay lại" @click="back"><ChevronLeft :size="22" /> Quay lại</button>
  </div>
</template>

<style>
.m-back { display: none; }
@media (max-width: 767px) {
  .m-back {
    display: flex; align-items: center; position: sticky; top: 0; z-index: 30;
    padding: calc(8px + var(--sat, env(safe-area-inset-top, 0px))) 8px 4px; background: var(--page-bg, var(--hub-bg, var(--color-background, #f6f7fb)));
  }
  .m-back__btn {
    display: inline-flex; align-items: center; gap: 2px; min-height: 44px; padding: 0 12px 0 4px; border: 0; background: transparent;
    font: inherit; font-size: 15px; font-weight: 600; color: var(--hub-accent, var(--color-brand, #1557d4)); cursor: pointer;
  }
}
</style>
