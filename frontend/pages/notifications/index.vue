<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { formatDistanceToNowStrict } from "date-fns"
import { vi } from "date-fns/locale"
import { BadgeCheck, Bell, BellRing, CheckCheck, MessageCircle, Megaphone, PackageX, ShoppingCart, UserPlus, Wallet } from "lucide-vue-next"
import type { Component } from "vue"
import { api } from "~/lib/api/client"
import { inboxCategories, inboxCategory, inboxKey, useInboxActions, usePush, useUnread, type InboxCategory, type InboxItem } from "~/composables/useInbox"

// Thông báo: the person's own inbox (owner, 2026-10-08: "cái thông báo cho có chứ có làm đc qq gì đâu"). Every
// event the unit notifies about lands here — tap one to open what it is about — and, once turned on, also arrives
// as a phone notification. Open to everyone signed in: each person only sees their own.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

const query = useQuery({ queryKey: inboxKey, queryFn: () => api<{ data: InboxItem[] }>("/api/v1/tenant/notifications") })
const items = computed(() => query.data.value?.data ?? [])
const unread = useUnread()
const { open, readAll } = useInboxActions()
const push = usePush()

function iconFor(kind: string): { icon: Component; tone: string } {
  if (kind.includes("order") && kind.includes("cancel")) return { icon: ShoppingCart, tone: "#e5487a" }
  if (kind.includes("order")) return { icon: ShoppingCart, tone: "#2f6fed" }
  if (kind.includes("wallet") || kind.includes("withdraw") || kind.includes("payout")) return { icon: Wallet, tone: "#16a34a" }
  if (kind.includes("kyc")) return { icon: BadgeCheck, tone: "#7c4dff" }
  if (kind.includes("join")) return { icon: Megaphone, tone: "#f59e0b" }
  if (kind.includes("comment")) return { icon: MessageCircle, tone: "#0ea5e9" }
  if (kind.includes("member")) return { icon: UserPlus, tone: "#0d9488" }
  if (kind.includes("lost")) return { icon: PackageX, tone: "#ea580c" }
  return { icon: Bell, tone: "#64748b" }
}
// Loại (owner, 2026-10-24): Đơn hàng, Thư (hợp đồng, định danh, chiến dịch, bình luận), Ví, Hệ thống — on phone
// and computer, each paged.
type Cat = "" | InboxCategory
const catOf = inboxCategory
const cat = ref<Cat>("")
const cats = computed(() => {
  const n = (c: Cat) => items.value.filter((x) => !x.read_at && (!c || catOf(x.kind) === c)).length
  return inboxCategories.map(([key, label]) => ({ key, label, n: n(key) }))
})
const inCat = computed(() => items.value.filter((x) => !cat.value || catOf(x.kind) === cat.value))
const unreadHere = computed(() => inCat.value.filter((x) => !x.read_at).length)
// Phone (concept M1, 2026-10-11): gradient header with "Đọc hết", Tất cả / Chưa đọc, grouped by day.
const phone = usePhone()
const onlyUnread = ref(false)
const shown = computed(() => (onlyUnread.value ? inCat.value.filter((n) => !n.read_at) : inCat.value))
const dayLabel = (iso: string) => {
  const d = new Date(iso)
  const t = new Date()
  const key = (x: Date) => `${x.getFullYear()}-${x.getMonth()}-${x.getDate()}`
  const y = new Date(t)
  y.setDate(t.getDate() - 1)
  if (key(d) === key(t)) return "HÔM NAY"
  if (key(d) === key(y)) return "HÔM QUA"
  return d.toLocaleDateString("vi-VN", { day: "2-digit", month: "2-digit", year: "numeric" })
}
const byDay = computed(() => {
  const out: { day: string; items: InboxItem[] }[] = []
  for (const n of shown.value) {
    const day = dayLabel(n.created_at)
    const last = out[out.length - 1]
    if (last && last.day === day) last.items.push(n)
    else out.push({ day, items: [n] })
  }
  return out
})
const ago = (iso: string) => {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? "" : formatDistanceToNowStrict(d, { addSuffix: true, locale: vi })
}
const pager = usePager(shown, 20)
// Phone: the list paged, then grouped by day.
const phonePager = usePager(shown, 20)
watch([onlyUnread, cat], () => { phonePager.reset(); pager.reset() })
const phoneDays = computed(() => {
  const out: { day: string; items: InboxItem[] }[] = []
  for (const n of phonePager.rows) {
    const day = dayLabel(n.created_at)
    const last = out[out.length - 1]
    if (last && last.day === day) last.items.push(n)
    else out.push({ day, items: [n] })
  }
  return out
})
</script>

