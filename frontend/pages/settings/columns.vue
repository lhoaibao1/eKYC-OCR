<script setup lang="ts">
import { ChevronRight, Columns3 } from "lucide-vue-next"

// Every list in the app has its own column choice (the "Cột" button above the table, Admin only). This page
// lists them; opening one shows the table with the chooser already open.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const { can, visibility } = useAccess()
const tables = [
  { label: "Thành viên", to: "/user_manager/members", module: "publishers", permission: "publishers.read" },
  { label: "Đơn hàng", to: "/report/orders", module: "conversions", permission: "conversions.read" },
  { label: "Click", to: "/report/clicks", module: "clicks", permission: "clicks.read" },
  { label: "Lead", to: "/report/leads", module: "leads", permission: "leads.read" },
  { label: "Báo mất đơn", to: "/report/lost-orders", module: "lost_orders" },
  { label: "Link theo dõi", to: "/tracking", module: "tracking" },
  { label: "Hoa hồng", to: "/payment/commission", module: "finance", permission: "finance.read" },
  { label: "Thanh toán", to: "/payment/payouts", module: "payments", permission: "payments.manage" },
  { label: "Advertiser", to: "/partner/advertisers", module: "advertisers", permission: "advertisers.read" },
  { label: "Dự án", to: "/partner/projects", module: "projects", permission: "projects.read" },
  { label: "Thông báo", to: "/notifications", module: "notifications", permission: "notifications.read" },
]
const shown = computed(() => tables.filter((t) => visibility(t) !== "hide"))
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Cài đặt" title="Cột hiển thị" description="Chọn cột và thứ tự cột cho từng bảng. Áp dụng cho mọi người trong đơn vị." />
    <p v-if="!can('settings.manage')" class="nova-card cols-muted">Chỉ người có quyền cài đặt mới đổi được cột.</p>
    <div class="nova-card cols">
      <NuxtLink v-for="t in shown" :key="t.to" :to="{ path: t.to, query: { cols: '1' } }" class="cols-row">
        <Columns3 :size="17" />
        <span>{{ t.label }}</span>
        <ChevronRight :size="16" />
      </NuxtLink>
    </div>
    <p class="cols-muted">Trong mỗi bảng cũng có nút <b>Cột</b> ở góc trên bên phải để chỉnh nhanh.</p>
  </div>
</template>
<style scoped>
.cols { display: grid; grid-template-columns: repeat(auto-fill, minmax(240px, 1fr)); gap: 8px; }
.cols-row { display: flex; align-items: center; gap: 10px; padding: 12px 14px; border-radius: 12px; border: 1px solid var(--hub-line, var(--color-border-default)); color: inherit; text-decoration: none; }
.cols-row span { flex: 1; font-weight: 600; }
.cols-row:hover { border-color: var(--hub-accent, var(--color-brand)); color: var(--hub-accent, var(--color-brand)); }
.cols-muted { margin: 0; font-size: .85rem; color: var(--hub-muted, var(--color-body-subtle)); }
</style>
