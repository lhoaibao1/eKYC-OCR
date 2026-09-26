<script setup lang="ts">
definePageMeta({ layout: "control", middleware: ["platform"] })
</script>
<template>
  <div class="grid gap-4">
    <h1 class="text-2xl font-semibold">Billing</h1>
    <EmptyState title="Billing" body="Subscriptions are recorded with licenses. No payment provider is connected, and no invoices are fabricated." />
  </div>
</template>
