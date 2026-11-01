<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { Building2, CornerDownLeft, LayoutGrid, Megaphone, ReceiptText, Search, UserRound, X } from "lucide-vue-next"
import type { Component } from "vue"
import { api } from "~/lib/api/client"
import { flatNav, tenantNav } from "~/lib/navigation"

// Tìm kiếm trên thanh đầu trang (owner, 2026-10-26: "thanh tìm kiếm nó bị vô dụng"). Before: three name lookups that
// all led to a list page. Now one box finds, with or without Vietnamese accents, in what this person may already
// see (the same lists the app loads, so the server's rights and data scope apply):
//   pages of the menu · members (name, RD code, phone, email) · campaigns (name, code) · orders (order / trans id)
//   · advertisers
// and a result opens the thing itself (the member, the campaign, the order filtered in Đơn hàng…). Ctrl/⌘ K opens
// it; ↑ ↓ and Enter work.
type Row = Record<string, unknown>
type Hit = { key: string; kind: string; icon: Component; label: string; sub: string; to: string }

const { can, visibility } = useAccess()
const open = ref(false)
const text = ref("")
const active = ref(0)
const input = ref<HTMLInputElement | null>(null)
const list = (path: string, on: () => boolean) => useQuery({ queryKey: [path], queryFn: () => api<{ data: Row[] }>(path), enabled: computed(() => open.value && on()), staleTime: 60_000 })
const members = list("/api/v1/publishers", () => can("publishers.read"))
const campaigns = list("/api/v1/campaigns", () => can("campaigns.read"))
const orders = list("/api/v1/conversions", () => can("conversions.read"))
const advertisers = list("/api/v1/advertisers", () => can("advertisers.read"))

const fold = (v: unknown) => String(v ?? "").normalize("NFD").replace(/[̀-ͯ]/g, "").replace(/đ/g, "d").replace(/Đ/g, "D").toLowerCase()
const digits = (v: unknown) => String(v ?? "").replace(/\D/g, "")
const pages = computed(() => flatNav(tenantNav).filter((p) => visibility(p) !== "hide"))

const hits = computed<Hit[]>(() => {
  const q = fold(text.value.trim())
  if (q.length < 2) return []
  const qd = digits(text.value)
  const has = (...vals: unknown[]) => vals.some((v) => fold(v).includes(q)) || (qd.length >= 4 && vals.some((v) => digits(v).includes(qd)))
  const out: Hit[] = []
  for (const p of pages.value) if (has(p.label)) out.push({ key: `p${p.to}`, kind: "Trang", icon: LayoutGrid, label: p.label, sub: p.to, to: p.to })
  for (const m of members.data.value?.data ?? []) {
    if (has(m.name, m.rd_code, m.phone, m.email, m.uid_code)) out.push({ key: `m${m.id}`, kind: "Thành viên", icon: UserRound, label: String(m.name || m.email), sub: [m.rd_code, m.role, m.phone].filter(Boolean).join(" · "), to: `/user_manager/members/${m.id}` })
  }
  for (const c of campaigns.data.value?.data ?? []) {
    if (has(c.name, c.code)) out.push({ key: `c${c.id}`, kind: "Chiến dịch", icon: Megaphone, label: String(c.name), sub: String(c.code || ""), to: `/campaigns/${c.id}` })
  }
  let n = 0
  for (const o of orders.data.value?.data ?? []) {
    const code = String(o.partner_order_id || o.external_order_id || "")
    if (n < 8 && code && fold(code).includes(q)) {
      n++
      out.push({ key: `o${o.id}`, kind: "Đơn hàng", icon: ReceiptText, label: code, sub: String(o.campaign_name || ""), to: `/report/orders?q=${encodeURIComponent(code)}` })
    }
  }
  for (const a of advertisers.data.value?.data ?? []) {
    if (has(a.name)) out.push({ key: `a${a.id}`, kind: "Nhà quảng cáo", icon: Building2, label: String(a.name), sub: "", to: `/partner/advertisers/${a.id}` })
  }
  return out.slice(0, 30)
})
const loading = computed(() => [members, campaigns, orders, advertisers].some((x) => x.isFetching.value))
watch(text, () => { active.value = 0 })

function show() {
  open.value = true
  nextTick(() => input.value?.focus())
}
function hide() {
  open.value = false
  text.value = ""
}
function go(h?: Hit) {
  if (!h) return
  hide()
  navigateTo(h.to)
}
function key(e: KeyboardEvent) {
  if (e.key === "ArrowDown") { e.preventDefault(); active.value = Math.min(hits.value.length - 1, active.value + 1) }
  else if (e.key === "ArrowUp") { e.preventDefault(); active.value = Math.max(0, active.value - 1) }
  else if (e.key === "Enter") { e.preventDefault(); go(hits.value[active.value]) }
  else if (e.key === "Escape") hide()
}
function hotkey(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") { e.preventDefault(); open.value ? hide() : show() }
}
onMounted(() => window.addEventListener("keydown", hotkey))
onBeforeUnmount(() => window.removeEventListener("keydown", hotkey))
const route = useRoute()
watch(() => route.fullPath, () => { if (open.value) hide() })
</script>

