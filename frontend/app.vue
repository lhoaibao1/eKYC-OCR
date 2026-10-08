<script setup lang="ts">
useAppearanceApply()
</script>
<template>
  <TooltipProvider :delay-duration="200">
    <NuxtLayout>
      <NuxtPage />
    </NuxtLayout>
    <Toaster />
    <MascotStage />
    <!-- No loading effect at all (owner, 2026-10-03 / 2026-10-07): no robot, no top bar, no spinners. -->
  </TooltipProvider>
</template>
