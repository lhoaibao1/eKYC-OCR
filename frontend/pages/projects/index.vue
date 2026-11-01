<script setup lang="ts">
// Dự án gộp vào trang chiến dịch (owner, 2026-10-27): the old list opens Chiến dịch.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
navigateTo("/campaigns", { replace: true })
</script>
<template>
  <div />
</template>
