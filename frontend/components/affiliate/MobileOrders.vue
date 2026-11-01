<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { CalendarDays, Search, SlidersHorizontal, UserRound, Users, X } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { statusLabel } from "~/lib/affiliate/present"
import { quickRanges, quickWindow } from "~/lib/mx"
import { shortStamp, statusTone, tileColors, tileText, vnd } from "~/lib/aurora"

// Đơn hàng on a phone, "VIP Aurora" (owner, 2026-10-24, canvas H_Orders): search by order id, the time range behind
// the calendar button, the unit's own statuses as chips (Tất cả, Chờ xử lý, Chờ giải ngân, Đã duyệt, Hủy / Từ chối …),
// a count line, then one glass card per order — campaign tile, name, status, order id, value, time and, for people who
// manage members, the Publisher. Same list and rights as the desktop report (GET /conversions, scoped by the server).
type Order = Record<string, unknown> & { id: string; status: string; biz_status?: string; created_at: string; updated_at?: string; campaign_id?: string; publisher_id?: string; sale_amount?: number; publisher_commission?: number }

const { can } = useAccess()
const names = useNetworkNames()
const statuses = useOrderStatuses()
const query = useQuery({ queryKey: ["/api/v1/conversions"], queryFn: () => api<{ data: Order[] }>("/api/v1/conversions") })
const all = computed(() => query.data.value?.data ?? [])
const showPublisher = computed(() => can("publishers.read"))
// Owner, 2026-10-24: each order shows its campaign's own picture (else the colour tile), and managers see the
// member's TeamLead and AM under the Publisher.
type Camp = { id: string; offer?: { thumb_url?: string; banner_url?: string } }
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Camp[] }>("/api/v1/campaigns") })
const logos = computed(() => new Map((campaigns.data.value?.data ?? []).map((c) => [c.id, String(c.offer?.thumb_url || c.offer?.banner_url || "")])))
type Person = { id: string; name?: string; team_lead_name?: string; am_name?: string }
const people = useQuery({ queryKey: ["/api/v1/publishers"], queryFn: () => api<{ data: Person[] }>("/api/v1/publishers"), enabled: showPublisher })
const line = computed(() => new Map((people.data.value?.data ?? []).map((p) => [p.id, p])))

