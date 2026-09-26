<script setup lang="ts">
const items = [
  ["Dashboard", "/app/dashboard"], ["Campaigns", "/app/campaigns"], ["Publishers", "/app/publishers"],
  ["Advertisers", "/app/advertisers"], ["Projects", "/app/projects"], ["Tracking", "/app/tracking"],
  ["Clicks", "/app/clicks"], ["Leads", "/app/leads"], ["Conversions", "/app/conversions"],
  ["Reports", "/app/reports"], ["Finance", "/app/finance"], ["Payments", "/app/payments"],
  ["Postback", "/app/postback"], ["UTM", "/app/utm"], ["Deeplink", "/app/deeplink"],
  ["Notifications", "/app/notifications"], ["Tools", "/app/tools"], ["Settings", "/app/settings"],
].map(([label, to]) => ({ label, to }))
</script>
<template><Shell title="Tenant" :items="items"><slot /></Shell></template>
