<script setup lang="ts">
defineProps<{ title: string; body: string }>()
</script>
<template>
  <Alert tone="danger" :title="title">{{ body }}</Alert>
</template>