const ranges = [...quickRanges, { key: "all", label: "Tất cả" }, { key: "custom", label: "Chọn ngày" }] as const
const range = ref<(typeof ranges)[number]["key"]>("month")
const pickRange = ref(false)
const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`
const fromDay = ref(iso(new Date(new Date().getFullYear(), new Date().getMonth(), 1)))
const toDay = ref(iso(new Date()))
const status = ref("")
const q = ref(String(useRoute().query.q || "")) // a search result (HubSearch) can hand over an order code
function chooseRange(key: (typeof ranges)[number]["key"]) {
  range.value = key
  if (key !== "custom") pickRange.value = false
}

const base = (s: string) => (s === "paid" ? "approved" : s)
const keyOf = (o: Order) => String(o.biz_status || base(o.status))
const win = computed(() => {
  if (range.value === "all") return null
  if (range.value === "custom") {
    const from = new Date(`${fromDay.value || "2000-01-01"}T00:00:00`)
    const to = new Date(`${toDay.value || iso(new Date())}T00:00:00`)
    return { from, to: new Date(to.getTime() + 86_400_000) }
  }
  return quickWindow(range.value)
})
const inRange = computed(() => all.value.filter((o) => {
  if (!win.value) return true
  const t = new Date(o.created_at)
  return t >= win.value.from && t < win.value.to
}))
const needle = computed(() => q.value.trim().toLocaleLowerCase("vi"))
// Bộ lọc đơn (owner, 2026-10-24: "lọc đơn hàng mà m làm bộ lọc của thành viên?"): campaign, member, TeamLead, AM
// and the order of the list, in a sheet behind the filter button; status and time stay as chips / calendar.
const sheet = ref(false)
const campF = ref("")
const pubF = ref("")
const tlF = ref("")
const amF = ref("")
const sortBy = ref<"new" | "old" | "sale" | "commission" | "updated">("new")
const uniq = (xs: string[]) => [...new Set(xs.filter(Boolean))].sort((a, b) => a.localeCompare(b, "vi"))
const campOptions = computed(() => uniq(all.value.map((o) => String(o.campaign_id || ""))).map((id) => ({ id, name: names.campaign(id) || id })).sort((a, b) => a.name.localeCompare(b.name, "vi")))
const pubOptions = computed(() => uniq(all.value.map((o) => String(o.publisher_id || ""))).map((id) => ({ id, name: names.publisher(id) || id })).sort((a, b) => a.name.localeCompare(b.name, "vi")))
const tlOptions = computed(() => uniq(all.value.map((o) => line.value.get(String(o.publisher_id))?.team_lead_name ?? "")))
const amOptions = computed(() => uniq(all.value.map((o) => line.value.get(String(o.publisher_id))?.am_name ?? "")))
const more = computed(() => [campF.value, pubF.value, tlF.value, amF.value].filter(Boolean).length + (sortBy.value !== "new" ? 1 : 0))
function clearMore() { campF.value = ""; pubF.value = ""; tlF.value = ""; amF.value = ""; sortBy.value = "new" }
const picked = (o: Order) => (!campF.value || o.campaign_id === campF.value) && (!pubF.value || o.publisher_id === pubF.value)
  && (!tlF.value || line.value.get(String(o.publisher_id))?.team_lead_name === tlF.value)
  && (!amF.value || line.value.get(String(o.publisher_id))?.am_name === amF.value)
const searched = computed(() => inRange.value.filter(picked).filter((o) => !needle.value || [o.external_order_id, o.partner_order_id, o.partner_conversion_id, o.id, names.campaign(o.campaign_id), showPublisher.value ? names.publisher(o.publisher_id) : ""].some((v) => String(v ?? "").toLocaleLowerCase("vi").includes(needle.value))))
// The chips: the unit's statuses that have orders in the range.
const chips = computed(() => {
  const counts = new Map<string, number>()
  for (const o of searched.value) counts.set(keyOf(o), (counts.get(keyOf(o)) ?? 0) + 1)
  const unit = statuses.list.value.map((s) => ({ key: s.key, label: s.label, n: counts.get(s.key) ?? 0 }))
  const known = new Set(unit.map((s) => s.key))
  const bare = [...counts.keys()].filter((k) => !known.has(k)).map((k) => ({ key: k, label: statusLabel(k), n: counts.get(k) ?? 0 }))
  return [{ key: "", label: "Tất cả", n: searched.value.length }, ...unit.filter((s) => s.n > 0), ...bare]
})
const list = computed(() => {
  const rows = searched.value.filter((o) => !status.value || keyOf(o) === status.value)
  const t = (v?: string) => new Date(String(v ?? "")).getTime() || 0
  if (sortBy.value === "old") return [...rows].sort((a, b) => t(a.created_at) - t(b.created_at))
  if (sortBy.value === "sale") return [...rows].sort((a, b) => (Number(b.sale_amount) || 0) - (Number(a.sale_amount) || 0))
  if (sortBy.value === "commission") return [...rows].sort((a, b) => (Number(b.publisher_commission) || 0) - (Number(a.publisher_commission) || 0))
  if (sortBy.value === "updated") return [...rows].sort((a, b) => t(b.updated_at || b.created_at) - t(a.updated_at || a.created_at))
  return [...rows].sort((a, b) => t(b.created_at) - t(a.created_at))
})
const vnDay = (v: string) => v.split("-").reverse().join("/")
const rangeLabel = computed(() => (range.value === "custom" ? `${vnDay(fromDay.value)} – ${vnDay(toDay.value)}` : ranges.find((r) => r.key === range.value)?.label ?? ""))
const label = (o: Order) => statuses.label(o.biz_status) || statusLabel(base(o.status))
const tone = (o: Order) => statusTone(statuses.color(o.biz_status) || undefined, base(o.status))
const code = (o: Order) => String(o.partner_order_id || o.external_order_id || o.id)
const campaign = (o: Order) => names.campaign(o.campaign_id) || String(o.campaign_name || "Đơn hàng")
const open = ref<Order | null>(null)
const pager = usePager(list, 20)
watch([status, range, q, fromDay, toDay, campF, pubF, tlF, amF, sortBy], () => pager.reset())
</script>

<template>
  <div class="au mo">
    <div class="au-glow" style="height: 300px" />
    <AuHead title="Đơn hàng" />
    <!-- Search and filters stay on screen while the list scrolls (owner, 2026-10-24). -->
    <div class="au-bar">
      <div class="au-tools">
        <label class="au-search"><Search :size="18" /><input v-model="q" type="text" inputmode="search" enterkeyhint="search" autocomplete="off" autocorrect="off" spellcheck="false" placeholder="Tìm mã đơn, chiến dịch, người" aria-label="Tìm đơn" /></label>
        <button type="button" class="au-round mo__cal" :aria-pressed="pickRange" aria-label="Khoảng thời gian" @click="pickRange = !pickRange"><CalendarDays :size="20" /></button>
        <button type="button" class="au-round mo__cal" :aria-pressed="more > 0" aria-label="Bộ lọc đơn" @click="sheet = true"><SlidersHorizontal :size="20" /><span v-if="more" class="au-count">{{ more }}</span></button>
      </div>
      <div v-if="pickRange" class="au-chips" role="group" aria-label="Khoảng thời gian">
        <button v-for="r in ranges" :key="r.key" type="button" class="au-chip" :aria-pressed="range === r.key" @click="chooseRange(r.key)">{{ r.label }}</button>
      </div>
      <div v-if="pickRange && range === 'custom'" class="mo__days">
        <label><span>Từ ngày</span><input v-model="fromDay" type="date" :max="toDay" /></label>
        <label><span>Đến ngày</span><input v-model="toDay" type="date" :min="fromDay" /></label>
        <button type="button" class="au-btn au-btn--sm" @click="pickRange = false">Xong</button>
      </div>
      <div class="au-chips" role="group" aria-label="Lọc trạng thái">
        <button v-for="c in chips" :key="c.key" type="button" class="au-chip" :aria-pressed="status === c.key" @click="status = c.key">{{ c.label }}<b v-if="c.key">{{ c.n }}</b></button>
      </div>
    </div>
    <div class="au-body mo__list">
      <span class="au-muted mo__count">{{ list.length.toLocaleString("vi-VN") }} đơn · {{ rangeLabel }}</span>
      <button v-for="(o, i) in pager.rows" :key="o.id" type="button" class="au-glass mo__card au-in" :style="{ animationDelay: `${Math.min(i, 10) * 30}ms` }" @click="open = o">
        <span v-if="logos.get(String(o.campaign_id))" class="au-ini mo__logo"><img :src="logos.get(String(o.campaign_id))" alt="" loading="lazy" /></span>
        <span v-else class="au-ini" :style="tileColors(campaign(o))">{{ tileText(campaign(o)) }}</span>
        <span class="mo__main">
          <span class="mo__row"><b class="mo__name">{{ campaign(o) }}</b><span class="au-st" :style="{ '--tone': tone(o) }">{{ label(o) }}</span></span>
          <span class="mo__code">{{ code(o) }}</span>
          <span class="mo__row"><b class="au-num mo__value">{{ vnd(o.sale_amount) }}</b><span class="mo__date">{{ shortStamp(o.updated_at || o.created_at) }}</span></span>
          <span v-if="showPublisher && o.publisher_id" class="mo__pub"><UserRound :size="13" />Publisher: <b>{{ names.publisher(o.publisher_id) || "—" }}</b></span>
          <span v-if="showPublisher && o.publisher_id" class="mo__line"><Users :size="13" />TL: <b>{{ line.get(String(o.publisher_id))?.team_lead_name || "—" }}</b><i>·</i>AM: <b>{{ line.get(String(o.publisher_id))?.am_name || "—" }}</b></span>
        </span>
      </button>
      <AuPager :pager="pager" />
      <p v-if="query.data.value && !list.length" class="au-empty">Không có đơn nào{{ q ? ` khớp “${q}”` : "" }} trong khoảng này.</p>
      <p v-else-if="query.isError.value" class="au-empty">Không tải được danh sách đơn.</p>
    </div>
    <MobileOrderDetail :order="open" @close="open = null" />
    <Teleport to="body">
      <div v-if="sheet" class="au-sheet" role="dialog" aria-modal="true" aria-label="Bộ lọc đơn" @click.self="sheet = false">
        <div class="au-sheet__panel">
          <span class="au-sheet__grip" />
          <div class="au-sheet__head"><h2>Lọc đơn hàng</h2><button type="button" class="au-sheet__x" aria-label="Đóng" @click="sheet = false"><X :size="20" /></button></div>
          <label class="au-field"><span>Chiến dịch</span><select v-model="campF"><option value="">Tất cả chiến dịch</option><option v-for="c in campOptions" :key="c.id" :value="c.id">{{ c.name }}</option></select></label>
          <label v-if="showPublisher && pubOptions.length" class="au-field"><span>Thành viên (Publisher)</span><select v-model="pubF"><option value="">Tất cả thành viên</option><option v-for="p in pubOptions" :key="p.id" :value="p.id">{{ p.name }}</option></select></label>
          <label v-if="showPublisher && tlOptions.length" class="au-field"><span>TeamLead</span><select v-model="tlF"><option value="">Tất cả TeamLead</option><option v-for="v in tlOptions" :key="v" :value="v">{{ v }}</option></select></label>
          <label v-if="showPublisher && amOptions.length" class="au-field"><span>AM</span><select v-model="amF"><option value="">Tất cả AM</option><option v-for="v in amOptions" :key="v" :value="v">{{ v }}</option></select></label>
          <label class="au-field"><span>Sắp xếp</span><select v-model="sortBy"><option value="new">Đơn mới nhất</option><option value="updated">Mới cập nhật</option><option value="old">Đơn cũ nhất</option><option value="sale">Giá trị đơn cao nhất</option><option value="commission">Hoa hồng cao nhất</option></select></label>
          <div class="au-dock__two"><button type="button" class="au-btn au-btn--glass" @click="clearMore">Bỏ lọc</button><button type="button" class="au-btn" @click="sheet = false">Xem {{ list.length.toLocaleString("vi-VN") }} đơn</button></div>
        </div>
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.mo__cal[aria-pressed="true"] { background: #fff; color: #07060f; }
.mo__cal .au-count { right: -4px; top: -4px; }
.mo__cal { border-radius: 16px; height: 46px; width: 46px; }
.mo__list { gap: 12px; padding-top: 2px; }
.mo__count { font-size: 12px; }
.mo__card { display: flex; gap: 12px; padding: 14px; border-radius: 20px; color: var(--au-text); font: inherit; text-align: left; cursor: pointer; width: 100%; }
.mo__main { display: grid; flex: 1; min-width: 0; gap: 4px; }
.mo__row { display: flex; align-items: center; gap: 8px; min-width: 0; }
.mo__name { flex: 1; min-width: 0; font-size: 15px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mo__code { font-size: 12px; color: var(--au-muted); overflow-wrap: anywhere; }
.mo__value { font-size: 16px; font-weight: 600; }
.mo__date { margin-left: auto; font-size: 12px; color: var(--au-muted); }
.mo__pub { display: flex; align-items: center; gap: 6px; padding-top: 8px; margin-top: 2px; border-top: 1px dashed rgba(255, 255, 255, .16); font-size: 12px; color: var(--au-soft); }
.mo__pub b, .mo__line b { font-weight: 500; }
.mo__line { display: flex; align-items: center; gap: 6px; flex-wrap: wrap; font-size: 12px; color: var(--au-soft); }
.mo__line i { font-style: normal; color: var(--au-muted); }
.mo__logo { overflow: hidden; background: #fff; padding: 0; }
.mo__logo img { width: 100%; height: 100%; object-fit: cover; }
.mo__days { display: grid; grid-template-columns: 1fr 1fr auto; align-items: end; gap: 8px; padding: 0 16px 10px; }
.mo__days label { display: grid; gap: 4px; min-width: 0; font-size: 12px; color: var(--au-muted); }
.mo__days input { width: 100%; min-width: 0; height: 40px; padding: 0 10px; border-radius: 12px; border: 1px solid var(--au-glass-line) !important; background: var(--au-glass-bg) !important; color: var(--au-text) !important; font: inherit; font-size: 14px !important; color-scheme: dark; -webkit-appearance: none; appearance: none; }
</style>
