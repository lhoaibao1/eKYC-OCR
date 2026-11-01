<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { type BiRow, full, saveXlsx, short } from "~/lib/bi"

const {query:q}=useReconciliation()
const BUCKETS = [
  { key: "b0", label: "0–30 ngày", color: "#118DFF", max: 30 },
  { key: "b1", label: "31–60 ngày", color: "#12239E", max: 60 },
  { key: "b2", label: "61–90 ngày", color: "#E66C37", max: 90 },
  { key: "b3", label: "Trên 90 ngày", color: "#D64550", max: Infinity },
] as const
type Line = { partner: string; cases: number; total: number; b: number[] }
const lines = computed<Line[]>(() => {
  const now = Date.now()
  const m = new Map<string, Line>()
  for (const r of q.data.value?.data.rows ?? []) {
    const left = r.partner_left ?? 0
    if (left <= 0) continue
    const age = Math.floor((now - new Date(r.approved_at).getTime()) / 864e5)
    const i = BUCKETS.findIndex((b) => age <= b.max)
    const k = r.partner || "(Trống)"
    const x = m.get(k) ?? { partner: k, cases: 0, total: 0, b: [0, 0, 0, 0] }
    x.cases++
    x.total += left
    x.b[i] = (x.b[i] ?? 0) + left
    m.set(k, x)
  }
  return [...m.values()].sort((a, b) => b.total - a.total)
})
const tot = computed(() => lines.value.reduce((t, l) => ({ cases: t.cases + l.cases, total: t.total + l.total, b: t.b.map((v, i) => v + (l.b[i] ?? 0)) }), { cases: 0, total: 0, b: [0, 0, 0, 0] }))
const max = computed(() => Math.max(1, ...lines.value.map((l) => l.total)))
async function exportXlsx() {
  try {
    await saveXlsx("cong-no-doi-tac", ["Đối tác", "Số case", "Còn nợ", ...BUCKETS.map((b) => b.label)], lines.value.map((l) => [l.partner, l.cases, l.total, ...l.b]))
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xuất được file") })
  }
}
</script>

<template>
  <div class="bi-page bi-aging">
    <section v-for="(b, i) in BUCKETS" :key="b.key" class="v v-card">
      <b :style="{ color: b.color }">{{ short(tot.b[i] ?? 0) }}</b><span>Nợ {{ b.label }}</span>
    </section>
    <section class="v v-wide">
      <header class="v-h"><h4>Còn nợ theo Đối tác và tuổi nợ · {{ short(tot.total) }} · {{ tot.cases }} case</h4><button type="button" class="link-btn" :disabled="!lines.length" @click="exportXlsx">Xuất Excel</button></header>
      <div class="v-legend"><span v-for="b in BUCKETS" :key="b.key"><i :style="{ background: b.color }" />{{ b.label }}</span></div>
      <p v-if="!lines.length" class="v-empty">Không có đối tác nào còn nợ trong dữ liệu đối soát.</p>
      <div class="v-bars__plot">
        <div v-for="l in lines" :key="l.partner" class="v-bars__row">
          <span class="v-bars__cat">{{ l.partner }}</span>
          <span class="aging-bar">
            <span class="aging-track" :style="{ width: `${(l.total / max) * 100}%` }"><i v-for="(v, i) in l.b" :key="i" :style="{ flex: v, background: BUCKETS[i]!.color }" /></span>
            <em>{{ short(l.total) }}</em>
          </span>
        </div>
      </div>
      <table class="v-table">
        <thead><tr><th>Đối tác</th><th class="n">Số case</th><th class="n">Còn nợ</th><th v-for="b in BUCKETS" :key="b.key" class="n">{{ b.label }}</th></tr></thead>
        <tbody><tr v-for="l in lines" :key="l.partner"><td>{{ l.partner }}</td><td class="n">{{ l.cases }}</td><td class="n">{{ full(l.total) }}</td><td v-for="(v, i) in l.b" :key="i" class="n" :class="{ left: i === 3 && v > 0 }">{{ full(v) }}</td></tr></tbody>
        <tfoot><tr><td>Tổng</td><td class="n">{{ tot.cases }}</td><td class="n">{{ full(tot.total) }}</td><td v-for="(v, i) in tot.b" :key="i" class="n">{{ full(v) }}</td></tr></tfoot>
      </table>
    </section>
  </div>
</template>
