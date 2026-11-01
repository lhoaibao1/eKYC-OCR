<script setup lang="ts">
import type { Component } from "vue"

// The totals row of the Tài chính pages (owner, 2026-10-22: "kế toán chuyên nghiệp nhưng dễ xài"): one card per
// figure — icon, label, amount and one line saying what it means. The first card can be the highlighted one.
export type FinStat = { label: string; value: string; hint?: string; icon?: Component; tone?: "violet" | "green" | "orange" | "blue" | "red"; main?: boolean }
defineProps<{ items: FinStat[] }>()
</script>
<template>
  <div class="fins">
    <div v-for="s in items" :key="s.label" class="fins__card" :class="[`fins--${s.tone || 'violet'}`, { 'fins__card--main': s.main }]">
      <span class="fins__top"><span v-if="s.icon" class="fins__ico"><component :is="s.icon" :size="17" /></span>{{ s.label }}</span>
      <b>{{ s.value }}</b>
      <small v-if="s.hint">{{ s.hint }}</small>
    </div>
  </div>
</template>
<style scoped>
.fins { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 12px; }
.fins__card { display: grid; align-content: start; gap: 6px; padding: 16px 18px; border-radius: 18px; background: var(--hub-card, var(--color-neutral-primary, #fff)); border: 1px solid var(--hub-line, var(--color-border-default)); min-width: 0; }
.fins__card--main { background: linear-gradient(135deg, color-mix(in srgb, var(--fc) 14%, var(--hub-card, #fff)), var(--hub-card, #fff)); border-color: color-mix(in srgb, var(--fc) 35%, transparent); }
.fins__top { display: flex; align-items: center; gap: 8px; font-size: .82rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.fins__ico { display: grid; place-items: center; width: 30px; height: 30px; border-radius: 10px; color: var(--fc); background: color-mix(in srgb, var(--fc) 12%, transparent); }
.fins__card b { font-size: 1.35rem; font-weight: 800; color: var(--hub-text, inherit); font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.fins__card--main b { font-size: 1.6rem; color: var(--fc); }
.fins__card small { font-size: .78rem; line-height: 1.45; color: var(--hub-muted, var(--color-body-subtle)); }
.fins--violet { --fc: var(--hub-accent, #6d4aff); }
.fins--green { --fc: #059669; }
.fins--orange { --fc: #d97706; }
.fins--blue { --fc: #2563eb; }
.fins--red { --fc: #dc2626; }
@media (max-width: 640px) { .fins { grid-template-columns: 1fr 1fr; } .fins__card b { font-size: 1.1rem; } .fins__card--main { grid-column: 1 / -1; } }
</style>
