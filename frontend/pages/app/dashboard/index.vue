<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { eachDayOfInterval, format, parseISO, subDays } from "date-fns"
import type { ColumnDef } from "@tanstack/vue-table"
import { api, ApiError } from "~/lib/api/client"
import { statusBadge, statusLabel } from "~/lib/affiliate/present"
import { localizeMessage, moduleLabel } from "~/lib/copy"
import { dayKey, formatStamp } from "~/lib/format/date"
import { formatMinor } from "~/lib/format/money"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })

type Conversion = {
  status: string
  sale_amount: number
  advertiser_payout: number
  publisher_commission: number
  network_revenue: number
  created_at?: string
  external_order_id?: string
  publisher_id?: string
  campaign_id?: string
}
type SummaryRow = { status: string; count: number; sale_amount: number; advertiser_payout: number; publisher_commission: number; network_revenue: number }

const route = useRoute()
const tenant = useTenantStore()
const { filters, set } = useQueryFilters()
const locked = computed(() => (typeof route.query.locked === "string" ? route.query.locked : ""))
const rangeFrom = computed(() => filters.value.from || format(subDays(new Date(), 13), "yyyy-MM-dd"))
const rangeTo = computed(() => filters.value.to || format(new Date(), "yyyy-MM-dd"))

const conversions = useQuery({
  queryKey: ["/api/v1/conversions"],
  queryFn: () => api<{ data: Conversion[] }>("/api/v1/conversions"),
})
const summary = useQuery({
  queryKey: ["/api/v1/reports/summary"],
  queryFn: () => api<{ data: { conversions: SummaryRow[] } }>("/api/v1/reports/summary"),
})
const usage = useQuery({
  queryKey: ["/api/v1/tenant/usage"],
  queryFn: () => api<{ data: { clicks: number; approved: number; pending: number; payable_minor: number; paid_minor: number; top_campaigns: { name: string; conversions: number }[] } }>("/api/v1/tenant/usage"),
})
const clicks = useQuery({
  queryKey: ["/api/v1/clicks"],
  queryFn: () => api<{ data: { occurred_at?: string }[] }>("/api/v1/clicks"),
})
const publishers = useQuery({
  queryKey: ["/api/v1/publishers"],
  queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/publishers"),
})

const filtered = computed(() => {
  const start = rangeFrom.value <= rangeTo.value ? rangeFrom.value : rangeTo.value
  const end = rangeFrom.value <= rangeTo.value ? rangeTo.value : rangeFrom.value
  return (conversions.data.value?.data ?? []).filter((row) => {
    const key = dayKey(row.created_at)
    return key >= start && key <= end
  })
})

function sum(rows: Conversion[], key: keyof Conversion) {
  return rows.reduce((total, row) => total + (Number(row[key]) || 0), 0)
}

function trendOf(kind: "sale_amount" | "publisher_commission" | "count") {
  const start = parseISO(rangeFrom.value <= rangeTo.value ? rangeFrom.value : rangeTo.value)
  const end = parseISO(rangeFrom.value <= rangeTo.value ? rangeTo.value : rangeFrom.value)
  const totals = new Map<string, number>()
  for (const row of filtered.value) {
    const key = dayKey(row.created_at)
    const amount = kind === "count" ? 1 : Number(row[kind]) || 0
    totals.set(key, (totals.get(key) ?? 0) + amount)
  }
  return eachDayOfInterval({ start, end }).map((date) => {
    const key = format(date, "yyyy-MM-dd")
    return { label: key, value: totals.get(key) ?? 0 }
  })
}

