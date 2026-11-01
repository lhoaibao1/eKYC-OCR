<script setup lang="ts">
import { Monitor, Smartphone } from "lucide-vue-next"
import type { Channel } from "~/composables/useReleases"

// Phiên bản (owner, 2026-10-25/26): the release history, Desktop and PWA kept apart ("chia ra pwa & mini app riêng
// desktop riêng") — what each runs now and every earlier release, with the notes the owner wrote when they pressed
// Áp dụng cho Prod. Releasing itself is Hệ thống → Phát hành, on UAT only (pages/settings/release.vue).
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

const { query: rel, of } = useReleases()
const tab = ref<Channel>(usePhone().value ? "mobile" : "desktop")
const shown = computed(() => of(tab.value))
const day = (iso?: string) => (iso ? iso.slice(0, 10).split("-").reverse().join("/") : "—")
const label: Record<Channel, string> = { desktop: "Desktop (máy tính)", mobile: "PWA (điện thoại) & Mini App" }
</script>

<template>
  <div class="vs">
    <header class="vs__head">
      <h1>Phiên bản</h1>
      <p>Desktop và PWA phát hành riêng, mỗi bên một lịch sử.</p>
    </header>
    <div class="vs__tabs" role="tablist">
      <button v-for="c in (['desktop', 'mobile'] as Channel[])" :key="c" type="button" role="tab" :aria-selected="tab === c" @click="tab = c"><Monitor v-if="c === 'desktop'" :size="16" /><Smartphone v-else :size="16" /> {{ label[c] }}</button>
    </div>
    <template v-if="shown">
      <section class="nova-card vs__rel vs__rel--now">
        <div><span class="vs__tag">ĐANG DÙNG</span><b>Phiên bản {{ shown.version }}</b><small> · {{ day(shown.date) }}</small></div>
        <ul><li v-for="n in shown.notes" :key="n">{{ n }}</li></ul>
      </section>
      <section v-for="h in shown.history ?? []" :key="h.version + h.date" class="nova-card vs__rel">
        <div><b>Phiên bản {{ h.version }}</b><small> · {{ day(h.date) }}</small></div>
        <ul><li v-for="n in h.notes" :key="n">{{ n }}</li></ul>
      </section>
    </template>
    <EmptyState v-else-if="rel.data.value" title="Chưa có phiên bản" body="Phiên bản đầu tiên hiện ở đây sau lần phát hành đầu." />
  </div>
</template>

<style scoped>
.vs { display: grid; gap: 14px; max-width: 900px; }
.vs__head h1 { margin: 0; font-size: 1.4rem; font-weight: 700; color: var(--hub-text, inherit) !important; }
.vs__head p { margin: 4px 0 0; color: var(--hub-muted, #6b7280); font-size: .9rem; }
.vs__tag { display: inline-block; margin-right: 8px; padding: 2px 9px; border-radius: 999px; background: #0f766e; color: #fff; font-size: .68rem; font-weight: 800; letter-spacing: .08em; vertical-align: middle; }
.vs__tabs { display: flex; flex-wrap: wrap; gap: 6px; }
.vs__tabs button { display: inline-flex; align-items: center; gap: 6px; height: 36px; padding: 0 14px; border-radius: 999px; border: 1px solid var(--hub-line, #e5e7eb); background: var(--hub-card, #fff); color: var(--hub-text, inherit); font: inherit; font-size: .88rem; font-weight: 600; cursor: pointer; }
.vs__tabs button[aria-selected="true"] { background: var(--hub-accent, #6d4aff) !important; border-color: transparent; color: #fff !important; }
.vs__rel { display: grid; gap: 6px; }
.vs__rel small { color: var(--hub-muted, #6b7280); }
.vs__rel ul { margin: 0; padding-left: 18px; font-size: .9rem; line-height: 1.55; }
.vs__rel--now { border: 1px solid color-mix(in srgb, #0f766e 35%, transparent); }
@media (max-width: 767px) { .vs { padding: 16px 16px 0; } }
</style>
