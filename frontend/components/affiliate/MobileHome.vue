<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { format, startOfMonth } from "date-fns"
import { Bell, BellRing, Bot, FileText, Link2, Percent, Users, Wallet } from "lucide-vue-next"
import { usePush, useUnread } from "~/composables/useInbox"
import { api } from "~/lib/api/client"
import { statusLabel } from "~/lib/affiliate/present"
import { personInitials } from "~/lib/mx"
import { artColors, shortStamp, statusTone, tileColors, tileText, vnd } from "~/lib/aurora"
import type { OfferRate } from "~/lib/affiliate/offer"

// Phone home, "VIP Aurora" (owner, 2026-10-24, canvas 3RDVN HUB Redesign — Trang chủ): the greeting and the bell on
// the aurora light; the money card (what can be withdrawn, what is still tạm tính / on its way, the change against
// last month, this month's commission line, Rút tiền, the RD code); six glass shortcuts; the featured campaigns; the
// newest orders. Real numbers only — the design's "Hạng Kim cương" bar is left out: HUB has no member ranks.
const session = useSessionStore()
const tenant = useTenantStore()
const { can } = useAccess()
const unread = useUnread()
const name = computed(() => session.user?.display_name || session.user?.email || "")
const firstName = computed(() => name.value.trim().split(/\s+/).pop() || name.value)
const me = computed(() => tenant.context?.me)
const hello = (() => { const h = new Date().getHours(); return h < 11 ? "Chào buổi sáng" : h < 14 ? "Chào buổi trưa" : h < 18 ? "Chào buổi chiều" : "Chào buổi tối" })()

type Totals = { commission: number; approved: number }
type Overview = { totals: Totals; previous: Totals; spark: Record<string, number[]> }
const monthQuery = `from=${format(startOfMonth(new Date()), "yyyy-MM-dd")}&to=${format(new Date(), "yyyy-MM-dd")}`
const overview = useQuery({ queryKey: ["/api/v1/dashboard/overview", monthQuery], queryFn: () => api<{ data: Overview }>(`/api/v1/dashboard/overview?${monthQuery}`) })
const ov = computed(() => overview.data.value?.data)
// Thông báo về máy (owner, 2026-10-25: "pwa chưa có bắn thông báo push"): one tap from the home screen while this
// phone has not turned them on.
const push = usePush()
// Hôm nay on the card (owner, 2026-10-24: "thêm Số Lead đơn ngày hôm nay"): clicks, orders / leads and approved
// orders of today, by order date like the dashboard.
const todayQuery = `from=${format(new Date(), "yyyy-MM-dd")}&to=${format(new Date(), "yyyy-MM-dd")}`
const todayOv = useQuery({ queryKey: ["/api/v1/dashboard/overview", todayQuery], queryFn: () => api<{ data: { totals: { clicks?: number; orders?: number; approved?: number; commission?: number } } }>(`/api/v1/dashboard/overview?${todayQuery}`) })
const today = computed(() => {
  const t = todayOv.data.value?.data.totals
  const n = (v?: number) => (t ? (v ?? 0).toLocaleString("vi-VN") : "—")
  return [["Lead / đơn", n(t?.orders)], ["Đã duyệt", n(t?.approved)], ["Click", n(t?.clicks)]]
})
const change = computed(() => {
  const now = ov.value?.totals.commission
  const before = ov.value?.previous.commission
  if (now == null || !before) return null
  return ((now - before) / before) * 100
})
// The commission line of the month, drawn like the design's (area under a smooth line, a dot on today).
const spark = computed(() => {
  const v = ov.value?.spark.commission ?? []
  if (v.length < 2) return null
  const max = Math.max(...v, 1)
  const pts = v.map((n, i) => [(i / (v.length - 1)) * 320, 32 - (n / max) * 26] as const)
  let d = `M${pts[0]![0]} ${pts[0]![1]}`
  for (let i = 1; i < pts.length; i++) {
    const [x0, y0] = pts[i - 1]!
    const [x1, y1] = pts[i]!
    const mx = (x0 + x1) / 2
    d += ` C${mx} ${y0} ${mx} ${y1} ${x1} ${y1}`
  }
  const last = pts[pts.length - 1]!
  return { line: d, area: `${d} V38 H0 Z`, x: last[0], y: last[1] }
})

