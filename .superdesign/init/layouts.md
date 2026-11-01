# Layouts
Đối soát host (doisoat.3rdvn.io.vn) has no HUB shell: login page draws its own frame; the report (pages/bi.vue) draws a Power-BI frame (dark top bar #1B1A19, white action bar, left page nav, canvas #EAEAEA).

### `frontend/layouts/bi.vue`
```vue
<script setup lang="ts">
// The report on doisoat.3rdvn.io.vn draws its whole frame itself (pages/bi.vue): no HUB menu, no top bar.
useHead({ title: "Đối soát" })
</script>
<template>
  <slot />
</template>
```

### `frontend/middleware/doisoat-host.global.ts`
```vue
// doisoat.3rdvn.io.vn (owner, 2026-10-30): only the Đối soát report lives there (pages/bi.vue, its own frame, desktop),
// never the HUB. Signing in works as on app.3rdvn.io.vn; every other page leads back to the report.
const open = ["/bi", "/unc", "/auth/", "/reset-password", "/privacy", "/terms", "/setting/security"]
export default defineNuxtRouteMiddleware((to) => {
  if (!import.meta.client || !window.location.hostname.startsWith("doisoat.")) return
  if(to.path==='/auth/login')return navigateTo({path:'/auth/reconcile',query:to.query},{replace:true})
  if (!open.some((p) => to.path.startsWith(p))) return navigateTo({ path: "/bi" }, { replace: true })
})
```

### `frontend/pages/bi.vue` (frame render, lines 282-300)
```vue
<template>
  <div class="bi">
    <header class="bi-top">
      <div class="bi-top__l"><Grid3x3 :size="18" class="bi-waffle" /><b>{{ brand }}</b><span class="bi-sep">›</span><span>Đối soát</span><small v-if="data?.generated_at">Cập nhật {{new Date(data.generated_at).toLocaleTimeString('vi-VN')}}</small><span v-if="uat" class="bi-uat">UAT</span></div>
      <div class="bi-top__r"><span class="bi-who">{{ session.user?.display_name || session.user?.email }}</span><button type="button" class="bi-topbtn" title="Đăng xuất" @click="signOut"><LogOut :size="16" /></button></div>
    </header>
    <div class="bi-actions">
      <button type="button" @click="refresh"><RefreshCw :size="15" /> Làm mới</button>
      <button v-if="isReportPage" type="button" :disabled="!data || !canRead || query.isFetching.value || query.isError.value || exporting" @click="exportXlsx"><Download :size="15" /> Xuất báo cáo đối soát</button>
      <button v-if="isReportPage" type="button" :disabled="!anyFilter" @click="resetFilters"><RotateCcw :size="15" /> Đặt lại bộ lọc</button>
      <span class="bi-actions__sp" />
      <div v-if="isReportPage" class="bi-period"><BiSlicer label="Kỳ báo cáo" :model-value="[period]" :options="[{value:'all',label:'Tất cả thời gian'},{value:'months',label:'Theo tháng duyệt'}]" :multiple="false" :clearable="false" @update:model-value="period=$event[0]||period"/></div>
      <div v-if="isReportPage&&period==='months'" class="bi-period"><span>Tháng duyệt từ</span><BiSlicer label="Từ tháng duyệt" :options="monthOptions" :model-value="[from]" :multiple="false" :clearable="false" @update:model-value="from=$event[0]||from"/></div>
      <div v-if="isReportPage&&period==='months'" class="bi-period"><span>đến</span><BiSlicer label="Đến tháng duyệt" :options="monthOptions" :model-value="[to]" :multiple="false" :clearable="false" @update:model-value="to=$event[0]||to"/></div>
      <button v-if="isReportPage" type="button" :class="{ 'is-on': paneOpen }" @click="paneOpen = !paneOpen"><Filter :size="15" /> Bộ lọc</button>
    </div>

    <div class="bi-body" :class="{ 'no-nav': !navOpen, 'no-pane': !showPane }">
      <nav class="bi-nav" aria-label="Trang">
```
