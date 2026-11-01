<script setup lang="ts">
// Hệ thống → Phát hành, on UAT only (owner, 2026-10-26: "chỉ có trên UAT thôi, vì UAT quyết định việc phát hành bản
// mới nhất"). The release console itself is its own small service at /phat-hanh (backend/server/release_console.go),
// so it keeps working even when the build under test is broken; this page shows it inside the app. On Prod it sends
// you to the version history.
definePageMeta({ layout: "tenant", middleware: ["tenant", () => { if (import.meta.client && !location.host.startsWith("uat-")) return navigateTo("/setting/versions", { replace: true }) }] })
</script>
<template>
  <iframe class="rel" src="/phat-hanh/" title="Phát hành UAT → Prod" />
</template>
<style scoped>
.rel { display: block; width: 100%; height: calc(100dvh - 120px); min-height: 640px; border: 0; border-radius: 16px; background: transparent; }
@media (max-width: 767px) { .rel { height: calc(100dvh - 60px); border-radius: 0; } }
</style>
