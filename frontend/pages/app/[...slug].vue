<script setup lang="ts">
// Old /app/… addresses (links inside the app, saved notifications) lead to the same page without the prefix.
const route = useRoute()
const rest = ([] as string[]).concat(route.params.slug ?? []).join("/")
await navigateTo({ path: rest ? `/${rest}` : "/dashboard", query: route.query, hash: route.hash }, { replace: true })
</script>
<template><div /></template>
