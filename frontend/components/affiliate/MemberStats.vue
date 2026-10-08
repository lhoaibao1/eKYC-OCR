<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { statusBadge } from "~/lib/affiliate/present"
import { formatMinor } from "~/lib/format/money"

// A member's affiliate numbers: links, clicks, conversions, commission and payouts.
const orderStatuses = useOrderStatuses()
const props = defineProps<{ id: string; row: Record<string, string> }>()
const list = (path: string) => useQuery({ queryKey: [path], queryFn: () => api<{ data: Record<string, unknown>[] }>(path) })
const links = list("/api/v1/tracking-links")
const clicks = list("/api/v1/clicks")
const conversions = list("/api/v1/conversions")
const earnings = list("/api/v1/finance/earnings")
const payouts = list("/api/v1/payouts")
const own = (q: ReturnType<typeof list>) => computed(() => (q.data.value?.data ?? []).filter((item) => item.publisher_id === props.id))
const ownLinks = own(links)
const ownClicks = own(clicks)
const ownConversions = own(conversions)
const ownEarnings = own(earnings)
const ownPayouts = own(payouts)
const sum = (rows: Record<string, unknown>[], field: string) => rows.reduce((t, r) => t + (Number(r[field]) || 0), 0)
const commission = computed(() => sum(ownConversions.value, "publisher_commission"))
const payable = computed(() => sum(ownEarnings.value.filter((r) => r.status !== "paid"), "amount"))
const paid = computed(() => sum(ownPayouts.value.filter((r) => r.status === "paid"), "amount"))
const rate = computed(() => (ownClicks.value.length ? `${Math.round((ownConversions.value.length / ownClicks.value.length) * 1000) / 10}%` : "—"))
const campaignsJoined = computed(() => new Set(ownLinks.value.map((item) => String(item.campaign_id))).size)
const tab = ref("links")
</script>
<template>
  <div class="grid gap-4">
    <div class="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
      <KpiCard label="Chiến dịch đã tham gia" :value="String(campaignsJoined)" />
      <KpiCard label="Lượt click" :value="String(ownClicks.length)" />
      <KpiCard label="Chuyển đổi" :value="String(ownConversions.length)" />
      <KpiCard label="Tỷ lệ chuyển đổi" :value="rate" />
      <KpiCard label="Hoa hồng" :value="formatMinor(commission)" />
      <KpiCard label="Chưa chi" :value="earnings.isError.value ? '—' : formatMinor(payable)" />
      <KpiCard label="Đã trả" :value="payouts.isError.value ? '—' : formatMinor(paid)" />
    </div>
    <Tabs v-model="tab">
      <TabsList class="flex h-auto flex-wrap">
        <TabsTrigger value="links">Link theo dõi</TabsTrigger>
        <TabsTrigger value="clicks">Lượt click</TabsTrigger>
        <TabsTrigger value="conversions">Chuyển đổi</TabsTrigger>
        <TabsTrigger value="commission">Hoa hồng</TabsTrigger>
        <TabsTrigger value="finance">Thanh toán</TabsTrigger>
      </TabsList>
      <TabsContent value="links" class="mt-4">
        <DataTable :rows="ownLinks" :columns="[{ accessorKey: 'code', header: 'Mã ngắn' }, { accessorKey: 'campaign_id', header: 'Chiến dịch' }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" empty-title="Chưa có link" empty-body="Thành viên này chưa có link theo dõi." />
      </TabsContent>
      <TabsContent value="clicks" class="mt-4">
        <DataTable :rows="ownClicks" :columns="[{ accessorKey: 'click_id', header: 'Mã click' }, { accessorKey: 'campaign_id', header: 'Chiến dịch' }, { accessorKey: 'destination', header: 'Trang đích' }]" empty-title="Chưa có lượt click" empty-body="Chưa có lượt click nào." />
      </TabsContent>
      <TabsContent value="conversions" class="mt-4">
        <DataTable :rows="ownConversions" :columns="[{ accessorKey: 'external_order_id', header: 'Mã đơn' }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => orderStatuses.badge(info.row.original) }, { accessorKey: 'publisher_commission', header: 'Hoa hồng', cell: (info) => formatMinor(Number(info.getValue()) || 0) }]" empty-title="Chưa có chuyển đổi" empty-body="Chưa có chuyển đổi nào." />
      </TabsContent>
      <TabsContent value="commission" class="mt-4">
        <DataTable :rows="ownEarnings" :columns="[{ accessorKey: 'conversion_id', header: 'Chuyển đổi' }, { accessorKey: 'amount', header: 'Hoa hồng', cell: (info) => formatMinor(Number(info.getValue()) || 0) }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" :error="earnings.isError.value ? 'Không xem được hoa hồng.' : ''" empty-title="Chưa có hoa hồng" empty-body="Chưa ghi nhận khoản hoa hồng nào." />
      </TabsContent>
      <TabsContent value="finance" class="mt-4">
        <DataTable :rows="ownPayouts" :columns="[{ accessorKey: 'amount', header: 'Thanh toán', cell: (info) => formatMinor(Number(info.getValue()) || 0) }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" :error="payouts.isError.value ? 'Không xem được thanh toán.' : ''" empty-title="Chưa có thanh toán" empty-body="Chưa chi trả cho thành viên này." />
      </TabsContent>
    </Tabs>
  </div>
</template>
