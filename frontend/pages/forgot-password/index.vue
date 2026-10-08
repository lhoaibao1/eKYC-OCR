<script setup lang="ts">
// Kept for old links: the form lives in the sign-in card.
const route = useRoute()
await navigateTo({ path: "/auth/login", query: { tab: "forgot", ...(route.query.email ? { email: String(route.query.email) } : {}) } }, { replace: true })
</script>
<template><div /></template>
