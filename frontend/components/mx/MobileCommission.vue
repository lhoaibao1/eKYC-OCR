<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { addMonths, format, startOfMonth } from "date-fns"
import { ShoppingCart } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { formatMinor } from "~/lib/format/money"
import { statusLabel } from "~/lib/affiliate/present"
import { statusTone, toneVar } from "~/lib/mx"

// Hoa hồng on a phone (approved concept H4, 2026-10-09). From the person's own orders (same list and scope as Đơn
// hàng), by order date: the month's approved commission and its change, six months of bars, approved / waiting /
// rejected, and the orders of the month.
type Order = { id: string; status: string; created_at: string; campaign_id?: string; publisher_commission?: number; external_order_id?: string; partner_order_id?: string }
const names = useNetworkNames()
const orders = useQuery({ queryKey: ["/api/v1/conversions"], queryFn: () => api<{ data: Order[] }>("/api/v1/conversions") })
const all = computed(() => orders.data.value?.data ?? [])
const base = (s: string) => (s === "paid" ? "approved" : s)
const now = new Date()
const months = Array.from({ length: 6 }, (_, i) => startOfMonth(addMonths(now, i - 5)))
const pick = ref(5)
const key = (d: Date) => format(d, "yyyy-MM")
const byMonth = computed(() => {
  const m = new Map<string, { approved: number; waiting: number; rejected: number; nA: number; nW: number; nR: number; list: Order[] }>()
  for (const mo of months) m.set(key(mo), { approved: 0, waiting: 0, rejected: 0, nA: 0, nW: 0, nR: 0, list: [] })
  for (const o of all.value) {
    const cur = m.get(key(new Date(o.created_at)))
    if (!cur) continue
    const v = Number(o.publisher_commission) || 0
    const st = base(o.status)
    if (st === "approved") { cur.approved += v; cur.nA++ }
    else if (st === "rejected" || st === "cancelled") { cur.rejected += v; cur.nR++ }
    else { cur.waiting += v; cur.nW++ }
    cur.list.push(o)
  }
  return m
})
const cur = computed(() => byMonth.value.get(key(months[pick.value]!))!)
const prev = computed(() => (pick.value > 0 ? byMonth.value.get(key(months[pick.value - 1]!)) : undefined))
const change = computed(() => (prev.value && prev.value.approved ? ((cur.value.approved - prev.value.approved) / prev.value.approved) * 100 : null))
const max = computed(() => Math.max(1, ...months.map((m) => byMonth.value.get(key(m))!.approved)))
const short = (n: number) => (n >= 1_000_000 ? `${(n / 1_000_000).toLocaleString("vi-VN", { maximumFractionDigits: 1 })}tr` : n >= 1000 ? `${Math.round(n / 1000)}K` : String(n))
const list = computed(() => [...cur.value.list].sort((a, b) => String(b.created_at).localeCompare(String(a.created_at))).slice(0, 40))
</script>

