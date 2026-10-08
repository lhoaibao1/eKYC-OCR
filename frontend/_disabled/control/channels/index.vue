<script setup lang="ts">
definePageMeta({ layout: "control", middleware: ["platform"] })
const rows = [
  { channel: "INTERNAL", who: "3RDVN, môi trường chính thức" },
  { channel: "UAT", who: "Kiểm thử trước khi duyệt" },
  { channel: "DEMO", who: "Bản 3RDVN chọn để demo" },
  { channel: "PARTNER", who: "Cài đặt của đối tác, chỉ sau khi đã phát hành" },
]
const columns = [
  { accessorKey: "channel", header: "Kênh" },
  { accessorKey: "who", header: "Dùng cho" },
]
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="3RDVN CONTROL" title="Kênh" description="Chính sách phân phối của 3RDVN HUB. Đối tác không nhận INTERNAL, UAT hay bản -rc." />
    <DataTable :rows="rows" :columns="columns" />
  </div>
</template>
