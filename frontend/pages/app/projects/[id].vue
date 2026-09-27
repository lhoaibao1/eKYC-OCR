<script setup lang="ts">
import { h } from "vue"
import { NuxtLink } from "#components"
import { useQuery } from "@tanstack/vue-query"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"
import { statusBadge, statusLabel, statusTone } from "~/lib/affiliate/present"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const id = computed(() => String(useRoute().params.id))
const tab = ref("campaigns")
const project = useQuery({
  queryKey: computed(() => ["/api/v1/projects", id.value]),
  queryFn: () => api<{ data: Record<string, unknown> }>(`/api/v1/projects/${id.value}`),
})
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/campaigns") })
const advertisers = useQuery({ queryKey: ["/api/v1/advertisers"], queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/advertisers") })
const row = computed(() => project.data.value?.data)
const advertiser = computed(() => advertisers.data.value?.data.find((item) => item.id === row.value?.advertiser_id))
const ownCampaigns = computed(() => (campaigns.data.value?.data ?? []).filter((item) => item.project_id === id.value))
const error = computed(() => (project.error.value instanceof ApiError ? localizeMessage(project.error.value.message) : project.isError.value ? "Không mở được dự án." : ""))
</script>
<template>
  <div class="grid gap-4">
    <ErrorState v-if="error" :title="error" body="Không hiển thị dự án thay thế." />
    <LoadingState v-else-if="project.isPending.value" />
    <template v-else-if="row">
      <PageHeader eyebrow="Dự án" :title="String(row.name)" description="Dự án nằm giữa nhà quảng cáo và chiến dịch Publisher chạy. Tích hợp và map Postback thuộc về đây." />
      <div class="grid gap-2 sm:grid-cols-3">
        <KpiCard label="Nhà quảng cáo" :value="advertiser?.name || '—'" />
        <KpiCard label="Trạng thái" :value="statusLabel(row.status || '—')" />
        <KpiCard label="Chiến dịch" :value="String(ownCampaigns.length)" />
      </div>
      <Tabs v-model="tab">
        <TabsList>
          <TabsTrigger value="campaigns">Chiến dịch</TabsTrigger>
          <TabsTrigger value="tracking">Theo dõi</TabsTrigger>
          <TabsTrigger value="integration">Tích hợp</TabsTrigger>
        </TabsList>
        <TabsContent value="campaigns" class="mt-4">
          <DataTable :rows="ownCampaigns" :columns="[{ accessorKey: 'name', header: 'Chiến dịch', cell: (info) => h(NuxtLink, { to: `/app/campaigns/${info.row.original.id}`, class: 'font-medium text-accent' }, () => String(info.getValue() ?? '')) }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" empty-title="Chưa có chiến dịch" empty-body="Dự án này chưa có chiến dịch." />
        </TabsContent>
        <TabsContent value="tracking" class="mt-4">
          <Card class="p-4 text-sm text-muted">Link theo dõi được tạo trên chiến dịch. Mở chiến dịch để xem mã. Trạng thái: <Badge :tone="statusTone(String(row.status || ''))">{{ statusLabel(row.status) }}</Badge></Card>
        </TabsContent>
        <TabsContent value="integration" class="mt-4">
          <Card class="p-4 text-sm text-muted">Map trường được lưu qua API tích hợp của dự án. Màn hình này không bịa đầu nối mà API không trả về.</Card>
        </TabsContent>
      </Tabs>
    </template>
  </div>
</template>
