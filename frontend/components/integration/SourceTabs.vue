<script setup lang="ts">
import { Activity, Target, Zap } from "lucide-vue-next"

// The three order-source tools (Dự án), one row of links at the top of each (Tích hợp, 2026-10-19). The chosen project or
// campaign travels along.
const route = useRoute()
const carry = computed(() => {
  const q: Record<string, string> = {}
  for (const k of ["project", "campaign"]) if (typeof route.query[k] === "string") q[k] = route.query[k] as string
  return q
})
// owner, 2026-11-13 (sync_tren_web): "call thử là thử đéo gì" — the read-only API page is named for what it does.
const { feature } = useFeatures()
const tabs = computed(() => [
  { to: "/partner/projects/tools", label: "Tình trạng nguồn đơn", icon: Activity },
  { to: "/partner/projects/tools/api-test", label: feature("sync_tren_web") ? "Xem trước API (không ghi)" : "Test API nhà quảng cáo", icon: Zap },
  { to: "/partner/projects/tools/postback-test", label: "Thử postback nhận đơn", icon: Target },
])
</script>
<template>
  <nav class="itg-tabs" aria-label="Công cụ nguồn đơn">
    <NuxtLink v-for="t in tabs" :key="t.to" :to="{ path: t.to, query: carry }"><component :is="t.icon" :size="15" />{{ t.label }}</NuxtLink>
  </nav>
</template>
