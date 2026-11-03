<script setup lang="ts">
import { ArrowUpCircle, Check } from "lucide-vue-next"

// Bắt buộc cập nhật (owner, 2026-10-24): while the server runs another build than this app, the app is covered by
// this screen — the new version, what changed, one button. Nothing behind it can be used until the update is taken.
const { outdated, apply } = useAppUpdate()
const { mine: latest, query } = useReleases()
watch(outdated, (v) => { if (v) query.refetch() })
const day = (iso?: string) => (iso ? iso.split("-").reverse().join("/") : "")
</script>

<template>
  <Teleport to="body">
    <div v-if="outdated" class="ug" role="alertdialog" aria-modal="true" aria-labelledby="ug-title">
      <section class="ug__card">
        <span class="ug__ico"><ArrowUpCircle :size="30" /></span>
        <h2 id="ug-title">Đã có phiên bản mới</h2>
        <p v-if="latest" class="ug__ver"><b>{{ latest.version }}</b><span v-if="latest.date"> · {{ day(latest.date) }}</span></p>
        <ul v-if="latest?.notes?.length" class="ug__notes">
          <li v-for="n in latest.notes" :key="n"><Check :size="16" /><span>{{ n }}</span></li>
        </ul>
        <button type="button" class="ug__btn" @click="apply">Cập nhật ngay</button>
        <small class="ug__now">Cần cập nhật để tiếp tục.</small>
      </section>
    </div>
  </Teleport>
</template>

<style>
.ug { position: fixed; inset: 0; z-index: 2000; display: grid; place-items: center; padding: 20px; background: color-mix(in srgb, var(--hub-bg, #f6f4fb) 92%, transparent); backdrop-filter: blur(6px); }
.ug__card { width: min(100%, 420px); display: flex; flex-direction: column; align-items: center; gap: 12px; padding: 28px 22px 22px; border-radius: 22px; background: var(--hub-card, #fff); color: var(--hub-text, #1c1630); border: 1px solid var(--hub-line, #e4dff0); box-shadow: 0 18px 50px rgba(40, 20, 90, .16); text-align: center; }
.ug__ico { display: grid; place-items: center; width: 60px; height: 60px; border-radius: 18px; color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); }
.ug__card h2 { margin: 4px 0 0; font-size: 20px; font-weight: 800; color: var(--hub-text, #1c1630) !important; }
.ug__ver { margin: 0; font-size: 14px; color: var(--hub-muted, #655d78); }
.ug__ver b { padding: 2px 10px; border-radius: 999px; color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); }
.ug__notes { list-style: none; margin: 4px 0 0; padding: 0; display: grid; gap: 8px; width: 100%; text-align: left; font-size: 14px; }
.ug__notes li { display: grid; grid-template-columns: 18px 1fr; gap: 8px; align-items: start; }
.ug__notes svg { margin-top: 2px; color: #16a34a; }
.ug__btn { width: 100%; min-height: 50px; margin-top: 8px; border: 0; border-radius: 14px; background: var(--hub-accent, #6d4aff); color: #fff; font: inherit; font-size: 16px; font-weight: 800; cursor: pointer; }
.ug__now { font-size: 12.5px; color: var(--hub-muted, #655d78); }
</style>
