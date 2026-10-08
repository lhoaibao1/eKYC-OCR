<script setup lang="ts">
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const links = [
  { to: "/report/summary/campaigns", title: "Hiệu quả chiến dịch", body: "Chuyển đổi, doanh thu và hoa hồng theo chiến dịch." },
  { to: "/report/summary/publishers", title: "Hiệu quả Publisher", body: "Publisher nào mang về chuyển đổi và hoa hồng." },
  { to: "/report/summary/conversions", title: "Hiệu quả chuyển đổi", body: "Đơn, trạng thái, giá trị và hoa hồng." },
  { to: "/report/summary/revenue", title: "Doanh thu", body: "Giá trị đơn cạnh chi trả Advertiser và hoa hồng Publisher." },
]
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Báo cáo" title="Báo cáo affiliate" description="Hiệu quả của mạng. Không phải bản xuất mọi bảng." />
    <div class="grid gap-3 sm:grid-cols-2">
      <NuxtLink v-for="link in links" :key="link.to" :to="link.to" class="rounded-lg border border-border bg-surface p-4 hover:border-accent">
        <p class="font-medium">{{ link.title }}</p>
        <p class="mt-1 text-sm text-muted">{{ link.body }}</p>
      </NuxtLink>
    </div>
  </div>
</template>
