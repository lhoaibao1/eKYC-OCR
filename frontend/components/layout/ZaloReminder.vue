<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Bot, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"

// A member who has not connected Zalo is reminded at the top of every page (owner, 2026-10-03: people did not
// know the bot existed). "Để sau" hides it for 3 days on this browser.
const route = useRoute()
const query = useQuery({
  queryKey: ["/api/v1/tenant/account/zalo"],
  queryFn: () => api<{ data: { enabled: boolean; linked: boolean } }>("/api/v1/tenant/account/zalo"),
  staleTime: 60_000,
})
const KEY = "zalo-reminder-hidden-until"
const hiddenUntil = ref(0)
onMounted(() => {
  try { hiddenUntil.value = Number(localStorage.getItem(KEY) || 0) } catch { /* private mode */ }
})
function later() {
  hiddenUntil.value = Date.now() + 3 * 86400_000
  try { localStorage.setItem(KEY, String(hiddenUntil.value)) } catch { /* private mode */ }
}
const show = computed(() => {
  const d = query.data.value?.data
  return Boolean(d?.enabled && !d.linked) && !route.path.startsWith("/account/zalo") && hiddenUntil.value < Date.now()
})
</script>
<template>
  <div v-if="show" class="zrm" role="status">
    <Bot :size="18" class="zrm__icon" />
    <span class="zrm__text"><b>Kết nối Zalo</b> để nhận thông báo đơn hàng, hoa hồng và thanh toán.</span>
    <NuxtLink to="/account/zalo" class="zrm__go">Kết nối ngay</NuxtLink>
    <button type="button" class="zrm__later" aria-label="Nhắc lại sau" @click="later"><X :size="16" /></button>
  </div>
</template>
<style scoped>
.zrm { display: flex; align-items: center; gap: 10px; margin: 0 0 14px; padding: 10px 14px; border-radius: 14px; background: rgba(0, 104, 255, .08); border: 1px solid rgba(0, 104, 255, .2); font-size: .88rem; }
.zrm :deep(svg) { display: inline-block !important; }
.zrm__icon { flex: none; color: #0068ff; }
.zrm__text { flex: 1; min-width: 0; }
.zrm__go { flex: none; padding: 6px 14px; border-radius: 999px; background: #0068ff; color: #fff !important; font-weight: 600; text-decoration: none; white-space: nowrap; }
.zrm__later { flex: none; display: grid; place-items: center; width: 28px; height: 28px; border: 0; border-radius: 999px; background: transparent; color: inherit; cursor: pointer; opacity: .6; }
.zrm__later:hover { opacity: 1; background: rgba(0, 0, 0, .05); }
@media (max-width: 520px) { .zrm { flex-wrap: wrap; } .zrm__text { flex-basis: calc(100% - 64px); } }
</style>
