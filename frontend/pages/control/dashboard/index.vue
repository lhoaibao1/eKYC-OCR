<script setup lang="ts">
definePageMeta({ layout: "control", middleware: ["platform"] })
const session = useSessionStore()
</script>
<template>
  <div class="grid gap-4">
    <h1 class="text-2xl font-semibold">Control plane</h1>
    <EmptyState title="Platform operator" :body="`Signed in as ${session.platformRole || 'unknown'}. Tenant data is not shown here.`" />
  </div>
</template>
