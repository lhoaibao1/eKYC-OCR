<script setup lang="ts">
import { Info } from "lucide-vue-next"

// Shown where HUB used to edit advertisers, projects and campaigns (useAdminCatalog).
defineProps<{ what?: string }>()
</script>
<template>
  <p class="amn" role="note"><Info :size="15" aria-hidden="true" /><span>{{ what || "Advertiser, dự án và chiến dịch" }} giờ quản lý tại <a href="https://admin.3rdhubvietnam.tech" target="_blank" rel="noopener">Admin</a>; sửa ở Admin, HUB tự cập nhật sau vài giây. Ở đây chỉ xem.</span></p>
</template>
<style scoped>
.amn { display: flex; gap: 8px; align-items: flex-start; margin: 0 0 12px; padding: 10px 12px; border: 1px solid var(--color-border-default); border-radius: 10px; background: var(--color-neutral-secondary, rgba(0,0,0,.03)); color: var(--color-body-subtle, inherit); font-size: .86rem; line-height: 1.45; }
.amn svg { flex: none; margin-top: 2px; }
.amn a { color: var(--hub-accent, #6d4aff); font-weight: 600; }
</style>
