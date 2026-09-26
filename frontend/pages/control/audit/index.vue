<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
definePageMeta({ layout: "control", middleware: ["platform"] })
const query = useQuery({
  queryKey: ["audit"],
  queryFn: () => api<{ data: { id: number; action: string; target: string }[] }>("/api/v1/control/audit"),
})
</script>
<template>
  <div class="grid gap-3">
    <h1 class="text-2xl font-semibold">Platform audit</h1>
    <ul class="grid gap-2 text-sm">
      <li v-for="row in query.data.value?.data ?? []" :key="row.id">{{ row.action }} · {{ row.target }}</li>
    </ul>
  </div>
</template>
