<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { statusBadge, statusLabel, statusTone } from "~/lib/affiliate/present"
import { formatMinor } from "~/lib/format/money"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const ledger = useQuery({
  queryKey: ["/api/v1/finance/ledger"],
  queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/finance/ledger"),
})
const kinds = ["earning", "clawback", "adjustment", "payout"]
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Sổ hoa hồng" title="Sổ hoa hồng" description="Dòng tiền đã ghi. Các loại được giữ riêng: ghi nhận, thu hồi, điều chỉnh, chi trả. Danh sách không có ngày, Publisher, chiến dịch hay mã chuyển đổi, nên không thêm cột bịa." />
    <div class="flex flex-wrap gap-2">
      <Badge v-for="kind in kinds" :key="kind" :tone="statusTone(kind)">{{ statusLabel(kind) }}</Badge>
    </div>
    <DataTable table-key="ledger" export-name="Sổ cái"
      :rows="ledger.data.value?.data ?? []"
      :columns="[
        { accessorKey: 'kind', header: 'Loại bút toán', cell: (info) => statusBadge(info.getValue()) },
        { accessorKey: 'publisher_amount', header: 'Tiền Publisher', cell: (info) => formatMinor(Number(info.getValue()) || 0) },
        { accessorKey: 'advertiser_amount', header: 'Tiền Advertiser', cell: (info) => formatMinor(Number(info.getValue()) || 0) },
        { accessorKey: 'network_amount', header: 'Tiền mạng', cell: (info) => formatMinor(Number(info.getValue()) || 0) },
        { accessorKey: 'idempotency_key', header: 'Mã tham chiếu' },
      ]"
      :loading="ledger.isPending.value"
      :error="ledger.isError.value ? 'Sổ hoa hồng không có trong giấy phép này.' : ''"
      empty-title="Chưa có bút toán"
      empty-body="Chưa ghi nhận, thu hồi, điều chỉnh hay chi trả."
    />
  </div>
</template>
