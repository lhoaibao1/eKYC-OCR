<script setup lang="ts">
// On uat-app.3rdvn.io.vn only (owner, 2026-10-25): a small amber "UAT" tag so nobody mistakes it for Prod; it
// opens Hệ thống → Phát hành (pages/settings/release.vue). The tab title starts with [UAT] too.
// doisoat.3rdvn.io.vn keeps one tab title on every page (owner, 2026-10-31: "PowerBI - 3RDHub Vietnam").
const uat = ref(false), fixed = ref("")
useHead(computed(() => (uat.value || fixed.value ? { titleTemplate: (t?: string) => `${uat.value ? "[UAT] " : ""}${fixed.value || t || "3RDHub Vietnam"}` } : {})))
// …and on doisoat.3rdvn.io.vn/uat, which switches that address to UAT with a cookie (nginx doisoat site). There the
// tag reads "UAT · Về Prod" and opens /prod, which clears the cookie (owner, 2026-10-31: a hard reload kept UAT).
const cookie = ref(false)
onMounted(() => {
  cookie.value = !location.host.startsWith("uat-") && /(?:^|;\s*)hub_env=uat(?:;|$)/.test(document.cookie)
  uat.value = location.host.startsWith("uat-") || cookie.value
  if (location.hostname.startsWith("doisoat.")) fixed.value = "PowerBI - 3RDHub Vietnam"
})
</script>
<template>
  <a v-if="cookie" href="/prod" class="uat-badge" aria-label="Đang xem UAT — về bản Prod">UAT · Về Prod</a>
  <NuxtLink v-else-if="uat" to="/setting/release" class="uat-badge" aria-label="Môi trường UAT — mở trang phát hành">UAT</NuxtLink>
</template>
<style>
.uat-badge { position: fixed; top: calc(max(var(--sat, 0px), 12px) + 2px); left: 50%; z-index: 2147482001; transform: translateX(-50%); padding: 2px 10px; border-radius: 999px; background: #d97706; color: #fff !important; font: 800 11px/18px system-ui, sans-serif; letter-spacing: .1em; text-decoration: none; box-shadow: 0 2px 8px rgba(0, 0, 0, .3); opacity: .92; }
</style>
