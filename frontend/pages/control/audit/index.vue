<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { formatStamp } from "~/lib/format/date"

definePageMeta({ layout: "control", middleware: ["platform"] })
const query = useQuery({
  queryKey: ["audit"],
  queryFn: () => api<{ data: { id: number; actor_user_id: string; action: string; target: string; request_id: string; metadata: string; created_at: string }[] }>("/api/v1/control/audit"),
})
const columns = [
  { accessorKey: "created_at", header: "Thời điểm" },
  { accessorKey: "actor_user_id", header: "Người thực hiện" },
  { accessorKey: "action", header: "Hành động" },
  { accessorKey: "target", header: "Đối tượng" },
  { accessorKey: "request_id", header: "Request" },
  { accessorKey: "metadata", header: "Trước / sau" },
]
const rows = computed(() =>
  (query.data.value?.data ?? []).map((row) => ({
    ...row,
    created_at: formatStamp(row.created_at),
  })),
)
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Điều hành" title="Nhật ký nền tảng" description="Người thực hiện, đối tượng, mã request và trạng thái trước/sau. Mật khẩu và Secret không được ghi ở đây." />
    <DataTable :rows="rows as unknown as Record<string, unknown>[]" :columns="columns" :loading="query.isPending.value" :error="query.isError.value ? 'Không tải được nhật ký.' : ''" />
  </div>
</template>
