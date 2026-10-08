<script setup lang="ts">
definePageMeta({ middleware: ["guest"] })
await navigateTo("/auth/login")
</script>
<template><div /></template>
