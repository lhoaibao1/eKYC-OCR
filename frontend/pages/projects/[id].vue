<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

// Dự án gộp vào trang chiến dịch (owner, 2026-10-27): an old project address (/partner/projects/TINVAY or a
// project's system id, with ?tab=…) opens the same tab on the campaign page.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const route = useRoute()
const param = computed(() => String(route.params.id))
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/campaigns") })
watch(() => campaigns.data.value?.data, (list) => {
  if (!list) return
  const p = param.value.toUpperCase()
  const hit = list.find((c) => String(c.slug ?? "").toUpperCase() === p) ?? list.find((c) => c.project_id === param.value || c.id === param.value)
  const tab = typeof route.query.tab === "string" ? route.query.tab : "settings"
  navigateTo(hit ? { path: campaignPath(hit), query: { tab } } : "/campaigns", { replace: true })
}, { immediate: true })
</script>
<template>
  <div />
</template>
