<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
definePageMeta({ layout: "control", middleware: ["platform"] })
const query = useQuery({
  queryKey: ["modules"],
  queryFn: () => api<{ data: { key: string; name: string; depends_on: string[] }[] }>("/api/v1/control/modules"),
})
</script>
<template>
  <div class="grid gap-3">
    <h1 class="text-2xl font-semibold">Modules</h1>
    <ul class="grid gap-2">
      <li v-for="mod in query.data.value?.data ?? []" :key="mod.key" class="rounded border border-line bg-panel px-3 py-2 text-sm">
        {{ mod.name }} <span class="text-ink/60">{{ mod.key }}</span>
        <span v-if="mod.depends_on.length"> · needs {{ mod.depends_on.join(", ") }}</span>
      </li>
    </ul>
  </div>
</template>
