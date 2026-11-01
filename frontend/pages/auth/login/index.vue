<script setup lang="ts">
import AuthEntry from "~/components/auth/AuthEntry.vue"

definePageMeta({ middleware: ["guest"], layout: "default" })
</script>
<template><AuthEntry /></template>
