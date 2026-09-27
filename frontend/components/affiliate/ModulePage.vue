<script setup lang="ts">
import { formatDay } from "~/lib/format/date"
import { moduleLabel, planLabel, statusLabel } from "~/lib/copy"

const props = defineProps<{ title: string; module: string }>()
const tenant = useTenantStore()
const { moduleEnabled } = useAccess()
const locked = computed(() => !moduleEnabled(props.module))
const expiry = computed(() => formatDay(tenant.context?.license?.expires_at))
</script>
<template>
  <div class="grid gap-4">
    <PageHeader :eyebrow="moduleLabel(props.module)" :title="title" />
    <Alert v-if="tenant.context?.license" tone="info" :title="`Giấy phép ${statusLabel(tenant.context.license.effective_status || '')}`">
      Gói {{ planLabel(tenant.context.license.plan_code || "") || "chưa gắn" }}<span v-if="expiry"> · hết hạn {{ expiry }}</span>
    </Alert>
    <EmptyState
      v-if="locked"
      title="Module đang khóa"
      body="Giấy phép trên máy chủ chưa bật module này. Ẩn trên menu không thay thế quyền trên API."
    />
    <EmptyState v-else title="Chưa mở ở giai đoạn này" body="Đây là vị trí đã cấp phép. Màn hình không bịa đơn hàng, lượt click hay số tiền." />
  </div>
</template>