<template>
  <div v-if="phone" class="au nt2">
    <!-- Thông báo, "VIP Aurora" (owner, 2026-10-24): glass cards by day, paged, Tất cả / Chưa đọc. -->
    <div class="au-glow" style="height: 300px" />
    <AuHead title="Thông báo" :sub="unread ? `${unread} chưa đọc` : 'Đã đọc hết'" back fallback="/dashboard">
      <button v-if="unread > 0" type="button" class="au-btn au-btn--sm" @click="readAll"><CheckCheck :size="16" />Đọc hết</button>
    </AuHead>
    <div class="au-bar">
      <div class="au-chips" role="group" aria-label="Loại thông báo">
        <button v-for="c in cats" :key="c.key" type="button" class="au-chip" :aria-pressed="cat === c.key" @click="cat = c.key">{{ c.label }}<b v-if="c.n">{{ c.n }}</b></button>
      </div>
      <div class="au-chips">
        <button type="button" class="au-chip" :aria-pressed="!onlyUnread" @click="onlyUnread = false">Tất cả</button>
        <button type="button" class="au-chip" :aria-pressed="onlyUnread" @click="onlyUnread = true">Chưa đọc<b v-if="unreadHere">{{ unreadHere }}</b></button>
      </div>
    </div>
    <div class="au-body">
      <section v-if="push.supported.value && !push.subscribed.value" class="au-card nt2__push">
        <div class="nt2__pushrow"><span class="au-ico"><BellRing :size="20" /></span><div><b>Nhận thông báo trên điện thoại</b><small class="au-muted">{{ push.permission.value === "denied" ? "Máy đang chặn: mở Cài đặt → Thông báo → 3RDVN, bật Cho phép thông báo." : "Đơn mới, đơn duyệt, hoa hồng vào ví…" }}</small></div></div>
        <p v-if="push.error.value" class="nt2__err">{{ push.error.value }}</p>
        <button v-if="push.permission.value !== 'denied'" type="button" class="au-btn au-btn--sm" :disabled="push.busy.value" @click="push.enable">Bật thông báo</button>
      </section>
      <template v-for="g in phoneDays" :key="g.day">
        <span class="nt2__day">{{ g.day }}</span>
        <div class="au-list">
          <button v-for="n in g.items" :key="n.id" type="button" class="au-row nt2__item" :class="{ 'nt2__item--new': !n.read_at }" @click="open(n)">
            <span class="nt2__ico" :style="{ color: iconFor(n.kind).tone, background: `color-mix(in srgb, ${iconFor(n.kind).tone} 18%, transparent)` }"><component :is="iconFor(n.kind).icon" :size="20" /></span>
            <span class="nt2__text"><b>{{ n.title }}</b><small>{{ n.body }}</small><em>{{ ago(n.created_at) }}</em></span>
            <i v-if="!n.read_at" class="nt2__dot" aria-label="Chưa đọc" />
          </button>
        </div>
      </template>
      <AuPager :pager="phonePager" />
      <p v-if="query.data.value && !shown.length" class="au-empty">{{ cat && !onlyUnread ? "Không có thông báo nào ở mục này." : onlyUnread ? "Không còn thông báo chưa đọc." : "Chưa có thông báo nào. Khi có đơn mới, đơn được duyệt, hoa hồng vào ví… thông báo sẽ hiện ở đây." }}</p>
      <p v-else-if="query.isError.value" class="au-empty">Không tải được thông báo.</p>
    </div>
  </div>
  <div v-else class="inbox">
    <header class="inbox__head">
      <h1>Thông báo</h1>
      <button v-if="unread > 0" type="button" class="inbox__all" @click="readAll"><CheckCheck :size="16" /> Đọc hết</button>
    </header>

    <section v-if="push.supported.value && !push.subscribed.value" class="inbox__push">
      <span class="inbox__push-icon"><BellRing :size="22" /></span>
      <div>
        <b>Nhận thông báo trên điện thoại</b>
        <p v-if="push.permission.value === 'denied'">Máy đang chặn thông báo của 3RDVN. Mở <b>Cài đặt → Thông báo → 3RDVN</b>, bật <b>Cho phép thông báo</b>, rồi quay lại đây.</p>
        <p v-else>Có đơn mới, đơn được duyệt, hoa hồng vào ví… máy báo ngay, kể cả khi không mở app.</p>
        <p v-if="push.error.value" class="inbox__err">{{ push.error.value }}</p>
      </div>
      <button v-if="push.permission.value !== 'denied'" type="button" class="inbox__on" :disabled="push.busy.value" @click="push.enable">Bật thông báo</button>
    </section>

    <div class="inbox__tabs" role="group" aria-label="Loại thông báo">
      <button v-for="c in cats" :key="c.key" type="button" :aria-pressed="cat === c.key" @click="cat = c.key">{{ c.label }}<b v-if="c.n">{{ c.n }}</b></button>
      <span class="inbox__sep" />
      <button type="button" :aria-pressed="onlyUnread" @click="onlyUnread = !onlyUnread">Chỉ chưa đọc</button>
    </div>
    <div v-if="shown.length" class="inbox__list">
      <button v-for="n in pager.rows" :key="n.id" type="button" class="inbox__item" :class="{ 'inbox__item--new': !n.read_at }" @click="open(n)">
        <span class="inbox__icon" :style="{ color: iconFor(n.kind).tone, background: `color-mix(in srgb, ${iconFor(n.kind).tone} 14%, transparent)` }">
          <component :is="iconFor(n.kind).icon" :size="20" />
        </span>
        <span class="inbox__text">
          <span class="inbox__title">{{ n.title }}</span>
          <span class="inbox__body">{{ n.body }}</span>
          <span class="inbox__time">{{ ago(n.created_at) }}</span>
        </span>
        <i v-if="!n.read_at" class="inbox__dot" aria-label="Chưa đọc" />
      </button>
      <ListPager :pager="pager" />
    </div>
    <p v-else-if="query.data.value && items.length" class="inbox__empty">Không có thông báo nào ở mục này.</p>
    <p v-else-if="query.data.value" class="inbox__empty">Chưa có thông báo nào. Khi có đơn mới, đơn được duyệt, hoa hồng vào ví… thông báo sẽ hiện ở đây.</p>
    <p v-else-if="query.isError.value" class="inbox__empty">Không tải được thông báo.</p>
  </div>
