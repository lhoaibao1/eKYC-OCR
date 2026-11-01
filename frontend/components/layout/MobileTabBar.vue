<script setup lang="ts">
import { House, LayoutGrid, ReceiptText, UserRound, Users } from "lucide-vue-next"

// Phone bottom bar, "VIP Aurora" (owner, 2026-10-24, canvas 3RDVN HUB Redesign): a floating glass bar, the open tab
// a gradient pill — Nhà · Chiến dịch · Đơn · Đội nhóm · Tôi. Đội nhóm only for people who manage members (a
// Publisher has none). The support button rides along on every signed-in phone page. Phone widths only.
const route = useRoute()
const { can } = useAccess()
const tabs = computed(() => [
  { to: "/dashboard", label: "Nhà", icon: House, match: ["/dashboard"], show: true },
  { to: "/campaigns", label: "Chiến dịch", icon: LayoutGrid, match: ["/campaigns", "/tracking"], show: can("campaigns.read") },
  { to: "/report/orders", label: "Đơn", icon: ReceiptText, match: ["/report/orders"], show: can("conversions.read") },
  { to: "/user_manager/members", label: "Đội nhóm", icon: Users, match: ["/user_manager"], show: can("publishers.read") },
  { to: "/menu", label: "Tôi", icon: UserRound, match: ["/menu", "/account", "/payment/wallet"], show: true },
].filter((t) => t.show))
const active = (match: string[]) => match.some((m) => route.path === m || route.path.startsWith(`${m}/`))

// Like the macOS dock (owner, 2026-10-24): the bar shows on the five main screens only — a screen with a back button
// has none. On a main screen it slides away while the list scrolls down and comes back on scrolling up, at the top
// or bottom of the page, or with a tap on the small handle left in its place. The tab bar itself: see .au-nav in
// assets/aurora.css.
const roots = ["/dashboard", "/campaigns", "/report/orders", "/user_manager/members", "/menu"]
const onRoot = computed(() => roots.includes(route.path.replace(/\/$/, "") || "/"))
const hidden = ref(false)
let lastY = 0
function onScroll() {
  const y = window.scrollY
  const end = window.innerHeight + y >= document.documentElement.scrollHeight - 40
  if (y < 40 || end) hidden.value = false
  else if (y > lastY + 6) hidden.value = true
  else if (y < lastY - 6) hidden.value = false
  lastY = y
}
watch(() => route.path, () => { hidden.value = false; lastY = 0 })
watchEffect(() => {
  if (!import.meta.client) return
  document.documentElement.classList.toggle("au-nav-off", !onRoot.value)
  document.documentElement.classList.toggle("au-nav-away", onRoot.value && hidden.value)
})
onMounted(() => window.addEventListener("scroll", onScroll, { passive: true }))
onBeforeUnmount(() => {
  window.removeEventListener("scroll", onScroll)
  document.documentElement.classList.remove("au-nav-off", "au-nav-away")
})
// The open tab (the glass lens glides there) and the tap: a button, not a link, so iOS shows no link preview on a
// long press; a short buzz on phones that have one.
const tapped = ref(-1) // the lens starts gliding on the tap, not when the next page is ready
watch(() => route.path, () => { tapped.value = -1 })
const current = computed(() => (tapped.value >= 0 ? tapped.value : Math.max(0, tabs.value.findIndex((t) => active(t.match)))))
function go(to: string, i: number) {
  tapped.value = i
  try { navigator.vibrate?.(8) } catch {}
  if (route.path !== to) navigateTo(to)
  else window.scrollTo({ top: 0, behavior: "smooth" })
}
</script>

<template>
  <nav v-if="onRoot" class="au-nav m-tabbar" :class="{ 'au-nav--away': hidden }" aria-label="Điều hướng chính" :style="{ '--n': tabs.length, '--i': current }">
    <span class="au-nav__lens" aria-hidden="true" />
    <button v-for="(t, i) in tabs" :key="t.to" type="button" class="au-nav__tab" :class="{ 'au-nav__tab--on': current === i }" :aria-current="active(t.match) ? 'page' : undefined" @click="go(t.to, i)">
      <component :is="t.icon" :size="22" :stroke-width="2" />
      <span>{{ t.label }}</span>
    </button>
  </nav>
  <button v-if="onRoot && hidden" type="button" class="au-nav-handle m-tabbar" aria-label="Hiện thanh điều hướng" @click="hidden = false"><i /></button>
  <AuSupport class="m-tabbar-fab" />
</template>

<style>
.m-tabbar, .m-tabbar-fab { display: none !important; }
.au-nav { transition: transform .32s cubic-bezier(.2, .8, .2, 1), opacity .25s ease; }
.au-nav--away { transform: translateY(calc(100% + 12px + var(--au-nav-b))); opacity: 0; pointer-events: none; }
.au-nav-handle { position: fixed; left: 50%; bottom: max(2px, calc(env(safe-area-inset-bottom) - 24px)); z-index: 41; width: 120px; height: 28px; margin-left: -60px; padding: 0; border: 0; background: transparent; place-items: center; cursor: pointer; }
.au-nav-handle i { display: block; width: 54px; height: 5px; border-radius: 3px; background: rgba(255, 255, 255, .45); }
/* No bar under the screen: docked buttons sit at the bottom edge instead of above it. */
html.au-nav-off .au-dock, html.au-nav-away .au-dock { bottom: calc(12px + env(safe-area-inset-bottom)); }
@media (max-width: 767px) {
  .m-tabbar { display: grid !important; }
  .m-tabbar-fab { display: grid !important; }
  /* Room for the bar under the page; the desktop footer and menu button give way to it. */
  html .hub-astra .nova-content { padding-bottom: calc(var(--au-nav-b) + 88px) !important; }
  html.au-nav-off .hub-astra .nova-content { padding-bottom: calc(24px + env(safe-area-inset-bottom)) !important; }
  html .hub-astra .app-footer { display: none !important; }
  html .hub-astra .app-header__menu-btn { display: none !important; }
  /* No desktop top bar on phones (owner, 2026-10-08). */
  html .hub-astra .app-topbar { display: none !important; }
  html .hub-astra .nova-content { padding-top: calc(12px + var(--sat, env(safe-area-inset-top, 0px))) !important; }
  html .hub-astra .m-back + .nova-content { padding-top: 4px !important; }
  /* Aurora screens run edge to edge: their own header is the top of the screen. */
  html .hub-astra .nova-content:has(> .au, > * > .au) { padding: 0 !important; }
  html .hub-astra .m-back:has(+ .nova-content .au) { display: none !important; }
}
</style>
