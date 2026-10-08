<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { formatStamp } from "~/lib/format/date"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const query = useQuery({
  queryKey: ["/api/v1/tenant/audit"],
  queryFn: () => api<{ data: { action: string; target: string; actor_user_id: string; request_id: string; created_at?: string }[] }>("/api/v1/tenant/audit"),
})
const rows = computed(() =>
  (query.data.value?.data ?? []).map((row) => ({
    action: row.action,
    target: row.target,
    actor_user_id: row.actor_user_id,
    request_id: row.request_id,
    created_at: formatStamp(row.created_at),
  })),
)
const columns = [
  { accessorKey: "created_at", header: "Thời điểm" },
  { accessorKey: "actor_user_id", header: "Người thực hiện" },
  { accessorKey: "action", header: "Hành động" },
  { accessorKey: "target", header: "Đối tượng" },
  { accessorKey: "request_id", header: "Request" },
]
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Nhật ký" title="Nhật ký doanh nghiệp" description="Mật khẩu và Secret không được lưu trong các dòng này." />
    <DataTable table-key="audit" :rows="rows as unknown as Record<string, unknown>[]" :columns="columns" :loading="query.isPending.value" :error="query.isError.value ? 'Nhật ký không có trong giấy phép này.' : ''" empty-title="Chưa có nhật ký" empty-body="Hành động ghi cho doanh nghiệp này sẽ hiện ở đây." />
  </div>
</template>
