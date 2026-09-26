<script setup lang="ts">
definePageMeta({ layout: "control", middleware: ["platform"] })
</script>
<template>
  <div class="grid gap-4">
    <h1 class="text-2xl font-semibold">Usage</h1>
    <EmptyState title="Usage" body="Usage counters are queried by tenant and window from GET /api/v1/control/usage. There is no sample traffic." />
  </div>
</template>
