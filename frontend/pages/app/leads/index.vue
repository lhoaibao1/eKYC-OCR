<script setup lang="ts">
import { statusBadge } from "~/lib/affiliate/present"
import { conversionStatuses } from "~/lib/options"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const columns = [
  { accessorKey: "external_order_id", header: "Mã đơn" },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "publisher_commission", header: "Hoa hồng Publisher" },
]
</script>
<template>
  <RecordPage title="Lead" module="leads" path="/api/v1/leads" :columns="columns" search :status-options="conversionStatuses" />
</template>
