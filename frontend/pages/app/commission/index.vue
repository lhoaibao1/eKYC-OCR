<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { payoutBadge, payoutLabel, shortId, statusBadge } from "~/lib/affiliate/present"
import { formatStamp } from "~/lib/format/date"
import { formatMinor } from "~/lib/format/money"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const names = useNetworkNames()
const earnings = useQuery({
  queryKey: ["/api/v1/finance/earnings"],
  queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/finance/earnings"),
})
const conversions = useQuery({
  queryKey: ["/api/v1/conversions"],
  queryFn: () => api<{ data: { id: string; campaign_id?: string; external_order_id?: string }[] }>("/api/v1/conversions"),
})
const campaigns = useQuery({
  queryKey: ["/api/v1/campaigns"],
  queryFn: () => api<{ data: { id: string; name: string; commission: unknown }[] }>("/api/v1/campaigns"),
})
function conversionOf(id: unknown) {
  return conversions.data.value?.data.find((row) => row.id === String(id ?? ""))
}
function campaignOf(id: unknown) {
  return campaigns.data.value?.data.find((row) => row.id === String(id ?? ""))
}
const rows = computed(() =>
  (earnings.data.value?.data ?? []).map((row) => {
    const conversion = conversionOf(row.conversion_id)
    const campaign = campaignOf(conversion?.campaign_id)
    return {
      ...row,
      campaign_name: campaign?.name || "—",
      order_id: conversion?.external_order_id || shortId(row.conversion_id),
      rule: campaign?.commission,
    }
  }),
)
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Hoa hồng" title="Hoa hồng Publisher" description="Khoản ghi nhận từ một chuyển đổi. Cố định, phần trăm và bậc là quy tắc của chiến dịch. Số cố định là tổng đã ghi theo đơn vị nhỏ, không phải phần trăm của đơn." />
    <div class="flex flex-wrap gap-2">
      <div v-for="row in campaigns.data.value?.data ?? []" :key="row.id" class="rounded-md border border-border bg-surface px-3 py-2">
        <p class="text-[11px] font-medium text-muted">{{ row.name }}</p>
        <p class="text-sm font-medium">{{ payoutLabel(row.commission, "publisher") }}</p>
      </div>
      <p v-if="!(campaigns.data.value?.data.length)" class="text-sm text-muted">Chưa tải được quy tắc chiến dịch.</p>
    </div>
    <DataTable
      :rows="rows"
      :columns="[
        { accessorKey: 'campaign_name', header: 'Chiến dịch' },
        { id: 'publisher', header: 'Publisher', accessorFn: (row) => names.publisher(row.publisher_id) },
        { accessorKey: 'order_id', header: 'Chuyển đổi' },
        { accessorKey: 'rule', header: 'Quy tắc', cell: (info) => payoutBadge(info.getValue(), 'publisher') },
        { accessorKey: 'amount', header: 'Hoa hồng', cell: (info) => formatMinor(Number(info.getValue()) || 0) },
        { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) },
        { accessorKey: 'created_at', header: 'Tạo lúc', cell: (info) => formatStamp(info.getValue()) },
      ]"
      :loading="earnings.isPending.value"
      :error="earnings.isError.value ? 'Hoa hồng không có trong giấy phép này.' : ''"
      empty-title="Chưa có hoa hồng"
      empty-body="Chưa ghi nhận khoản hoa hồng nào."
    />
  </div>
</template>
