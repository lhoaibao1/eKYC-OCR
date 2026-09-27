<script setup lang="ts">
definePageMeta({ layout: "control", middleware: ["platform"] })
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Điều hành" title="Hóa đơn" />
    <EmptyState title="Hóa đơn" body="Gói thuê được ghi cùng giấy phép. Chưa nối nhà cung cấp thanh toán và không bịa hóa đơn." />
  </div>
</template>