const trend = computed(() => trendOf("sale_amount"))
const commissionTrend = computed(() => trendOf("publisher_commission"))
const countTrend = computed(() => trendOf("count"))
const statuses = ["pending", "approved", "hold", "rejected", "cancelled", "paid"]
const statusPoints = computed(() => statuses.map((status) => ({ label: statusLabel(status), value: filtered.value.filter((row) => row.status === status).length })))
const recent = computed(() => [...filtered.value].sort((a, b) => String(b.created_at).localeCompare(String(a.created_at))).slice(0, 8))
const recentColumns: ColumnDef<Record<string, unknown>, unknown>[] = [
  { accessorKey: "external_order_id", header: "Mã đơn" },
  { accessorKey: "status", header: "Trạng thái", cell: (info) => statusBadge(info.getValue()) },
  { accessorKey: "sale_amount", header: "Doanh thu", cell: (info) => formatMinor(Number(info.getValue()) || 0) },
  { accessorKey: "publisher_commission", header: "Hoa hồng", cell: (info) => formatMinor(Number(info.getValue()) || 0) },
  { accessorKey: "created_at", header: "Tạo lúc", cell: (info) => formatStamp(info.getValue()) },
]
const loadError = computed(() => (conversions.error.value instanceof ApiError ? localizeMessage(conversions.error.value.message) : conversions.isError.value ? "Không tải được chuyển đổi." : ""))
const devTenant = computed(() => (tenant.context?.tenant?.name ?? "").includes("DEVELOPMENT"))
const clickCount = computed(() => (clicks.data.value ? clicks.data.value.data.length : usage.data.value ? usage.data.value.data.clicks : null))
const rejected = computed(() => filtered.value.filter((row) => row.status === "rejected").length)
const approved = computed(() => filtered.value.filter((row) => row.status === "approved" || row.status === "paid").length)
const pending = computed(() => filtered.value.filter((row) => row.status === "pending").length)
const decided = computed(() => filtered.value.filter((row) => statuses.includes(row.status)).length)
const approvalRate = computed(() => (decided.value ? `${Math.round((approved.value / decided.value) * 100)}%` : "—"))
const conversionRate = computed(() => {
  if (!clicks.data.value) return "—"
  const start = rangeFrom.value <= rangeTo.value ? rangeFrom.value : rangeTo.value
  const end = rangeFrom.value <= rangeTo.value ? rangeTo.value : rangeFrom.value
  const clicksInRange = clicks.data.value.data.filter((row) => {
    const key = dayKey(row.occurred_at)
    return key >= start && key <= end
  }).length
  if (!clicksInRange) return "—"
  return `${Math.round((filtered.value.length / clicksInRange) * 1000) / 10}%`
})
const publisherName = computed(() => {
  const map = new Map((publishers.data.value?.data ?? []).map((row) => [row.id, row.name]))
  return (id: string) => map.get(id) || (id ? `${id.slice(0, 8)}…` : "—")
})
const topPublishers = computed(() => {
  const totals = new Map<string, { name: string; conversions: number; commission: number }>()
  for (const row of filtered.value) {
    const id = String(row.publisher_id || "")
    if (!id) continue
    const current = totals.get(id) ?? { name: publisherName.value(id), conversions: 0, commission: 0 }
    current.conversions += 1
    current.commission += Number(row.publisher_commission) || 0
    current.name = publisherName.value(id)
    totals.set(id, current)
  }
  return [...totals.values()].sort((a, b) => b.commission - a.commission).slice(0, 5)
})
</script>
<template>
  <div class="grid gap-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <PageHeader eyebrow="Mạng affiliate" title="Hiệu quả mạng" description="Lượt click, chuyển đổi, tỷ lệ duyệt, hoa hồng Publisher và thanh toán. Doanh thu, chi trả nhà quảng cáo và hoa hồng Publisher được giữ riêng. Số cố định không bao giờ hiện thành phần trăm." />
      <Badge v-if="devTenant" tone="warning">Dữ liệu DEVELOPMENT</Badge>
    </div>
    <Alert v-if="locked" tone="warning" :title="`${moduleLabel(locked)} đang khóa`">Giấy phép chưa bật module này. API vẫn là nơi quyết định.</Alert>
    <div class="max-w-sm">
      <DateRangePicker :from="rangeFrom" :to="rangeTo" @update:from="set({ from: $event })" @update:to="set({ to: $event })" />
    </div>
    <ErrorState v-if="loadError" :title="loadError" body="Không hiển thị số liệu thay thế." />
    <LoadingState v-else-if="conversions.isPending.value" />
    <template v-else>
      <p class="text-[11px] font-medium text-muted">Lưu lượng</p>
      <div class="grid gap-2 sm:grid-cols-2 xl:grid-cols-5">
        <KpiCard label="Lượt click" :value="clickCount == null ? '…' : String(clickCount)" hint="Danh sách lượt click, hoặc mức dùng khi danh sách chưa tải xong" />
        <KpiCard label="Chuyển đổi" :value="String(filtered.length)" hint="Trong khoảng ngày đã chọn" />
        <KpiCard label="Đã duyệt" :value="String(approved)" hint="Đã duyệt hoặc đã trả trong khoảng này" />
        <KpiCard label="Chờ xử lý" :value="String(pending)" hint="Đang chờ duyệt" />
        <KpiCard label="Từ chối" :value="String(rejected)" hint="Bị từ chối trong khoảng này" />
        <KpiCard label="Tỷ lệ chuyển đổi" :value="conversionRate" hint="Chuyển đổi / lượt click trong khoảng" />
        <KpiCard label="Tỷ lệ duyệt" :value="approvalRate" hint="Đã duyệt hoặc đã trả / đã chốt" />
      </div>
      <p class="text-[11px] font-medium text-muted">Tiền</p>
      <div class="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
        <KpiCard label="Doanh thu" :value="formatMinor(sum(filtered, 'sale_amount'))" hint="Giá trị đơn" />
        <KpiCard label="Hoa hồng Publisher" :value="formatMinor(sum(filtered, 'publisher_commission'))" hint="Khoản phải trả Publisher" />
        <KpiCard label="Chưa chi" :value="usage.data.value ? formatMinor(usage.data.value.data.payable_minor) : '…'" hint="Hoa hồng chưa thanh toán" />
        <KpiCard label="Đã trả" :value="usage.data.value ? formatMinor(usage.data.value.data.paid_minor) : '…'" hint="Các khoản thanh toán đã trả" />
      </div>
      <div class="grid gap-3 lg:grid-cols-3">
        <Card class="p-4">
          <h2 class="text-sm font-semibold">Xu hướng chuyển đổi</h2>
          <p class="mb-2 text-xs text-muted">Số lượng theo ngày</p>
          <TrendBars :points="countTrend" />
        </Card>
        <Card class="p-4">
          <h2 class="text-sm font-semibold">Xu hướng doanh thu</h2>
          <p class="mb-2 text-xs text-muted">Giá trị đơn theo ngày</p>
          <TrendBars :points="trend" />
        </Card>
        <Card class="p-4">
          <h2 class="text-sm font-semibold">Xu hướng hoa hồng</h2>
          <p class="mb-2 text-xs text-muted">Hoa hồng Publisher theo ngày</p>
          <TrendBars :points="commissionTrend" />
        </Card>
      </div>
      <div class="grid gap-3 xl:grid-cols-2">
        <Card class="p-4">
          <h2 class="mb-3 text-sm font-semibold">Trạng thái chuyển đổi</h2>
          <StatusBars :points="statusPoints" />
          <p v-if="summary.isError.value" class="mt-2 text-xs text-muted">Báo cáo toàn thời gian không có trong giấy phép này. Cột trên chỉ dùng danh sách chuyển đổi.</p>
        </Card>
        <div class="grid gap-2">
          <h2 class="text-sm font-semibold">Chiến dịch hàng đầu</h2>
          <DataTable
            :rows="(usage.data.value?.data.top_campaigns ?? []) as unknown as Record<string, unknown>[]"
            :columns="[{ accessorKey: 'name', header: 'Chiến dịch' }, { accessorKey: 'conversions', header: 'Chuyển đổi' }]"
            :loading="usage.isPending.value"
            empty-title="Chưa có chiến dịch"
            empty-body="Chưa có chuyển đổi gắn với chiến dịch."
          />
        </div>
        <div class="grid gap-2">
          <h2 class="text-sm font-semibold">Publisher hàng đầu</h2>
          <DataTable
            :rows="topPublishers as unknown as Record<string, unknown>[]"
            :columns="[
              { accessorKey: 'name', header: 'Publisher' },
              { accessorKey: 'conversions', header: 'Chuyển đổi' },
              { accessorKey: 'commission', header: 'Hoa hồng', cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
            ]"
            empty-title="Chưa có Publisher"
            empty-body="Không có chuyển đổi nào trong khoảng này gắn Publisher."
          />
        </div>
        <div class="grid gap-2">
          <h2 class="text-sm font-semibold">Chuyển đổi gần đây</h2>
          <DataTable :rows="recent as unknown as Record<string, unknown>[]" :columns="recentColumns" empty-title="Chưa có chuyển đổi gần đây" empty-body="Chưa có gì trong khoảng ngày này." />
        </div>
      </div>
      <Card class="flex flex-wrap items-center justify-between gap-3 p-4">
        <div>
          <h2 class="text-sm font-semibold">Tình trạng Postback</h2>
          <p class="text-xs text-muted">Kết quả nhận được lưu theo từng chiến dịch. Màn hình này không tự tính tỷ lệ thành công.</p>
        </div>
        <Button variant="outline" type="button" @click="navigateTo('/app/postback')">Xem Postback</Button>
      </Card>
    </template>
  </div>
</template>
