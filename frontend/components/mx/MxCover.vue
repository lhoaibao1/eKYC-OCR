<script setup lang="ts">
import { coverColors, initials } from "~/lib/mx"

// A campaign's cover: its own picture when it has one, else a colour block; the logo tile shows its initials.
const props = withDefaults(defineProps<{ name: string; image?: string; badge?: string; height?: number; logo?: boolean }>(), { image: "", badge: "", height: 110, logo: true })
const colors = computed(() => coverColors(props.name))
</script>
<template>
  <span class="mx-cover" :style="{ height: `${height}px`, '--c1': colors[0], '--c2': colors[1] }">
    <img v-if="image" :src="image" alt="" loading="lazy" decoding="async" />
    <span v-if="logo && !image" class="mx-cover__logo">{{ initials(name) }}</span>
    <span v-if="badge" class="mx-cover__badge">{{ badge }}</span>
  </span>
</template>
