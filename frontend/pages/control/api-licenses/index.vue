<script setup lang="ts">
definePageMeta({ layout: "control", middleware: ["platform"] })
</script>
<template>
  <div class="grid gap-4">
    <h1 class="text-2xl font-semibold">API licenses</h1>
    <EmptyState title="API licenses" body="API credentials are created inside a tenant by a member with api_licenses.manage. The secret is returned once and is not stored here." />
  </div>
</template>
