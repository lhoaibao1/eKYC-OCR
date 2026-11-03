<script setup lang="ts">
// The app is the report: / opens it (signing in first when needed).
definePageMeta({ middleware: [() => navigateTo("/bi", { replace: true })] })
</script>
<template><div /></template>
