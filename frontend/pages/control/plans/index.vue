<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { moduleLabel, planLabel } from "~/lib/copy"

definePageMeta({ layout: "control", middleware: ["platform"] })
const query = useQuery({
  queryKey: ["plans"],
  queryFn: () => api<{ data: { code: string; name: string; modules: string[] }[] }>("/api/v1/control/plans"),
})
const rows = computed(() => (query.data.value?.data ?? []).map((plan) => ({
  name: planLabel(plan.code, plan.name),
  code: plan.code,
  modules: plan.modules.map((item) => moduleLabel(item)).join(", "),
})))
const columns = [
  { accessorKey: "name", header: "Tên" },
  { accessorKey: "code", header: "Mã" },
  { accessorKey: "modules", header: "Module" },
]
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Điều hành" title="Gói dịch vụ" />
    <DataTable :rows="rows as unknown as Record<string, unknown>[]" :columns="columns" :loading="query.isPending.value" :error="query.isError.value ? 'Không tải được gói dịch vụ.' : ''" empty-title="Chưa có gói" empty-body="Tạo gói qua API trước khi cấp giấy phép cho doanh nghiệp." />
  </div>
</template>
