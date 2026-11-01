<script setup lang="ts">
definePageMeta({layout:'tenant',middleware:['tenant']})
useHead({title:'Trợ lý Ember · 3RDHub'})
const route=useRoute()
const ember=useEmberDock()
onMounted(()=>{ember.openChat(typeof route.query.campaign==='string'?route.query.campaign:undefined);void navigateTo('/dashboard',{replace:true})})
</script>
<template><p role="status">Đang mở Ember…</p></template>
