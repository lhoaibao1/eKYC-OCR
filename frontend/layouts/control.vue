<script setup lang="ts">
const items = [
  ["Dashboard", "/control/dashboard"], ["Tenants", "/control/tenants"], ["Plans", "/control/plans"],
  ["Licenses", "/control/licenses"], ["Modules", "/control/modules"], ["API licenses", "/control/api-licenses"],
  ["Usage", "/control/usage"], ["Domains", "/control/domains"], ["Billing", "/control/billing"], ["Audit", "/control/audit"],
].map(([label, to]) => ({ label, to }))
</script>
<template><Shell title="Control" :items="items"><slot /></Shell></template>