type WalletData = { member: boolean; balance?: { available: number; pending: number; held?: number; next_release?: string | null } }
const wallet = useQuery({ queryKey: ["/api/v1/wallet"], queryFn: () => api<{ data: WalletData }>("/api/v1/wallet"), enabled: computed(() => can("wallet.withdraw")) })
const w = computed(() => (wallet.data.value?.data?.member ? wallet.data.value.data.balance : undefined))
const card = computed(() => {
  if (w.value) {
    const sub = w.value.held ? `Tạm tính ${vnd(w.value.held)}` : w.value.pending ? `Đang chờ chuyển ${vnd(w.value.pending)}` : "Rút về tài khoản ngân hàng của bạn"
    return { label: "Hoa hồng khả dụng", value: w.value.available, sub }
  }
  return { label: "Hoa hồng đơn đã duyệt · tháng này", value: ov.value?.totals.commission ?? 0, sub: ov.value ? `${ov.value.totals.approved.toLocaleString("vi-VN")} đơn duyệt` : "" }
})
const cardNo = computed(() => {
  const rd = me.value?.rd_code || ""
  return rd ? `${rd.slice(0, 2)} •••• ${rd.slice(-4)}` : ""
})

const contract = useContractOn()
const tiles = computed(() => [
  { to: "/tracking", label: "Tạo link", icon: Link2, show: can("tracking.manage") },
  { to: "/user_manager/members", label: "Thành viên", icon: Users, show: can("publishers.read") },
  { to: "/payment/commission/pricing", label: "Khoán", icon: Percent, show: can("conversions.read") },
  { to: "/account/contract", label: "Hợp đồng", icon: FileText, show: contract.on.value },
  { to: "/payment/wallet", label: "Ví", icon: Wallet, show: can("wallet.withdraw") },
].filter((t) => t.show))

type Campaign = { id: string; name: string; status?: string; commission?: unknown; offer?: { banner_url?: string; thumb_url?: string; category?: string; commission_rates?: OfferRate[] } }
const myRates = useMyRates()
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Campaign[] }>("/api/v1/campaigns"), enabled: computed(() => can("campaigns.read")) })
const featured = computed(() => (campaigns.data.value?.data ?? []).filter((c) => !c.status || c.status === "active").slice(0, 8))
const pay = (c: Campaign) => { const h = myRates.headline(c.id, c.commission, c.offer?.commission_rates); return `${h.text}${h.unit}` }
const cover = (c: Campaign) => String(c.offer?.thumb_url || c.offer?.banner_url || "")

type Order = Record<string, unknown> & { id: string; status: string; biz_status?: string; campaign_name?: string; sale_amount?: number; created_at: string; updated_at?: string }
const recent = useQuery({ queryKey: ["/api/v1/conversions", "recent"], queryFn: () => api<{ data: Order[] }>("/api/v1/conversions?limit=50"), enabled: computed(() => can("conversions.read")) })
const orders = computed(() => [...(recent.data.value?.data ?? [])].sort((a, b) => String(b.updated_at ?? b.created_at).localeCompare(String(a.updated_at ?? a.created_at))).slice(0, 5))
const statuses = useOrderStatuses()
const base = (s: string) => (s === "paid" ? "approved" : s)
const label = (o: Order) => statuses.label(o.biz_status) || statusLabel(base(o.status))
const tone = (o: Order) => statusTone(statuses.color(o.biz_status) || undefined, base(o.status))
const code = (o: Order) => String(o.partner_order_id || o.external_order_id || o.id)
const short = (s: string) => (s.length > 18 ? `${s.slice(0, 11)}…${s.slice(-4)}` : s)
const openOrder = ref<Order | null>(null)
</script>

