<script setup lang="ts">
definePageMeta({ layout: "control", middleware: ["platform"] })
</script>
<template>
  <div class="grid gap-4">
    <h1 class="text-2xl font-semibold">Licenses</h1>
    <EmptyState title="Licenses" body="Issue a license with POST /api/v1/control/licenses. Enforcement is server-side. This page does not invent subscription invoices." />
  </div>
</template>
