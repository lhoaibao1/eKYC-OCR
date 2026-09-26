<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
definePageMeta({ layout: "control", middleware: ["platform"] })
const query = useQuery({
  queryKey: ["plans"],
  queryFn: () => api<{ data: { code: string; name: string; modules: string[] }[] }>("/api/v1/control/plans"),
})
</script>
<template>
  <div class="grid gap-4">
    <h1 class="text-2xl font-semibold">Plans</h1>
    <p v-if="query.isPending.value">Loading</p>
    <ul v-else class="grid gap-2">
      <li v-for="plan in query.data.value?.data ?? []" :key="plan.code" class="rounded border border-line bg-panel px-3 py-2 text-sm">
        <strong>{{ plan.name }}</strong> · {{ plan.code }} · {{ plan.modules.join(", ") }}
      </li>
    </ul>
    <EmptyState v-if="!query.isPending.value && (query.data.value?.data.length ?? 0) === 0" title="No plans" body="Create a plan through the API before issuing a tenant license." />
  </div>
</template>