<template>
  <div class="mx-page">
    <MxHero title="Hoa hồng" fallback="/menu">
      <div class="mx-chips mcm-months">
        <button v-for="(m, i) in months.slice(3)" :key="i" type="button" class="mcm-month" :aria-pressed="pick === i + 3" @click="pick = i + 3">{{ i + 3 === 5 ? "Tháng này" : `Tháng ${m.getMonth() + 1}` }}</button>
      </div>
      <div class="mx-hero__big">
        <small>Hoa hồng đã duyệt tháng {{ months[pick]!.getMonth() + 1 }}</small>
        <span class="mcm-total"><b>{{ formatMinor(cur.approved) }}</b><span v-if="change != null" class="mx-pill mcm-delta">{{ change >= 0 ? "↑" : "↓" }} {{ Math.abs(change).toLocaleString("vi-VN", { maximumFractionDigits: 1 }) }}%</span></span>
      </div>
    </MxHero>
    <section class="mx-card mx-overlap">
      <div class="mcm-bars">
        <button v-for="(m, i) in months" :key="i" type="button" class="mcm-bar" :aria-pressed="pick === i" @click="pick = i">
          <small>{{ byMonth.get(key(m))!.approved ? short(byMonth.get(key(m))!.approved) : "" }}</small>
          <span :style="{ height: `${Math.max(6, (byMonth.get(key(m))!.approved / max) * 120)}px` }" />
          <em>T{{ m.getMonth() + 1 }}</em>
        </button>
      </div>
    </section>
    <div class="mx-body">
      <div class="mx-tiles">
        <div class="mx-tile" :style="{ background: 'var(--mx-green-t)' }"><small :style="{ color: 'var(--mx-green)' }">Đã duyệt</small><b>{{ formatMinor(cur.approved) }}</b><span>{{ cur.nA }} đơn</span></div>
        <div class="mx-tile" :style="{ background: 'var(--mx-orange-t)' }"><small :style="{ color: 'var(--mx-orange)' }">Đang chờ</small><b>{{ formatMinor(cur.waiting) }}</b><span>{{ cur.nW }} đơn</span></div>
        <div class="mx-tile" :style="{ background: 'var(--mx-red-t)' }"><small :style="{ color: 'var(--mx-red)' }">Từ chối</small><b>{{ formatMinor(cur.rejected) }}</b><span>{{ cur.nR }} đơn</span></div>
      </div>
      <section class="mx-card">
        <div class="mx-sect"><h2>Từng đơn</h2><NuxtLink to="/report/orders">Xem tất cả</NuxtLink></div>
        <div v-for="o in list" :key="o.id" class="mx-row">
          <span class="mx-row__icon" :style="toneVar(statusTone(base(o.status)))"><ShoppingCart :size="20" /></span>
          <span class="mx-row__main"><b>{{ names.campaign(o.campaign_id) }}</b><small>{{ format(new Date(o.created_at), "dd/MM") }} · #{{ o.partner_order_id || o.external_order_id || o.id }}</small></span>
          <span class="mx-row__end">
            <span class="mx-money" :class="{ 'mx-money--plus': base(o.status) === 'approved', 'mx-money--void': ['rejected', 'cancelled'].includes(base(o.status)) }">{{ base(o.status) === "approved" ? "+" : "" }}{{ formatMinor(Number(o.publisher_commission) || 0) }}</span>
            <span class="mx-pill" :style="toneVar(statusTone(base(o.status)))">{{ statusLabel(base(o.status)) }}</span>
          </span>
        </div>
        <p v-if="orders.data.value && !list.length" class="mcm-none">Chưa có đơn nào trong tháng này.</p>
      </section>
    </div>
  </div>
</template>

<style scoped>
.mcm-months { margin: 12px -18px 0; padding: 0 18px; }
.mcm-month { flex-shrink: 0; height: 34px; padding: 0 14px; border-radius: 999px; border: 0; background: rgba(255, 255, 255, .18); color: #fff; font: inherit; font-size: 13px; font-weight: 700; cursor: pointer; }
.mcm-month[aria-pressed="true"] { background: #fff; color: var(--mx-violet); }
.mcm-total { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.mcm-delta { background: rgba(255, 255, 255, .22); color: #fff; align-self: center; }
.mcm-bars { display: flex; align-items: flex-end; gap: 10px; height: 170px; }
.mcm-bar { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: flex-end; gap: 6px; height: 100%; border: 0; background: none; padding: 0; cursor: pointer; font: inherit; }
.mcm-bar small { font-size: 10.5px; font-weight: 700; color: transparent; }
.mcm-bar span { width: 100%; max-width: 30px; border-radius: 10px; background: color-mix(in srgb, var(--mx-violet) 16%, transparent); }
.mcm-bar em { font-style: normal; font-size: 11px; color: var(--mx-muted); }
.mcm-bar[aria-pressed="true"] small { color: var(--mx-violet); }
.mcm-bar[aria-pressed="true"] span { background: var(--mx-grad); }
.mcm-bar[aria-pressed="true"] em { color: var(--mx-text); font-weight: 800; }
.mcm-none { margin: 6px 0; font-size: 13.5px; color: var(--mx-muted); }
</style>
