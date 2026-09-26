<script setup lang="ts">
definePageMeta({ layout: "control", middleware: ["platform"] })
</script>
<template>
  <div class="grid gap-4">
    <h1 class="text-2xl font-semibold">Domains</h1>
    <EmptyState title="Domains" body="Custom domains and subdomains are modeled. Verification and DNS are not connected in this phase." />
  </div>
</template>