<template>
  <div class="au mh">
    <div class="au-glow" />
    <div class="mh__top">
      <span class="au-ini au-ini--round mh__av">
        <img v-if="session.user?.avatar_url" :src="session.user.avatar_url" alt="" />
        <template v-else>{{ personInitials(name) }}</template>
      </span>
      <div class="mh__hi"><span>{{ hello }}</span><b>{{ firstName }}</b></div>
      <InviteButton round />
      <NuxtLink to="/notifications" class="au-round" :aria-label="unread ? `Thông báo, ${unread} chưa đọc` : 'Thông báo'"><Bell :size="20" /><span v-if="unread" class="au-dot" /></NuxtLink>
    </div>

    <section class="au-money au-rise mh__card">
      <div class="au-money__sheen" />
      <div class="au-money__ring" style="right: -50px; top: -60px; width: 190px; height: 190px" />
      <div class="au-money__ring" style="right: -20px; top: -30px; width: 130px; height: 130px" />
      <div class="mh__cardtop">
        <svg width="38" height="28" viewBox="0 0 38 28" aria-hidden="true"><defs><linearGradient id="mhchip" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#F6E6B4" /><stop offset="1" stop-color="#C9A24D" /></linearGradient></defs><rect x="1" y="1" width="36" height="26" rx="6" fill="url(#mhchip)" /><path d="M1 10h12M1 18h12M25 10h12M25 18h12M13 1v26M25 1v26" stroke="rgba(90,60,10,.45)" stroke-width="1" fill="none" /></svg>
        <span class="au-money__label" style="flex: 1">{{ card.label }}</span>
        <AuLogo :width="40" />
      </div>
      <div class="au-money__big">{{ card.value.toLocaleString("vi-VN") }}<span> đ</span></div>
      <div class="mh__sub">
        <span>{{ card.sub }}</span>
        <span v-if="change != null" :class="change >= 0 ? 'au-up' : 'au-down'">{{ change >= 0 ? "▲" : "▼" }} {{ Math.abs(change).toLocaleString("vi-VN", { maximumFractionDigits: 0 }) }}% so tháng trước</span>
      </div>
      <svg v-if="spark" class="mh__spark" viewBox="0 0 320 38" preserveAspectRatio="none" aria-hidden="true">
        <defs><linearGradient id="mhspk" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#fff" stop-opacity=".35" /><stop offset="1" stop-color="#fff" stop-opacity="0" /></linearGradient></defs>
        <path :d="spark.area" fill="url(#mhspk)" />
        <path :d="spark.line" fill="none" stroke="#fff" stroke-width="2" stroke-linecap="round" vector-effect="non-scaling-stroke" />
      </svg>
      <div class="mh__today">
        <span class="mh__todaylabel">Hôm nay</span>
        <div v-for="[l, v] in today" :key="l"><b class="au-num">{{ v }}</b><span>{{ l }}</span></div>
      </div>
      <div class="mh__cardfoot">
        <NuxtLink v-if="w" to="/payment/wallet" class="mh__withdraw"><Wallet :size="18" />Rút tiền</NuxtLink>
        <span class="mh__no">{{ cardNo }}</span>
      </div>
    </section>

    <section v-if="push.supported.value && !push.subscribed.value" class="au-card mh__push">
      <div class="mh__pushrow"><span class="au-ico"><BellRing :size="20" /></span><div><b>Nhận thông báo trên điện thoại</b><small class="au-muted">{{ push.permission.value === "denied" ? "Máy đang chặn: mở Cài đặt → Thông báo → 3RDHub, bật Cho phép thông báo." : "Đơn mới, đơn duyệt, hoa hồng vào ví… báo ngay về máy." }}</small></div></div>
      <small v-if="push.error.value" class="mh__pusherr">{{ push.error.value }}</small>
      <button v-if="push.permission.value !== 'denied'" type="button" class="au-btn au-btn--sm" :disabled="push.busy.value" @click="push.enable">Bật thông báo</button>
    </section>
    <nav v-if="tiles.length" class="mh__tiles" aria-label="Lối tắt">
      <NuxtLink v-for="t in tiles" :key="t.to" :to="t.to" class="au-glass mh__tile"><span class="au-ico"><component :is="t.icon" :size="20" :stroke-width="2.3" /></span>{{ t.label }}</NuxtLink>
    </nav>

    <template v-if="featured.length">
      <div class="au-h2 mh__pad"><h2>Chiến dịch nổi bật</h2><NuxtLink to="/campaigns">Tất cả</NuxtLink></div>
      <div class="mh__strip">
        <NuxtLink v-for="c in featured" :key="c.id" :to="`/campaigns/${c.id}`" class="au-glass mh__camp">
          <span class="mh__blob" :style="tileColors(c.name)" />
          <img v-if="cover(c)" :src="cover(c)" alt="" class="mh__campimg" loading="lazy" />
          <span v-else class="mh__camptile" :style="artColors(c.name)">{{ tileText(c.name) }}</span>
          <span class="mh__campfoot"><small>{{ c.offer?.category || "Chiến dịch" }}</small><b>{{ c.name }}</b><strong>{{ pay(c) }}</strong></span>
        </NuxtLink>
      </div>
    </template>

    <template v-if="can('conversions.read')">
      <div class="au-h2 mh__pad"><h2>Đơn gần đây</h2><NuxtLink to="/report/orders">Tất cả</NuxtLink></div>
      <div class="mh__orders">
        <button v-for="o in orders" :key="o.id" type="button" class="au-glass mh__order" @click="openOrder = o">
          <span class="au-ini mh__oini" :style="tileColors(String(o.campaign_name || ''))">{{ tileText(String(o.campaign_name || "Đơn")) }}</span>
          <span class="mh__omain"><b>{{ o.campaign_name || "Đơn hàng" }}</b><small>{{ short(code(o)) }} · {{ shortStamp(o.updated_at || o.created_at) }}</small></span>
          <span class="mh__oend"><b class="au-num">{{ vnd(o.sale_amount) }}</b><small :style="{ color: tone(o) }">{{ label(o) }}</small></span>
        </button>
        <p v-if="recent.data.value && !orders.length" class="au-empty">Chưa có đơn.</p>
      </div>
    </template>

    <MobileOrderDetail :order="openOrder" @close="openOrder = null" />
  </div>
