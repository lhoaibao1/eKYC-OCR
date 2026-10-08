<script setup lang="ts">
// The sign-in page lives at /auth/login; old links (bookmarks, mails already sent) keep working.
const route = useRoute()
await navigateTo({ path: "/auth/login", query: route.query, hash: route.hash }, { replace: true, redirectCode: 301 })
</script>
<template><div /></template>
