<script setup lang="ts">
import { trimLogo } from "~/lib/trimLogo"
// The eKYC site's own frame, built for a phone first: dark, full height, one column, the brand on top, room for
// the notch and the home bar. No backdrop blur anywhere — it is slow on phones, it hides the camera behind it
// and it traps fixed-position children (the full-screen camera) inside the card.
const look = useAppearance()
const logo = computed(() => trimLogo(look.data.value?.data.sidebar_logo_dark_url || look.data.value?.data.sidebar_logo_url))
const brand = computed(() => look.data.value?.data.product_name || "3RDHub Vietnam")
useHead({
  title: "Xác minh danh tính · eKYC",
  htmlAttrs: { style: "background:#050a1c" },
  meta: [
    { name: "viewport", content: "width=device-width, initial-scale=1, viewport-fit=cover" },
    { name: "theme-color", content: "#0b1330" },
    { name: "robots", content: "noindex" },
  ],
})
</script>
<template>
  <div class="ek">
    <header class="ek-top">
      <img v-if="logo" :src="logo" :alt="brand" class="ek-logo" />
      <b v-else>{{ brand }}</b>
      <span class="ek-tag">eKYC</span>
    </header>
    <main class="ek-main"><slot /></main>
    <footer class="ek-foot">Dữ liệu định danh được mã hóa và chỉ dùng để xác minh tài khoản của bạn.</footer>
  </div>
</template>
<style>
.ek { min-height: 100dvh; display: grid; grid-template-rows: auto 1fr auto; grid-template-columns: minmax(0, 1fr); color: #fff; background: radial-gradient(120% 80% at 20% 0%, #1d3a8a 0%, #0b1330 55%, #050a1c 100%); font-family: Inter, system-ui, sans-serif; -webkit-text-size-adjust: 100%; overflow-x: hidden; }
.ek * { box-sizing: border-box; -webkit-tap-highlight-color: transparent; }
.ek-top { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: max(14px, env(safe-area-inset-top)) max(20px, env(safe-area-inset-right)) 10px max(20px, env(safe-area-inset-left)); }
.ek-logo { height: 32px; width: auto; }
.ek-tag { padding: 4px 10px; border-radius: 999px; background: rgba(255, 255, 255, .12); font-size: .75rem; font-weight: 700; letter-spacing: .08em; }
.ek-main { width: 100%; min-width: 0; max-width: 480px; margin: 0 auto; padding: 8px max(16px, env(safe-area-inset-right)) 24px max(16px, env(safe-area-inset-left)); }
.ek-foot { padding: 12px 20px max(18px, env(safe-area-inset-bottom)); text-align: center; font-size: .75rem; color: rgba(255, 255, 255, .5); }

.ek-btn { display: inline-flex; align-items: center; justify-content: center; gap: 8px; min-height: 52px; padding: 0 20px; border: 0; border-radius: 14px; background: linear-gradient(135deg, #3b82f6, #2563eb); color: #fff; font: inherit; font-weight: 700; font-size: 1rem; text-align: center; cursor: pointer; touch-action: manipulation; box-shadow: 0 10px 24px -12px rgba(37, 99, 235, .8); }
.ek-btn:active:not(:disabled) { transform: scale(.98); }
.ek-btn:disabled { opacity: .5; cursor: default; }
.ek-btn--ghost { background: rgba(255, 255, 255, .1); box-shadow: none; }

.ek-card { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px; padding: 20px 18px; border-radius: 22px; background: rgba(255, 255, 255, .07); border: 1px solid rgba(255, 255, 255, .1); }
.ek-card > * { min-width: 0; }

.ek-field { display: grid; gap: 6px; min-width: 0; }
.ek-field span { font-size: .8rem; color: rgba(255, 255, 255, .65); }
.ek-field input, .ek-field select { display: block; width: 100%; min-width: 0; max-width: 100%; min-height: 48px; padding: 0 14px; border-radius: 12px; border: 1px solid rgba(255, 255, 255, .16); background-color: rgba(0, 0, 0, .28); color: #fff; font: inherit; font-size: 16px; /* 16px stops iOS zooming in on focus */ text-align: left; -webkit-appearance: none; appearance: none; }
.ek-field input[type="date"] { -webkit-min-logical-width: 0; }
.ek-field select { padding-right: 38px; text-overflow: ellipsis; white-space: nowrap; overflow: hidden; background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='16' height='16' fill='none' stroke='%23ffffffb0' stroke-width='2' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m3 6 5 5 5-5'/%3E%3C/svg%3E"); background-repeat: no-repeat; background-position: right 14px center; }
.ek-field input:focus, .ek-field select:focus { outline: 0; border-color: #60a5fa; box-shadow: 0 0 0 3px rgba(96, 165, 250, .25); }
.ek-field select:disabled { opacity: .5; }
.ek-field select option { color: #111; white-space: normal; }

/* A primary action that stays on screen at the bottom of a long form. */
.ek-sticky { position: sticky; bottom: 0; z-index: 5; display: grid; gap: 10px; margin: 4px -18px -20px; padding: 14px 18px max(16px, env(safe-area-inset-bottom)); border-radius: 0 0 22px 22px; background: linear-gradient(to bottom, rgba(11, 19, 48, 0), rgba(11, 19, 48, .96) 28%); }
</style>
