<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

// Phiên bản of the Đối soát app itself (owner, 2026-10-31: "Tách phần update phiên bản của nó sang"): the API serves
// the app's own release file (scripts/promote-doisoat), not the HUB's.
type Release = { version: string; date: string; notes: string[]; history?: Release[] }
const q = useQuery({ queryKey: ["/api/v1/app/release"], queryFn: () => api<{ data: { desktop?: Release } }>("/api/v1/app/release") })
const cur = computed(() => q.data.value?.data.desktop ?? null)
const all = computed(() => (cur.value?.version ? [cur.value, ...(cur.value.history ?? [])] : []))
const day = (iso?: string) => (iso ? iso.split("-").reverse().join("/") : "")
const build = String(useRuntimeConfig().app.buildId || "").slice(0, 8)
</script>

<template>
  <div class="bi-page">
    <section class="v">
      <header class="v-h"><div><h4>Phiên bản app Đối soát</h4><p class="bi-muted">Đang chạy {{ cur?.version ? `phiên bản ${cur.version}` : "bản chưa phát hành" }} · bản dựng {{ build }}</p></div></header>
      <p v-if="q.isError.value" class="bi-notice is-error" role="alert">{{ (q.error.value as Error).message }}</p>
      <p v-else-if="!all.length" class="v-empty">Chưa có phiên bản nào được phát hành.</p>
      <ol v-else class="rel">
        <li v-for="(r, i) in all" :key="r.version + r.date">
          <header><b>{{ r.version }}</b><span class="bi-muted">{{ day(r.date) }}</span><span v-if="i === 0" class="st s-ok">Hiện tại</span></header>
          <ul><li v-for="n in r.notes" :key="n">{{ n }}</li></ul>
        </li>
      </ol>
    </section>
  </div>
</template>

<style scoped>
.rel { list-style: none; margin: 0; padding: 0; display: grid; gap: 0; }
.rel > li { padding: 12px 0; border-top: 1px solid #E1DFDD; }
.rel > li:first-child { border-top: 0; }
.rel header { display: flex; align-items: center; gap: 10px; font-size: 14px; }
.rel ul { margin: 6px 0 0; padding-left: 18px; font-size: 13px; color: #252423; display: grid; gap: 3px; }
</style>
