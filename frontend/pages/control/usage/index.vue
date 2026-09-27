<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { formatStamp } from "~/lib/format/date"
import { statusLabel } from "~/lib/copy"

definePageMeta({ layout: "control", middleware: ["platform"] })
type Tenant = { id: string; name: string; status: string }
type Window = { count: number; reset: string }
type Snapshot = {
  clicks: number
  conversions: number
  approved: number
  pending: number
  publishers: number
  campaigns: number
  users: number
  limits: Record<string, number>
  windows: Record<string, Window>
}
const tenantId = ref("")
const from = ref("")
const to = ref("")
const windowEnabled = ref(false)
const tenants = useQuery({
  queryKey: ["tenants"],
  queryFn: () => api<{ data: Tenant[] }>("/api/v1/control/tenants"),
})
const snapshot = useQuery({
  queryKey: computed(() => ["control-tenant-usage", tenantId.value]),
  enabled: computed(() => tenantId.value.length > 0),
  queryFn: () => api<{ data: Snapshot }>(`/api/v1/control/tenants/${tenantId.value}/usage`),
})
const windowQuery = useQuery({
  queryKey: ["usage", tenantId, from, to],
  enabled: windowEnabled,
  queryFn: () =>
    api<{ data: { metric: string; window_start: string; count: number }[] }>(
      `/api/v1/control/usage?tenant_id=${encodeURIComponent(tenantId.value)}&from=${encodeURIComponent(from.value)}&to=${encodeURIComponent(to.value)}`,
    ),
})
function percent(current: number, limit: number | undefined) {
  if (limit == null || limit <= 0) return "không giới hạn gói"
  return `${Math.min(100, Math.round((current / limit) * 100))}%`
}
const rows = computed(() => {
  const data = snapshot.data.value?.data
  if (!data) return []
  const limits = data.limits ?? {}
  const apiToday = data.windows?.api_requests?.count ?? 0
  return [
    { metric: "Lượt click", current: data.clicks, limit: limits.clicks ?? "", percent: percent(data.clicks, limits.clicks), reset: "toàn thời gian" },
    { metric: "Chuyển đổi", current: data.conversions, limit: limits.conversions ?? "", percent: percent(data.conversions, limits.conversions), reset: "toàn thời gian" },
    { metric: "Đã duyệt", current: data.approved, limit: "", percent: "không giới hạn gói", reset: "toàn thời gian" },
    { metric: "Chờ xử lý", current: data.pending, limit: "", percent: "không giới hạn gói", reset: "toàn thời gian" },
    { metric: "Publisher", current: data.publishers, limit: limits.publishers ?? "", percent: percent(data.publishers, limits.publishers), reset: "toàn thời gian" },
    { metric: "Chiến dịch", current: data.campaigns, limit: limits.campaigns ?? "", percent: percent(data.campaigns, limits.campaigns), reset: "toàn thời gian" },
    { metric: "Người dùng", current: data.users, limit: limits.users ?? "", percent: percent(data.users, limits.users), reset: "toàn thời gian" },
    { metric: "Yêu cầu API hôm nay", current: apiToday, limit: limits.api_requests ?? "", percent: percent(apiToday, limits.api_requests), reset: "theo ngày UTC" },
    { metric: "Lead", current: "—", limit: "", percent: "—", reset: "không có bộ đếm riêng" },
  ]
})
const columns = [
  { accessorKey: "metric", header: "Chỉ số" },
  { accessorKey: "current", header: "Hiện tại" },
  { accessorKey: "limit", header: "Giới hạn" },
  { accessorKey: "percent", header: "% giới hạn" },
  { accessorKey: "reset", header: "Đặt lại" },
]
const windowRows = computed(() =>
  (windowQuery.data.value?.data ?? []).map((row) => ({
    metric: ({ clicks: "Lượt click", conversions: "Chuyển đổi", api_requests: "Yêu cầu API" } as Record<string, string>)[row.metric] ?? row.metric,
    window_start: formatStamp(row.window_start),
    count: row.count,
  })),
)
const windowColumns = [
  { accessorKey: "metric", header: "Chỉ số" },
  { accessorKey: "window_start", header: "Cửa sổ" },
  { accessorKey: "count", header: "Số lượng" },
]
function loadWindow() {
  if (!tenantId.value || !from.value || !to.value) return
  windowEnabled.value = true
  void windowQuery.refetch()
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Điều hành" title="Mức dùng" description="Số liệu lấy từ cơ sở dữ liệu doanh nghiệp và cửa sổ dùng theo ngày. Lead không có bộ đếm riêng. Không vẽ biểu đồ từ số mẫu." />
    <Field label="Doanh nghiệp">
      <Select v-model="tenantId" :options="(tenants.data.value?.data ?? []).map((row) => ({ value: row.id, label: `${row.name} · ${statusLabel(row.status)}` }))" placeholder="Doanh nghiệp" />
    </Field>
    <DataTable
      v-if="tenantId"
      :rows="rows as unknown as Record<string, unknown>[]"
      :columns="columns"
      :loading="snapshot.isFetching.value"
      :error="snapshot.isError.value ? 'Không tải được ảnh chụp mức dùng.' : ''"
    />
    <form class="grid gap-3 rounded-lg border border-border bg-surface p-4 shadow-xs sm:grid-cols-2 lg:grid-cols-3" @submit.prevent="loadWindow">
      <Field label="Từ ngày"><DatePicker v-model="from" /></Field>
      <Field label="Đến ngày"><DatePicker v-model="to" /></Field>
      <div class="flex items-end"><Button type="submit">Tải cửa sổ thô</Button></div>
    </form>
    <DataTable v-if="windowEnabled" :rows="windowRows as unknown as Record<string, unknown>[]" :columns="windowColumns" :loading="windowQuery.isFetching.value" :error="windowQuery.isError.value ? 'Không tải được mức dùng.' : ''" />
  </div>
</template>
