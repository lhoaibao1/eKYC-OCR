<script setup lang="ts">
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const columns = [
  { accessorKey: "dossier_code", header: "Mã hồ sơ" },
  { accessorKey: "campaign_name", header: "Chiến dịch" },
  { accessorKey: "full_name", header: "Họ tên" },
  { accessorKey: "phone", header: "SĐT" },
  { accessorKey: "amount", header: "Số tiền" },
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
  <RecordPage title="TKTT" module="leads" path="/api/v1/tktt" :columns="columns" search :status-options="statuses" description="Hồ sơ TKTT. Không tạo dữ liệu mẫu." />
</template>