</template>

<style scoped>
.mh { gap: 0; padding-top: calc(22px + var(--sat, env(safe-area-inset-top, 0px))); }
.mh__pad { padding: 14px 18px 0; margin: 12px 0 10px; }
.mh__top { display: flex; align-items: center; gap: 10px; padding: 0 18px; }
.mh__av { width: 42px; height: 42px; overflow: hidden; font-weight: 600; }
.mh__av img { width: 100%; height: 100%; object-fit: cover; }
.mh__hi { flex: 1; display: grid; line-height: 1.25; min-width: 0; }
.mh__hi span { font-size: 12px; color: var(--au-muted); }
.mh__hi b { font-size: 16px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mh__card { margin: 20px 16px 0; }
.mh__card > :not(.au-money__ring):not(.au-money__sheen) { position: relative; }
.mh__push { display: grid; gap: 10px; margin: 14px 16px 0; }
.mh__pushrow { display: flex; gap: 12px; align-items: center; }
.mh__pushrow > div { display: grid; gap: 2px; min-width: 0; }
.mh__pusherr { color: var(--au-red); }
.mh__today { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 6px; margin-top: 10px; padding: 8px; border-radius: 14px; background: rgba(7, 6, 15, .32); }
.mh__todaylabel { grid-column: 1 / -1; padding: 0 4px; font-size: 10.5px; font-weight: 600; letter-spacing: .08em; text-transform: uppercase; opacity: .8; }
.mh__today > div { display: grid; justify-items: center; gap: 1px; min-width: 0; padding: 4px 2px; }
.mh__today b { font-size: 18px; font-weight: 600; }
.mh__today div span { font-size: 11.5px; opacity: .85; white-space: nowrap; }
.mh__cardtop { display: flex; align-items: center; gap: 10px; }
.mh__sub { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; margin-top: 2px; font-size: 12.5px; }
.mh__sub > span:first-child { opacity: .85; }
.mh__spark { display: block; width: 100%; height: 38px; margin-top: 8px; }
.mh__cardfoot { display: flex; align-items: center; gap: 10px; margin-top: 12px; }
.mh__withdraw { display: inline-flex; align-items: center; gap: 8px; height: 44px; padding: 0 20px; border-radius: 22px; background: #fff; box-shadow: 0 0 24px rgba(255, 255, 255, .35); color: #07060f !important; font-weight: 600; text-decoration: none; }
.mh__no { flex: 1; font-size: 11px; letter-spacing: 2px; opacity: .7; text-align: right; }
.mh__tiles { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; padding: 18px 16px 0; }
.mh__tile { display: grid; justify-items: start; gap: 14px; padding: 13px; border-radius: 20px; text-decoration: none; color: var(--au-text); font-size: 13px; font-weight: 600; }
.mh__tile .au-ico { width: 36px; height: 36px; }
.mh__strip { display: flex; gap: 12px; padding: 0 16px; overflow-x: auto; scrollbar-width: none; }
.mh__strip::-webkit-scrollbar { display: none; }
.mh__camp { position: relative; flex: none; width: 172px; height: 184px; padding: 14px; border-radius: 24px; overflow: hidden; text-decoration: none; color: var(--au-text); }
.mh__blob { position: absolute; right: -34px; top: -34px; width: 130px; height: 130px; border-radius: 50%; background: linear-gradient(135deg, var(--c1), var(--c2)); opacity: .95; }
.mh__campimg { position: absolute; left: 0; top: 0; width: 100%; height: 56%; object-fit: cover; }
.mh__camptile { position: relative; display: grid; place-items: center; width: 38px; height: 38px; border-radius: 12px; background: rgba(7, 6, 15, .55); border: 1px solid rgba(255, 255, 255, .25); font-weight: 600; font-size: 13px; color: #fff; }
.mh__campfoot { position: absolute; left: 14px; bottom: 14px; right: 14px; display: grid; }
.mh__campfoot small { font-size: 11px; color: var(--au-muted); }
.mh__campfoot b { font-size: 16px; letter-spacing: -.3px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mh__campfoot strong { font-size: 18px; font-weight: 600; letter-spacing: -.01em; color: #fff; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mh__orders { display: grid; gap: 10px; padding: 0 16px; }
.mh__order { display: flex; align-items: center; gap: 12px; padding: 12px; border-radius: 18px; color: var(--au-text); font: inherit; text-align: left; cursor: pointer; width: 100%; }
.mh__oini { width: 42px; height: 42px; font-size: 13px; color: #07060f; }
.mh__omain { flex: 1; min-width: 0; display: grid; }
.mh__omain b { font-size: 14px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mh__omain small { font-size: 12px; color: var(--au-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mh__oend { display: grid; justify-items: end; text-align: right; }
.mh__oend b { font-size: 14px; white-space: nowrap; }
.mh__oend small { font-size: 12px; font-weight: 600; white-space: nowrap; }
</style>

<style>
/* The home runs edge to edge under the status bar: its own header is the top of the screen. */
html .hub-astra .nova-content:has(.mh) { padding-top: 0 !important; padding-left: 0 !important; padding-right: 0 !important; }
</style>
