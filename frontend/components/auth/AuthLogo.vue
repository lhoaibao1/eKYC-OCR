<script setup lang="ts">
import { trimLogo } from "~/lib/trimLogo"
// The sidebar logo is the cleaned, transparent PNG; the older logo_url can be a JPEG with a baked background.
const look = useAppearance()
const brand = computed(() => look.data.value?.data.product_name || "3RDHub Vietnam")
const logo = computed(() => trimLogo(look.data.value?.data.sidebar_logo_url || look.data.value?.data.logo_url))
</script>
<template>
  <div class="login__logo">
    <img v-if="logo" :src="logo" :alt="brand" />
    <span v-else class="login__logo-text">{{ brand }}</span>
  </div>
</template>
