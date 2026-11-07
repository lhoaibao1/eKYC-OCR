<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { type BiRow, full, saveXlsx, short } from "~/lib/bi"
import BiColumns from "./BiColumns.vue"
import { useMyColumns } from "~/composables/useMyColumns"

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
// Columns each person picks for themselves (owner, 2026-11-07: "làm tất cả các modules"). Excel export stays full.
const agingCols = useMyColumns("ds.aging", [
  { key: "partner", label: "Đối tác", required: true },
  { key: "cases", label: "Số case", cls: "n" },
  { key: "total", label: "Còn nợ", cls: "n" },
  ...BUCKETS.map((b) => ({ key: b.key, label: b.label, cls: "n" })),
])
const bucketAt = (key: string) => BUCKETS.findIndex((b) => b.key === key)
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
      <header class="v-h"><h4>Còn nợ theo Đối tác và tuổi nợ · {{ short(tot.total) }} · {{ tot.cases }} case</h4><BiColumns :cols="agingCols" /><button type="button" class="link-btn" :disabled="!lines.length" @click="exportXlsx">Xuất Excel</button></header>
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
        <thead><tr><th v-for="c in agingCols.shown" :key="c.key" :class="c.cls">{{ c.label }}</th></tr></thead>
        <tbody>
          <tr v-for="l in lines" :key="l.partner">
            <template v-for="c in agingCols.shown" :key="c.key">
              <td v-if="c.key === 'partner'">{{ l.partner }}</td>
              <td v-else-if="c.key === 'cases'" class="n">{{ l.cases }}</td>
              <td v-else-if="c.key === 'total'" class="n">{{ full(l.total) }}</td>
              <td v-else class="n" :class="{ left: bucketAt(c.key) === 3 && (l.b[bucketAt(c.key)] ?? 0) > 0 }">{{ full(l.b[bucketAt(c.key)] ?? 0) }}</td>
            </template>
          </tr>
        </tbody>
        <tfoot>
          <tr>
            <template v-for="c in agingCols.shown" :key="c.key">
              <td v-if="c.key === 'partner'">Tổng</td>
              <td v-else-if="c.key === 'cases'" class="n">{{ tot.cases }}</td>
              <td v-else-if="c.key === 'total'" class="n">{{ full(tot.total) }}</td>
              <td v-else class="n">{{ full(tot.b[bucketAt(c.key)] ?? 0) }}</td>
            </template>
          </tr>
        </tfoot>
      </table>
    </section>
  </div>
</template>
