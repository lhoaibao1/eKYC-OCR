<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { moduleLabel } from "~/lib/copy"

definePageMeta({ layout: "control", middleware: ["platform"] })
const query = useQuery({
  queryKey: ["modules"],
  queryFn: () => api<{ data: { key: string; name: string; depends_on: string[] }[] }>("/api/v1/control/modules"),
})
const rows = computed(() => (query.data.value?.data ?? []).map((mod) => ({
  name: moduleLabel(mod.key) === mod.key ? mod.name : moduleLabel(mod.key),
  key: mod.key,
  depends_on: mod.depends_on.map((item) => moduleLabel(item)).join(", "),
})))
const columns = [
  { accessorKey: "name", header: "Tên" },
  { accessorKey: "key", header: "Mã" },
  { accessorKey: "depends_on", header: "Phụ thuộc" },
]
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Điều hành" title="Module" />
    <LoadingState v-if="query.isPending.value" />
    <ErrorState v-else-if="query.isError.value" title="Không tải được module." body="Trình duyệt không tự bịa danh mục." />
    <DataTable v-else :rows="rows as unknown as Record<string, unknown>[]" :columns="columns" />
  </div>
</template>
