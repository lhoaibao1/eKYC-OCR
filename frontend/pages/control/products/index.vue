<script setup lang="ts">
definePageMeta({ layout: "control", middleware: ["platform"] })
const rows = [{ product: "3RDVN HUB", line: "Một dòng sản phẩm" }]
const columns = [
  { accessorKey: "product", header: "Sản phẩm" },
  { accessorKey: "line", header: "Dòng" },
]
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="3RDVN CONTROL" title="Sản phẩm" description="Chỉ có 3RDVN HUB. Kênh không phải sản phẩm khác." />
    <DataTable :rows="rows" :columns="columns" />
  </div>
</template>
