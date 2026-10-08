<script setup lang="ts">
// Kept for referral links (/signup?ref=CODE): the form lives in the sign-in card.
const route = useRoute()
await navigateTo({ path: "/auth/login", query: { tab: "signup", ...(route.query.ref ? { ref: String(route.query.ref) } : {}) } }, { replace: true })
</script>
<template><div /></template>
