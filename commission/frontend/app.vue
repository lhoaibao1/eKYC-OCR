<script setup lang="ts">
import UatBadge from "~/components/layout/UatBadge.vue"
import UpdateGate from "~/components/layout/UpdateGate.vue"
</script>
<template>
  <TooltipProvider :delay-duration="200">
    <NuxtLayout>
      <NuxtPage />
    </NuxtLayout>
    <Toaster />
    <ConfirmHost />
    <UatBadge />
    <UpdateGate />
  </TooltipProvider>
</template>
