<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"
import { statusBadge, statusLabel, statusTone } from "~/lib/affiliate/present"
import { formatMinor } from "~/lib/format/money"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const id = computed(() => String(useRoute().params.id))
const tab = ref("overview")
const publisher = useQuery({
  queryKey: computed(() => ["/api/v1/publishers", id.value]),
  queryFn: () => api<{ data: Record<string, unknown> }>(`/api/v1/publishers/${id.value}`),
})
const links = useQuery({ queryKey: ["/api/v1/tracking-links"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/tracking-links") })
const clicks = useQuery({ queryKey: ["/api/v1/clicks"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/clicks") })
const conversions = useQuery({ queryKey: ["/api/v1/conversions"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/conversions") })
const earnings = useQuery({ queryKey: ["/api/v1/finance/earnings"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/finance/earnings") })
const payouts = useQuery({ queryKey: ["/api/v1/payouts"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/payouts") })
const row = computed(() => publisher.data.value?.data)
const ownLinks = computed(() => (links.data.value?.data ?? []).filter((item) => item.publisher_id === id.value))
const ownClicks = computed(() => (clicks.data.value?.data ?? []).filter((item) => item.publisher_id === id.value))
const ownConversions = computed(() => (conversions.data.value?.data ?? []).filter((item) => item.publisher_id === id.value))
const ownEarnings = computed(() => (earnings.data.value?.data ?? []).filter((item) => item.publisher_id === id.value))
const ownPayouts = computed(() => (payouts.data.value?.data ?? []).filter((item) => item.publisher_id === id.value))
const commission = computed(() => ownConversions.value.reduce((total, item) => total + (Number(item.publisher_commission) || 0), 0))
const payable = computed(() => ownEarnings.value.filter((item) => item.status !== "paid").reduce((total, item) => total + (Number(item.amount) || 0), 0))
const paid = computed(() => ownPayouts.value.filter((item) => item.status === "paid").reduce((total, item) => total + (Number(item.amount) || 0), 0))
const rate = computed(() => (ownClicks.value.length ? `${Math.round((ownConversions.value.length / ownClicks.value.length) * 1000) / 10}%` : "—"))
const campaignsJoined = computed(() => new Set(ownLinks.value.map((item) => String(item.campaign_id))).size)
const error = computed(() => (publisher.error.value instanceof ApiError ? localizeMessage(publisher.error.value.message) : publisher.isError.value ? "Không mở được Publisher." : ""))
</script>
<template>
  <div class="grid gap-4">
    <ErrorState v-if="error" :title="error" body="Không hiển thị Publisher thay thế." />
    <LoadingState v-else-if="publisher.isPending.value" />
    <template v-else-if="row">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <PageHeader eyebrow="Publisher" :title="String(row.name)" :description="String(row.email || 'Đối tác affiliate. Không phải nhân sự nội bộ.')" />
        <Badge :tone="statusTone(String(row.status || ''))">{{ statusLabel(row.status) }}</Badge>
      </div>
      <div class="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
        <KpiCard label="Chiến dịch đã tham gia" :value="String(campaignsJoined)" hint="Chiến dịch khác nhau trên link theo dõi" />
        <KpiCard label="Lượt click" :value="String(ownClicks.length)" />
        <KpiCard label="Chuyển đổi" :value="String(ownConversions.length)" />
        <KpiCard label="Tỷ lệ chuyển đổi" :value="rate" hint="Chuyển đổi / lượt click" />
        <KpiCard label="Hoa hồng" :value="formatMinor(commission)" hint="Từ chuyển đổi" />
        <KpiCard label="Chưa chi" :value="earnings.isError.value ? '—' : formatMinor(payable)" hint="Hoa hồng chưa đánh dấu đã trả" />
        <KpiCard label="Đã trả" :value="payouts.isError.value ? '—' : formatMinor(paid)" hint="Các dòng thanh toán đã trả" />
      </div>
      <Tabs v-model="tab">
        <TabsList class="flex h-auto flex-wrap">
          <TabsTrigger value="overview">Tổng quan</TabsTrigger>
          <TabsTrigger value="links">Link theo dõi</TabsTrigger>
          <TabsTrigger value="clicks">Lượt click</TabsTrigger>
          <TabsTrigger value="conversions">Chuyển đổi</TabsTrigger>
          <TabsTrigger value="commission">Hoa hồng</TabsTrigger>
          <TabsTrigger value="postback">Postback</TabsTrigger>
          <TabsTrigger value="finance">Tài chính</TabsTrigger>
        </TabsList>
        <TabsContent value="overview" class="mt-4">
          <Card class="grid gap-2 p-4 text-sm">
            <p>Nhóm {{ row.group_code || "—" }}</p>
            <p>Trạng thái <Badge :tone="statusTone(String(row.status || ''))">{{ statusLabel(row.status) }}</Badge></p>
          </Card>
        </TabsContent>
        <TabsContent value="links" class="mt-4">
          <DataTable :rows="ownLinks" :columns="[{ accessorKey: 'code', header: 'Mã ngắn' }, { accessorKey: 'campaign_id', header: 'Chiến dịch' }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" empty-title="Chưa có link" empty-body="Publisher này chưa có link theo dõi." />
        </TabsContent>
        <TabsContent value="clicks" class="mt-4">
          <DataTable :rows="ownClicks" :columns="[{ accessorKey: 'click_id', header: 'Mã click' }, { accessorKey: 'campaign_id', header: 'Chiến dịch' }, { accessorKey: 'destination', header: 'Trang đích' }]" empty-title="Chưa có lượt click" empty-body="Chưa có lượt click gắn với Publisher này." />
        </TabsContent>
        <TabsContent value="conversions" class="mt-4">
          <DataTable :rows="ownConversions" :columns="[{ accessorKey: 'external_order_id', header: 'Mã đơn' }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }, { accessorKey: 'publisher_commission', header: 'Hoa hồng', cell: (info) => formatMinor(Number(info.getValue()) || 0) }]" empty-title="Chưa có chuyển đổi" empty-body="Chưa có chuyển đổi gắn với Publisher này." />
        </TabsContent>
        <TabsContent value="commission" class="mt-4">
          <DataTable :rows="ownEarnings" :columns="[{ accessorKey: 'conversion_id', header: 'Chuyển đổi' }, { accessorKey: 'amount', header: 'Hoa hồng', cell: (info) => formatMinor(Number(info.getValue()) || 0) }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" :error="earnings.isError.value ? 'Hoa hồng không có trong giấy phép này.' : ''" empty-title="Chưa có hoa hồng" empty-body="Chưa ghi nhận khoản hoa hồng nào." />
        </TabsContent>
        <TabsContent value="postback" class="mt-4">
          <Card class="p-4 text-sm">URL Postback của Publisher: {{ row.postback_url || "Chưa đặt" }}. Việc gửi đi do tiến trình nền xử lý. Màn hình này chỉ hiện URL đang lưu trên hồ sơ Publisher.</Card>
        </TabsContent>
        <TabsContent value="finance" class="mt-4">
          <DataTable :rows="ownPayouts" :columns="[{ accessorKey: 'amount', header: 'Thanh toán', cell: (info) => formatMinor(Number(info.getValue()) || 0) }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" :error="payouts.isError.value ? 'Thanh toán cần quyền payments.' : ''" empty-title="Chưa có thanh toán" empty-body="Chưa chi trả cho Publisher này." />
        </TabsContent>
      </Tabs>
    </template>
  </div>
</template>
