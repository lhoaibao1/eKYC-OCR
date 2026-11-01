<script setup lang="ts">
// Installed app, top edge (owner, 2026-10-08). iOS 26 shows the status bar (clock, battery) above the page and
// colours it from the fixed element at the page's top edge; with none it shows the content scrolling there,
// blurred. This thin strip is that element, in the same colour as what sits right under it, so the status bar is
// one solid colour and nothing extra shows: the header colour on the phone home while its header is in view, the
// page's own background elsewhere (read from the page, it changes with the UI and light/dark), navy on the sign-in
// pages. Where a phone does run the page under the status bar (--sat > 0) the strip covers that height.
const route = useRoute()
function readPageBg() {
  const bg = getComputedStyle(document.body).backgroundColor
  if (bg && bg !== "rgba(0, 0, 0, 0)" && bg !== "transparent") document.documentElement.style.setProperty("--page-bg", bg)
}
let observer: MutationObserver | undefined
// Aurora (phones, owner 2026-10-24: "khoảng đen phía trên"): the strip carries the top of the page's glow while the
// page is at its top, the dark ground once it scrolls.
const onScroll = () => document.documentElement.classList.toggle("au-scrolled", window.scrollY > 24)
onMounted(() => {
  window.addEventListener("scroll", onScroll, { passive: true })
  onScroll()
  readPageBg()
  observer = new MutationObserver(() => requestAnimationFrame(readPageBg))
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ["data-mode", "data-ui", "class"] })
})
watch(() => route.path, () => nextTick(readPageBg))
onBeforeUnmount(() => { observer?.disconnect(); window.removeEventListener("scroll", onScroll) })
</script>

<template>
  <div class="status-strip" aria-hidden="true" />
</template>

<style>
.status-strip { display: none; }
html.pwa .status-strip {
  display: block; position: fixed; top: 0; left: 0; right: 0; height: max(var(--sat, 0px), 12px); z-index: 2147482000; pointer-events: none;
  background: #011e6c;
}
html.pwa.hub-astra .status-strip { background: var(--page-bg, var(--hub-bg, #f6f7fb)); }
html.pwa.mx-hero-page .status-strip, html.pwa.mx-pinned .status-strip { background: var(--mx-grad-h); }
html.pwa.hub-astra.m-home:not(.m-home-scrolled) .status-strip { background: var(--hub-accent, var(--color-brand, #1557d4)); }
/* Aurora phone pages and their sign-in: the top row of the page glow (.au-glow), never the old navy / accent band. */
html.pwa.aurora .status-strip, html.pwa.phone:has(.aul) .status-strip {
  background-color: #251c4f !important;
  background-image: radial-gradient(circle at 10% 0%, rgba(124, 92, 255, .55), transparent 45%), radial-gradient(circle at 100% 12%, rgba(34, 211, 238, .38), transparent 42%), linear-gradient(#07060f, #07060f) !important;
  background-size: 100% 380px !important; background-repeat: no-repeat !important;
}
/* Scrolled too: the status bar keeps the glow; the page slides under a soft edge instead of a black band (owner,
   2026-10-24 screenshot). */
html.pwa.aurora .status-strip::after { content: ""; position: absolute; left: 0; right: 0; top: 100%; height: 14px; background: linear-gradient(180deg, rgba(37, 28, 79, .85), rgba(7, 6, 15, 0)); opacity: 0; transition: opacity .2s ease; }
html.pwa.aurora.au-scrolled .status-strip::after { opacity: 1; }
</style>
<style>
/* Phones: the page itself never bounces, zooms on double tap or drifts sideways. */
html.phone, html.phone body { overscroll-behavior: none; touch-action: pan-x pan-y; -webkit-text-size-adjust: 100%; }
html.phone body { overflow-x: hidden; }
</style>
