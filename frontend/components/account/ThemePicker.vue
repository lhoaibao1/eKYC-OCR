<script setup lang="ts">
// Interface style + light/dark picker, used for a person's own look (Tài khoản → Giao diện) and for the unit's
// default look (Cài đặt → Giao diện). `ui` / `mode` empty = following the default (personal page only).
import { uiSystems } from "~/composables/useAppearance"

const props = defineProps<{ ui: string; mode: string; busy?: boolean; disabled?: boolean; defaults?: { ui: string; mode: string } }>()
const emit = defineEmits<{ choose: [patch: { ui_system?: string; color_mode?: string }] }>()
const name = (id: string) => uiSystems.find((u) => u.id === id)?.name ?? id
</script>
<template>
  <div class="grid gap-4">
    <section class="hub-theme-grid" aria-label="Hệ giao diện">
      <article v-for="item in uiSystems" :key="item.id" class="nova-card hub-theme-card" :data-preview="item.id">
        <div class="hub-wire" :data-wire="item.id" aria-hidden="true"><i></i><i></i><i></i></div>
        <h2 class="nova-wh__title">{{ item.name }}</h2>
        <p class="nova-wh__sub">{{ item.note }}</p>
        <p v-if="(ui || defaults?.ui) === item.id" class="nova-badge nova-badge--brand">{{ ui ? "Đang dùng" : "Mặc định đang dùng" }}</p>
        <button class="btn btn--primary btn--sm" type="button" :disabled="busy || disabled || ui === item.id" @click="emit('choose', { ui_system: item.id })">Chọn {{ item.name }}</button>
      </article>
    </section>
    <section class="nova-card">
      <h2 class="nova-wh__title">Chế độ sáng / tối</h2>
      <p class="nova-wh__sub">Mỗi hệ có bảng màu sáng và tối riêng, không đảo màu máy móc.</p>
      <div class="nova-toolbar">
        <button type="button" class="btn btn--outline btn--sm" :disabled="busy || disabled" :aria-pressed="(mode || defaults?.mode) === 'light'" @click="emit('choose', { color_mode: 'light' })">Sáng</button>
        <button type="button" class="btn btn--outline btn--sm" :disabled="busy || disabled" :aria-pressed="(mode || defaults?.mode) === 'dark'" @click="emit('choose', { color_mode: 'dark' })">Tối</button>
      </div>
      <p v-if="defaults" class="nova-wh__sub">
        Mặc định của đơn vị: {{ name(defaults.ui) }} · {{ defaults.mode === "dark" ? "tối" : "sáng" }}.
        <button v-if="ui || mode" type="button" class="hub-linkbtn" :disabled="busy" @click="emit('choose', { ui_system: '', color_mode: '' })">Dùng lại mặc định</button>
      </p>
    </section>
  </div>
</template>
<style scoped>
.hub-theme-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 1rem; }
.hub-theme-card { display: flex; flex-direction: column; gap: .6rem; }
.hub-theme-card[data-preview="bento"] { outline: 3px solid #e2a15a; }
.hub-theme-card[data-preview="executive"] { outline: 3px solid #3d8bfd; }
.hub-theme-card[data-preview="charm"] { outline: 3px solid #e36b9a; }
.hub-theme-card[data-preview="perspective"] { outline: 3px solid #d6ff4a; }
.hub-theme-card[data-preview="astra"] { outline: 3px solid #8b5cff; }

.hub-wire { display:grid; height:54px; gap:4px; border-radius:8px; background:#0c0c0c; padding:6px; }
.hub-wire i { display:block; background:#2a2a2a; border-radius:3px; }
.hub-wire[data-wire="astra"] { grid-template-columns: 16px 1fr; }
.hub-wire[data-wire="astra"] i:nth-child(1) { grid-row: span 2; }
.hub-wire[data-wire="bento"] { grid-template-columns: repeat(3, 1fr); }
.hub-wire[data-wire="executive"] { grid-template-columns: 8px 1fr; }
.hub-wire[data-wire="executive"] i { border-radius: 0; }
.hub-wire[data-wire="executive"] i:nth-child(1) { grid-row: span 2; }
.hub-wire[data-wire="charm"] { grid-template-columns: 18px 1fr; border-radius: 16px; }
.hub-wire[data-wire="charm"] i { border-radius: 999px; }
.hub-wire[data-wire="charm"] i:nth-child(1) { grid-row: span 2; }
.hub-wire[data-wire="perspective"] { grid-template-rows: 14px 1fr; }
.hub-wire[data-wire="perspective"] i:nth-child(1) { grid-column: 1 / -1; }
</style>
.hub-linkbtn { border: 0; padding: 0; background: none; color: var(--hub-accent, #6d4aff); font: inherit; text-decoration: underline; cursor: pointer; }
