<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"
import { payoutLabel, shortId, statusBadge, statusLabel, statusTone } from "~/lib/affiliate/present"
import { formatStamp } from "~/lib/format/date"
import { formatMinor } from "~/lib/format/money"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const route = useRoute()
const id = computed(() => String(route.params.id))
const tab = ref("overview")
const campaign = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", id.value]),
  queryFn: () => api<{ data: Record<string, unknown> }>(`/api/v1/campaigns/${id.value}`),
})
const memberships = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", id.value, "memberships"]),
  queryFn: () => api<{ data: Record<string, unknown>[] }>(`/api/v1/campaigns/${id.value}/memberships`),
})
const postbacks = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", id.value, "postbacks"]),
  queryFn: () => api<{ data: { id: string; result: string; error: string }[] }>(`/api/v1/campaigns/${id.value}/postbacks`),
})
const links = useQuery({
  queryKey: ["/api/v1/tracking-links"],
  queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/tracking-links"),
})
const conversions = useQuery({
  queryKey: ["/api/v1/conversions"],
  queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/conversions"),
})
const clicks = useQuery({
  queryKey: ["/api/v1/clicks"],
  queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/clicks"),
})
const projects = useQuery({
  queryKey: ["/api/v1/projects"],
  queryFn: () => api<{ data: { id: string; name: string; advertiser_id: string }[] }>("/api/v1/projects"),
})
const row = computed(() => campaign.data.value?.data)
const advertisers = useQuery({
  queryKey: ["/api/v1/advertisers"],
  queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/advertisers"),
})
const project = computed(() => projects.data.value?.data.find((item) => item.id === row.value?.project_id))
const advertiserName = computed(() => advertisers.data.value?.data.find((item) => item.id === project.value?.advertiser_id)?.name || "—")
const ownLinks = computed(() => (links.data.value?.data ?? []).filter((item) => item.campaign_id === id.value))
const ownConversions = computed(() => (conversions.data.value?.data ?? []).filter((item) => item.campaign_id === id.value))
const ownClicks = computed(() => (clicks.data.value?.data ?? []).filter((item) => item.campaign_id === id.value))
const activePublishers = computed(() => (memberships.data.value?.data ?? []).filter((item) => item.status === "approved").length)
const revenue = computed(() => ownConversions.value.reduce((total, item) => total + (Number(item.sale_amount) || 0), 0))
const commission = computed(() => ownConversions.value.reduce((total, item) => total + (Number(item.publisher_commission) || 0), 0))
const error = computed(() => (campaign.error.value instanceof ApiError ? localizeMessage(campaign.error.value.message) : campaign.isError.value ? "Không mở được chiến dịch." : ""))
const tabs = [
  { id: "overview", label: "Tổng quan" },
  { id: "tracking", label: "Theo dõi" },
  { id: "publishers", label: "Publisher" },
  { id: "commission", label: "Hoa hồng" },
  { id: "postback", label: "Postback" },
  { id: "conversions", label: "Chuyển đổi" },
  { id: "reports", label: "Báo cáo" },
  { id: "settings", label: "Cài đặt" },
]
</script>
<template>
  <div class="grid gap-4">
    <ErrorState v-if="error" :title="error" body="Không hiển thị chiến dịch thay thế." />
    <LoadingState v-else-if="campaign.isPending.value" />
    <template v-else-if="row">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <PageHeader eyebrow="Chiến dịch" :title="String(row.name)" description="Bàn làm việc của chương trình này: ai được chạy, theo dõi thế nào, trả bao nhiêu và đã chuyển đổi gì." />
        <Badge :tone="statusTone(String(row.status || ''))">{{ statusLabel(row.status) }}</Badge>
      </div>
      <div class="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
        <KpiCard label="Lượt click" :value="clicks.isPending.value ? '…' : String(ownClicks.length)" hint="Trên chiến dịch này" />
        <KpiCard label="Chuyển đổi" :value="conversions.isPending.value ? '…' : String(ownConversions.length)" hint="Trên chiến dịch này" />
        <KpiCard label="Doanh thu" :value="formatMinor(revenue)" hint="Giá trị đơn" />
        <KpiCard label="Publisher đã duyệt" :value="memberships.isPending.value ? '…' : String(activePublishers)" hint="Lượt tham gia đã duyệt" />
      </div>
      <Tabs v-model="tab">
        <TabsList class="flex h-auto flex-wrap">
          <TabsTrigger v-for="item in tabs" :key="item.id" :value="item.id">{{ item.label }}</TabsTrigger>
        </TabsList>
        <TabsContent value="overview" class="mt-4 grid gap-3">
          <Card class="grid gap-2 p-4 text-sm">
            <p><span class="text-muted">Dự án</span> · {{ project?.name || shortId(row.project_id) }}</p>
            <p><span class="text-muted">Nhà quảng cáo</span> · {{ advertiserName }}</p>
            <p><span class="text-muted">URL đích</span> · {{ row.destination_url }}</p>
            <p><span class="text-muted">Tham gia</span> · {{ row.eligibility === "open" ? "Mở" : "Cần duyệt" }}</p>
            <p><span class="text-muted">Mức trả Publisher</span> · {{ payoutLabel(row.commission, "publisher") }}</p>
            <p><span class="text-muted">Chi trả nhà quảng cáo</span> · {{ payoutLabel(row.commission, "advertiser") }}</p>
          </Card>
        </TabsContent>
        <TabsContent value="tracking" class="mt-4">
          <DataTable :rows="ownLinks" :columns="[{ accessorKey: 'code', header: 'Mã ngắn' }, { accessorKey: 'publisher_id', header: 'Publisher' }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" :loading="links.isPending.value" empty-title="Chưa có link theo dõi" empty-body="Tạo link ở mục Link theo dõi." />
        </TabsContent>
        <TabsContent value="publishers" class="mt-4">
          <DataTable :rows="memberships.data.value?.data ?? []" :columns="[{ accessorKey: 'publisher_id', header: 'Publisher' }, { accessorKey: 'status', header: 'Tham gia', cell: (info) => statusBadge(info.getValue()) }]" :loading="memberships.isPending.value" empty-title="Chưa có Publisher" empty-body="Lưu một lượt tham gia để gắn Publisher vào chiến dịch này." />
        </TabsContent>
        <TabsContent value="commission" class="mt-4">
          <Card class="grid gap-2 p-4 text-sm">
            <p>Publisher · {{ payoutLabel(row.commission, "publisher") }}</p>
            <p>Nhà quảng cáo · {{ payoutLabel(row.commission, "advertiser") }}</p>
            <p class="text-muted">Cố định là số tiền theo đồng. Phần trăm là bps chia 100. Hai cách này không giống nhau.</p>
            <p>Hoa hồng Publisher đã ghi · {{ formatMinor(commission) }}</p>
          </Card>
        </TabsContent>
        <TabsContent value="postback" class="mt-4 grid gap-2">
          <p class="text-xs text-muted">Token chỉ trả về một lần khi tạo chiến dịch và không lưu dạng đọc được. Các sự kiện bên dưới là những gì API đã lưu.</p>
          <DataTable :rows="postbacks.data.value?.data ?? []" :columns="[{ accessorKey: 'result', header: 'Kết quả', cell: (info) => statusBadge(info.getValue()) }, { accessorKey: 'error', header: 'Lỗi gần nhất' }]" :loading="postbacks.isPending.value" empty-title="Chưa có sự kiện Postback" empty-body="Chiến dịch này chưa nhận Postback." />
        </TabsContent>
        <TabsContent value="conversions" class="mt-4">
          <DataTable :rows="ownConversions" :columns="[{ accessorKey: 'external_order_id', header: 'Mã đơn' }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }, { accessorKey: 'sale_amount', header: 'Doanh thu', cell: (info) => formatMinor(Number(info.getValue()) || 0) }, { accessorKey: 'publisher_commission', header: 'Hoa hồng', cell: (info) => formatMinor(Number(info.getValue()) || 0) }, { accessorKey: 'created_at', header: 'Tạo lúc', cell: (info) => formatStamp(info.getValue()) }]" :loading="conversions.isPending.value" empty-title="Chưa có chuyển đổi" empty-body="Chiến dịch này chưa có chuyển đổi." />
        </TabsContent>
        <TabsContent value="reports" class="mt-4">
          <Card class="grid gap-2 p-4 text-sm">
            <p>Lượt click {{ ownClicks.length }} · Chuyển đổi {{ ownConversions.length }} · Doanh thu {{ formatMinor(revenue) }} · Hoa hồng {{ formatMinor(commission) }}</p>
            <NuxtLink class="text-accent" to="/app/reports/campaigns">Mở báo cáo chiến dịch</NuxtLink>
          </Card>
        </TabsContent>
        <TabsContent value="settings" class="mt-4">
          <Card class="grid gap-2 p-4 text-sm">
            <p>Mã đường dẫn {{ row.slug }}</p>
            <p>Giới hạn chuyển đổi {{ row.conversion_cap }}</p>
            <p class="text-muted">Đổi trạng thái vẫn đi qua API chiến dịch. Bàn này không thêm cài đặt không có trên API.</p>
          </Card>
        </TabsContent>
      </Tabs>
    </template>
  </div>
</template>
