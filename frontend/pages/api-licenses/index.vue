<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { statusBadge } from "~/lib/affiliate/present"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const licenses = useQuery({
  queryKey: ["/api/v1/tenant/api-licenses"],
  queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/tenant/api-licenses"),
})
</script>
<template>
  <div class="grid gap-4">
    <div class="nova-pagehead">
    <PageHeader eyebrow="Hệ thống" title="API License" description="Quyền truy cập máy cho mạng affiliate này. Secret không hiện lại sau khi cấp." />
    </div>
    <DataTable
      :rows="licenses.data.value?.data ?? []"
      :columns="[
        { accessorKey: 'name', header: 'API License' },
        { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) },
        { accessorKey: 'rate_limit_per_minute', header: 'Giới hạn / phút' },
      ]"
      :loading="licenses.isPending.value"
      :error="licenses.isError.value ? 'Không tải được API License.' : ''"
      empty-title="Chưa có API License"
      empty-body="Chưa cấp thông tin xác thực máy cho doanh nghiệp này."
    />
  </div>
</template>
