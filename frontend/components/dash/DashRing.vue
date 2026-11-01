<script setup lang="ts">
// Ring of parts (orders by status); the centre is a slot.
const props = withDefaults(defineProps<{ parts: { label: string; value: number; color: string }[]; size?: number; thick?: number }>(), { size: 170, thick: 16 })
const r = computed(() => (props.size - props.thick) / 2)
const C = computed(() => 2 * Math.PI * r.value)
const arcs = computed(() => {
  const tot = props.parts.reduce((n, p) => n + p.value, 0)
  let off = 0
  return props.parts.filter((p) => p.value > 0).map((p) => {
    const L = tot ? (C.value * p.value) / tot : 0
    const gap = props.parts.filter((x) => x.value > 0).length > 1 ? props.thick + 2 : 0
    const a = { color: p.color, dash: `${Math.max(L - gap, 0.5).toFixed(1)} ${C.value.toFixed(1)}`, offset: (-off - gap / 2).toFixed(1) }
    off += L
    return a
  })
})
</script>
<template>
  <div class="dring" :style="{ width: `${size}px`, height: `${size}px` }">
    <svg :width="size" :height="size" aria-hidden="true">
      <circle :cx="size / 2" :cy="size / 2" :r="r" fill="none" class="dring__track" :stroke-width="thick" />
      <circle v-for="(a, i) in arcs" :key="i" :cx="size / 2" :cy="size / 2" :r="r" fill="none" :stroke="a.color" :stroke-width="thick" stroke-linecap="round" :stroke-dasharray="a.dash" :stroke-dashoffset="a.offset" :transform="`rotate(-90 ${size / 2} ${size / 2})`" />
    </svg>
    <div class="dring__c"><slot /></div>
  </div>
</template>
<style scoped>
.dring { position: relative; flex-shrink: 0; }
.dring__track { stroke: var(--d-track, #f1eff8); }
.dring__c { position: absolute; inset: 0; display: grid; place-items: center; text-align: center; }
</style>
