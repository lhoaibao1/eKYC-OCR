<script setup lang="ts">
// The 2-step sign-in lives in Settings → Security; this address stays so old links keep working.
definePageMeta({ middleware: [() => navigateTo("/setting/security", { replace: true })] })
</script>
<template><div /></template>
