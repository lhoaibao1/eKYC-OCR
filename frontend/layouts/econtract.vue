<script setup lang="ts">
import { trimLogo } from "~/lib/trimLogo"
// The contract site's own frame (econtract.…): light, one column, the brand on top. Nothing here leads into the app
// except the "Quay lại" button the page shows after signing.
const look = useAppearance()
const logo = computed(() => trimLogo(look.data.value?.data.sidebar_logo_url))
const brand = computed(() => look.data.value?.data.product_name || "3RDHub Vietnam")
useHead({
  title: "Hợp đồng điện tử",
  meta: [
    { name: "viewport", content: "width=device-width, initial-scale=1, viewport-fit=cover" },
    { name: "theme-color", content: "#ffffff" },
    { name: "robots", content: "noindex" },
  ],
})
</script>
<template>
  <div class="ec">
    <header class="ec-top">
      <img v-if="logo" :src="logo" :alt="brand" class="ec-logo" />
      <b v-else>{{ brand }}</b>
      <span class="ec-tag">Hợp đồng điện tử</span>
    </header>
    <main class="ec-main"><slot /></main>
  </div>
</template>
<style>
.ec { min-height: 100dvh; display: grid; grid-template-rows: auto 1fr; grid-template-columns: minmax(0, 1fr); background: #f5f4fa; color: #16132b; font-family: "Be Vietnam Pro", Inter, system-ui, sans-serif; -webkit-text-size-adjust: 100%; overflow-x: hidden; }
.ec * { box-sizing: border-box; -webkit-tap-highlight-color: transparent; }
.ec-top { position: sticky; top: 0; z-index: 20; display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: max(12px, env(safe-area-inset-top)) max(18px, env(safe-area-inset-right)) 12px max(18px, env(safe-area-inset-left)); background: #fff; border-bottom: 1px solid #eeebf5; }
.ec-logo { height: 30px; width: auto; }
.ec-tag { padding: 4px 10px; border-radius: 999px; background: #f0ecff; color: #6d4aff; font-size: .75rem; font-weight: 700; }
.ec-main { width: 100%; min-width: 0; max-width: 1180px; margin: 0 auto; padding: 16px max(12px, env(safe-area-inset-right)) 24px max(12px, env(safe-area-inset-left)); }
</style>
