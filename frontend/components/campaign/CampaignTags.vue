<script setup lang="ts">
import type { TagChip } from "~/lib/affiliate/catalogTags"

// The admin's tags on a campaign (catalogTags.ts) as soft chips; `skip` leaves out ones shown another way.
const props = defineProps<{ chips: TagChip[]; skip?: string[]; small?: boolean }>()
const shown = computed(() => props.chips.filter((c) => !props.skip?.includes(c.key)))
</script>
<template>
  <span v-if="shown.length" class="ctag-row">
    <span v-for="c in shown" :key="c.key" class="ctag" :class="{ 'ctag--sm': small }" :style="{ '--tone': c.tone }"><i>{{ c.icon }}</i>{{ c.label }}</span>
  </span>
</template>
<style scoped>
.ctag-row { display: inline-flex; flex-wrap: wrap; gap: 6px; }
.ctag { display: inline-flex; align-items: center; gap: 5px; height: 26px; padding: 0 10px; border-radius: 8px; border: 1px solid color-mix(in srgb, var(--tone) 28%, transparent); background: color-mix(in srgb, var(--tone) 10%, transparent); color: color-mix(in srgb, var(--tone) 85%, #111); font-size: 12px; font-weight: 700; line-height: 1; white-space: nowrap; }
.ctag i { font-style: normal; font-size: 12px; }
.ctag--sm { height: 22px; padding: 0 8px; font-size: 11px; border-radius: 7px; }
:global(html[data-mode="dark"]) .ctag, :global(html.dark) .ctag { color: color-mix(in srgb, var(--tone) 55%, #fff); }
</style>
