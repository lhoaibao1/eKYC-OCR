<script setup lang="ts">
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const columns = [
  { accessorKey: "dossier_code", header: "Mã hồ sơ" },
  { accessorKey: "campaign_name", header: "Chiến dịch" },
  { accessorKey: "full_name", header: "Họ tên" },
  { accessorKey: "phone", header: "SĐT" },
  { accessorKey: "amount", header: "Số tiền phê duyệt" },
  { accessorKey: "employee_code", header: "Nhân viên" },
  { accessorKey: "status", header: "Trạng thái" },
]
const statuses = [
  { label: "Chờ duyệt", value: "Chờ duyệt" },
  { label: "Đã duyệt", value: "Đã duyệt" },
  { label: "Hủy", value: "Hủy" },
  { label: "Hoàn thành", value: "Hoàn thành" },
]
</script>
<template>
  <RecordPage title="UPL" module="leads" path="/api/v1/upl" :columns="columns" search :status-options="statuses" description="Hồ sơ UPL của doanh nghiệp. Danh sách trống nếu chưa có hồ sơ thật." />
</template>
