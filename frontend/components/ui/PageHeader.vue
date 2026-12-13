<script setup lang="ts">
// HUB and Admin show no page descriptions (owner, 2026-12-13: "bỏ hết mô tả đi, trên hệ thống mô tả cái nào cũng có nhìn gớm vl"):
// pages still pass `description`, it is just not drawn — only the title is.
defineProps<{ eyebrow?: string; title: string; description?: string }>()
// On a phone every page gets the gradient header with its back button (owner, 2026-10-11, bản điện thoại đợt 2);
// pages with a phone layout of their own use MxHero directly.
const phone = usePhone()
</script>
<template>
  <MxHero v-if="phone" :title="title" short fallback="/menu" class="ph-hero" />
  <div v-else class="min-w-0">
    <p v-if="eyebrow" class="nova-sidebar__group-label">{{ eyebrow }}</p>
    <h1 class="nova-pagehead__title">{{ title }}</h1>
  </div>
</template>
<style>
.ph-hero .mx-hero__sub { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
</style>