<template>
  <button type="button" class="hs__btn hub-press" aria-label="Tìm kiếm (Ctrl K)" title="Tìm kiếm (Ctrl K)" @click="show"><Search :size="16" /></button>
  <Teleport to="body">
    <div v-if="open" class="hs" role="dialog" aria-modal="true" aria-label="Tìm kiếm" @click.self="hide">
      <section class="hs__box">
        <label class="hs__field">
          <Search :size="18" />
          <input ref="input" v-model="text" type="text" inputmode="search" autocomplete="off" spellcheck="false" placeholder="Tìm thành viên, mã RD, SĐT, chiến dịch, mã đơn, trang…" @keydown="key" />
          <button type="button" class="hs__x" aria-label="Đóng" @click="hide"><X :size="16" /></button>
        </label>
        <div class="hs__list">
          <p v-if="text.trim().length < 2" class="hs__hint">Gõ ít nhất 2 ký tự. Có dấu hay không dấu đều được.</p>
          <p v-else-if="!hits.length" class="hs__hint">{{ loading ? "Đang tìm…" : `Không tìm thấy “${text.trim()}”.` }}</p>
          <button v-for="(h, i) in hits" :key="h.key" type="button" class="hs__hit" :class="{ 'hs__hit--on': i === active }" @mouseenter="active = i" @click="go(h)">
            <span class="hs__ico"><component :is="h.icon" :size="16" /></span>
            <span class="hs__main"><b>{{ h.label }}</b><small v-if="h.sub">{{ h.sub }}</small></span>
            <span class="hs__kind">{{ h.kind }}</span>
            <CornerDownLeft v-if="i === active" :size="14" class="hs__enter" />
          </button>
        </div>
        <footer class="hs__foot"><span>↑ ↓ chọn</span><span>Enter mở</span><span>Esc đóng</span><span>Ctrl K mở nhanh</span></footer>
      </section>
    </div>
  </Teleport>
</template>

<style>
.hs__btn { display: grid; place-items: center; width: 36px; height: 36px; border: 0; border-radius: 999px; background: transparent; color: inherit; cursor: pointer; }
.hs__btn:hover { background: var(--color-neutral-primary-strong, rgba(0, 0, 0, .05)); }
.hs { position: fixed; inset: 0; z-index: 960; display: flex; justify-content: center; align-items: flex-start; padding: 10vh 16px 16px; background: rgba(10, 8, 25, .4); }
.hs__box { width: min(620px, 100%); display: flex; flex-direction: column; max-height: 70vh; overflow: hidden; border-radius: 16px; border: 1px solid var(--hub-line, #e5e7eb); background: var(--hub-card, #fff); color: var(--hub-text, #111); box-shadow: 0 24px 60px rgba(0, 0, 0, .25); }
.hs__field { display: flex; align-items: center; gap: 10px; height: 56px; padding: 0 12px 0 16px; border-bottom: 1px solid var(--hub-line, #e5e7eb); color: var(--hub-muted, #6b7280); flex: none; }
.hs__field input { flex: 1; min-width: 0; height: 100%; border: 0 !important; outline: none; background: transparent !important; box-shadow: none !important; padding: 0 !important; color: var(--hub-text, #111) !important; font: inherit; font-size: 16px !important; }
.hs__x { display: grid; place-items: center; width: 32px; height: 32px; border: 0; border-radius: 8px; background: transparent; color: inherit; cursor: pointer; }
.hs__list { flex: 1; overflow-y: auto; overscroll-behavior: contain; padding: 6px; }
.hs__hint { margin: 0; padding: 26px 12px; text-align: center; font-size: 14px; color: var(--hub-muted, #6b7280); }
.hs__hit { display: flex; align-items: center; gap: 10px; width: 100%; padding: 8px 10px; border: 0; border-radius: 10px; background: transparent; color: inherit; font: inherit; text-align: left; cursor: pointer; }
.hs__hit--on { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); }
.hs__ico { display: grid; place-items: center; width: 32px; height: 32px; flex: none; border-radius: 9px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 12%, transparent); color: var(--hub-accent, #6d4aff); }
.hs__main { display: grid; flex: 1; min-width: 0; }
.hs__main b { font-size: 14px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.hs__main small { font-size: 12px; color: var(--hub-muted, #6b7280); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.hs__kind { flex: none; font-size: 11.5px; color: var(--hub-muted, #6b7280); }
.hs__enter { flex: none; color: var(--hub-muted, #6b7280); }
.hs__foot { display: flex; flex-wrap: wrap; gap: 14px; padding: 8px 14px; border-top: 1px solid var(--hub-line, #e5e7eb); font-size: 11.5px; color: var(--hub-muted, #6b7280); flex: none; }
@media (max-width: 767px) { .hs { padding-top: calc(12px + var(--sat, 0px)); } .hs__foot { display: none; } }
</style>