</template>

<style scoped>
.inbox { display: grid; gap: 12px; max-width: 720px; margin: 0 auto; width: 100%; }
.inbox__head { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.inbox__head h1 { margin: 0; font-size: 1.35rem; font-weight: 700; color: var(--hub-text, var(--color-heading)); }
.inbox__all { display: inline-flex; align-items: center; gap: 6px; min-height: 40px; padding: 0 12px; border: 0; border-radius: 999px; background: transparent; color: var(--hub-accent, #1557d4); font: inherit; font-weight: 600; font-size: 14px; cursor: pointer; }
.inbox__push { display: grid; grid-template-columns: auto 1fr; gap: 12px; align-items: start; padding: 14px; border-radius: 18px; border: 1px solid color-mix(in srgb, var(--hub-accent, #1557d4) 35%, transparent); background: color-mix(in srgb, var(--hub-accent, #1557d4) 8%, var(--hub-card, #fff)); }
.inbox__push-icon { width: 42px; height: 42px; border-radius: 13px; display: grid; place-items: center; color: #fff; background: var(--hub-accent, #1557d4); }
.inbox__push b { font-size: 15px; color: var(--hub-text, var(--color-heading)); }
.inbox__push p { margin: 4px 0 0; font-size: 13px; line-height: 1.45; color: var(--hub-muted, var(--color-body-subtle)); }
.inbox__err { color: #dc2626 !important; }
.inbox__on { grid-column: 1 / -1; min-height: 46px; border: 0; border-radius: 14px; background: var(--hub-accent, #1557d4); color: #fff; font: inherit; font-size: 15px; font-weight: 700; cursor: pointer; }
.inbox__on:disabled { opacity: .7; }
.inbox__tabs { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.inbox__tabs button { display: inline-flex; align-items: center; gap: 6px; height: 34px; padding: 0 14px; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-card, #fff); color: var(--hub-text, inherit); font: inherit; font-size: 13.5px; font-weight: 600; cursor: pointer; }
.inbox__tabs button[aria-pressed="true"] { background: var(--hub-accent, #1557d4) !important; border-color: var(--hub-accent, #1557d4); color: #fff !important; }
.inbox__tabs b { min-width: 18px; padding: 0 5px; border-radius: 999px; background: #e5487a; color: #fff; font-size: 11px; line-height: 18px; text-align: center; }
.inbox__sep { flex: 1; }
.inbox__list { display: grid; border-radius: 18px; overflow: hidden; border: 1px solid var(--hub-line, var(--color-border-default)); background: var(--hub-card, var(--color-neutral-primary)); }
.inbox__item { position: relative; display: flex; gap: 12px; align-items: flex-start; width: 100%; padding: 14px; border: 0; border-bottom: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; text-align: left; font: inherit; color: inherit; cursor: pointer; }
.inbox__item:last-child { border-bottom: 0; }
.inbox__item--new { background: color-mix(in srgb, var(--hub-accent, #1557d4) 6%, transparent); }
.inbox__icon { flex-shrink: 0; width: 40px; height: 40px; border-radius: 12px; display: grid; place-items: center; }
.inbox__text { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 3px; }
.inbox__title { font-size: 14.5px; font-weight: 700; color: var(--hub-text, var(--color-heading)); }
.inbox__body { font-size: 13.5px; line-height: 1.45; color: var(--hub-text, var(--color-heading)); opacity: .85; white-space: pre-line; display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.inbox__time { font-size: 12px; color: var(--hub-muted, var(--color-body-subtle)); }
.inbox__dot { flex-shrink: 0; width: 9px; height: 9px; margin-top: 6px; border-radius: 50%; background: var(--hub-accent, #1557d4); }
.inbox__empty { margin: 0; padding: 28px 16px; text-align: center; font-size: 14px; color: var(--hub-muted, var(--color-body-subtle)); border-radius: 18px; border: 1px dashed var(--hub-line, var(--color-border-default)); }
.nt-push { gap: 12px; }
.nt-push__icon { color: #fff; background: var(--mx-grad); }
.nt-err { color: #dc2626; }
.nt-on { width: 100%; }
.nt-group { padding-bottom: 4px; }
.nt-group h2 { margin: 8px 0 2px; font-size: 12px; font-weight: 800; letter-spacing: .03em; color: var(--mx-muted) !important; }
.nt-item { align-items: flex-start; }
.nt-item--new b { color: var(--mx-violet); }
.nt-text { display: flex; flex-direction: column; gap: 3px; min-width: 0; flex: 1; }
.nt-text b { font-size: 14px; }
.nt-text small { font-size: 12.5px; line-height: 1.4; color: var(--mx-muted); white-space: pre-line; display: -webkit-box; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
.nt-text em { font-style: normal; font-size: 11.5px; color: var(--mx-muted); }
.nt-dot { flex-shrink: 0; width: 8px; height: 8px; margin-top: 6px; border-radius: 50%; background: #ff3d57; }
</style>

<style>
.nt2__push { display: grid; gap: 10px; }
.nt2__pushrow { display: flex; gap: 12px; align-items: center; }
.nt2__pushrow > div { display: grid; gap: 2px; min-width: 0; }
.nt2__pushrow small { font-size: 12.5px; }
.nt2__err { margin: 0; color: var(--au-red); font-size: 13px; }
.nt2__day { margin: 4px 2px -4px; font-size: 12px; font-weight: 600; letter-spacing: .06em; color: var(--au-muted); }
.nt2__item { align-items: flex-start; }
.nt2__item--new { background: rgba(124, 92, 255, .08); }
.nt2__ico { display: grid; place-items: center; width: 40px; height: 40px; flex: none; border-radius: 12px; }
.nt2__text { display: grid; gap: 2px; flex: 1; min-width: 0; }
.nt2__text b { font-weight: 600; font-size: 14px; }
.nt2__text small { font-size: 13px; color: var(--au-soft); overflow-wrap: anywhere; }
.nt2__text em { font-style: normal; font-size: 12px; color: var(--au-muted); }
.nt2__dot { flex: none; width: 8px; height: 8px; margin-top: 6px; border-radius: 50%; background: var(--au-pink); }
</style>
