<script setup lang="ts">
import { h } from "vue"
import { NuxtLink } from "#components"
import { useQuery } from "@tanstack/vue-query"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"
import { shortId, statusBadge, statusLabel, statusTone } from "~/lib/affiliate/present"
import { formatMinor } from "~/lib/format/money"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const id = computed(() => String(useRoute().params.id))
const tab = ref("connection")
const advertiser = useQuery({
  queryKey: computed(() => ["/api/v1/advertisers", id.value]),
  queryFn: () => api<{ data: Record<string, unknown> }>(`/api/v1/advertisers/${id.value}`),
})
const projects = useQuery({ queryKey: ["/api/v1/projects"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/projects") })
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/campaigns") })
const conversions = useQuery({ queryKey: ["/api/v1/conversions"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/conversions") })
const row = computed(() => advertiser.data.value?.data)
const ownProjects = computed(() => (projects.data.value?.data ?? []).filter((item) => item.advertiser_id === id.value))
const projectIds = computed(() => new Set(ownProjects.value.map((item) => item.id)))
const ownCampaigns = computed(() => (campaigns.data.value?.data ?? []).filter((item) => projectIds.value.has(item.project_id)))
const campaignIds = computed(() => new Set(ownCampaigns.value.map((item) => item.id)))
const ownConversions = computed(() => (conversions.data.value?.data ?? []).filter((item) => campaignIds.value.has(item.campaign_id)))
const revenue = computed(() => ownConversions.value.reduce((total, item) => total + (Number(item.sale_amount) || 0), 0))
const payout = computed(() => ownConversions.value.reduce((total, item) => total + (Number(item.advertiser_payout) || 0), 0))
const error = computed(() => (advertiser.error.value instanceof ApiError ? localizeMessage(advertiser.error.value.message) : advertiser.isError.value ? "Không mở được nhà quảng cáo." : ""))
</script>
<template>
  <div class="grid gap-4">
    <ErrorState v-if="error" :title="error" body="Không hiển thị nhà quảng cáo thay thế." />
    <LoadingState v-else-if="advertiser.isPending.value" />
    <template v-else-if="row">
      <PageHeader eyebrow="Nhà quảng cáo" :title="String(row.name)" description="Nhà quảng cáo cung cấp chương trình. Dự án giữ phần tích hợp. Chiến dịch là thứ Publisher chạy." />
      <div class="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
        <KpiCard label="Kết nối" :value="statusLabel(row.integration_status || row.status || '—')" hint="Trạng thái tích hợp từ API" />
        <KpiCard label="Dự án" :value="String(ownProjects.length)" hint="Nhóm dưới nhà quảng cáo này" />
        <KpiCard label="Chiến dịch" :value="String(ownCampaigns.length)" hint="Chương trình trên các dự án đó" />
        <KpiCard label="Doanh thu" :value="formatMinor(revenue)" hint="Giá trị đơn của chuyển đổi liên quan" />
      </div>
      <Tabs v-model="tab">
        <TabsList class="flex h-auto flex-wrap">
          <TabsTrigger value="connection">Kết nối</TabsTrigger>
          <TabsTrigger value="projects">Dự án</TabsTrigger>
          <TabsTrigger value="campaigns">Chiến dịch</TabsTrigger>
          <TabsTrigger value="conversions">Chuyển đổi</TabsTrigger>
          <TabsTrigger value="payout">Chi trả</TabsTrigger>
        </TabsList>
        <TabsContent value="connection" class="mt-4">
          <Card class="grid gap-2 p-4 text-sm">
            <p>Trạng thái <Badge :tone="statusTone(String(row.status || ''))">{{ statusLabel(row.status) }}</Badge></p>
            <p>Tích hợp <Badge :tone="statusTone(String(row.integration_status || ''))">{{ statusLabel(row.integration_status || '—') }}</Badge></p>
            <p class="text-muted">Token Postback được cấp trên chiến dịch, không lưu trên nhà quảng cáo. API License nằm ở màn API của doanh nghiệp.</p>
          </Card>
        </TabsContent>
        <TabsContent value="projects" class="mt-4">
          <DataTable :rows="ownProjects" :columns="[{ accessorKey: 'name', header: 'Dự án', cell: (info) => h(NuxtLink, { to: `/app/projects/${info.row.original.id}`, class: 'text-accent' }, () => String(info.getValue() ?? '')) }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" empty-title="Chưa có dự án" empty-body="Nhà quảng cáo này chưa có dự án." />
        </TabsContent>
        <TabsContent value="campaigns" class="mt-4">
          <DataTable :rows="ownCampaigns" :columns="[{ accessorKey: 'name', header: 'Chiến dịch', cell: (info) => h(NuxtLink, { to: `/app/campaigns/${info.row.original.id}`, class: 'text-accent' }, () => String(info.getValue() ?? '')) }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" empty-title="Chưa có chiến dịch" empty-body="Chưa có chiến dịch trên dự án của nhà quảng cáo này." />
        </TabsContent>
        <TabsContent value="conversions" class="mt-4">
          <DataTable :rows="ownConversions" :columns="[{ accessorKey: 'external_order_id', header: 'Mã đơn' }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }, { accessorKey: 'sale_amount', header: 'Doanh thu', cell: (info) => formatMinor(Number(info.getValue()) || 0) }]" empty-title="Chưa có chuyển đổi" empty-body="Chưa có chuyển đổi đi qua chiến dịch của nhà quảng cáo này." />
        </TabsContent>
        <TabsContent value="payout" class="mt-4">
          <Card class="p-4 text-sm">Chi trả nhà quảng cáo đã ghi trên các chuyển đổi đó: {{ formatMinor(payout) }}. {{ shortId(id) }}</Card>
        </TabsContent>
      </Tabs>
    </template>
  </div>
</template>
