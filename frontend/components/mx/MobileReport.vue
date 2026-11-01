<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { addDays, differenceInCalendarDays, format, isSameDay } from "date-fns"
import { MousePointerClick, ShoppingCart, UserPlus, Wallet } from "lucide-vue-next"
import { api } from "~/lib/api/client"
import { formatMinor } from "~/lib/format/money"
import { statusLabel } from "~/lib/affiliate/present"
import { quickRanges, quickWindow, statusTone, toneVar, type QuickRange } from "~/lib/mx"
import { feDocOrder, feShown } from "~/lib/affiliate/feFields"
import { toast } from "~/stores/toast"

// Báo cáo on a phone (approved concept H5, 2026-10-09): Click | Lead | Lead FE Credit as one screen with a switch
// (each a page of its own, only those the person may open), a time range, two numbers against the period before,
// a line per day and a ranking. Same lists and rights as the desktop reports.
const props = defineProps<{ kind: "clicks" | "leads" | "fe" }>()
const { can } = useAccess()
const names = useNetworkNames()
const tabs = computed(() => [
  { kind: "clicks", to: "/report/clicks", label: "Click", show: can("clicks.read") },
  { kind: "leads", to: "/report/leads", label: "Lead", show: can("leads.manage") },
  { kind: "fe", to: "/report/deeplink", label: "Lead FE Credit", show: can("fe_leads.read") },
].filter((t) => t.show))
const path = computed(() => ({ clicks: "/api/v1/clicks", leads: "/api/v1/leads", fe: "/api/v1/deeplink-leads" })[props.kind])
type Row = Record<string, unknown> & { fe?: Record<string, string> }
const q = useQuery({ queryKey: computed(() => [path.value]), queryFn: () => api<{ data: Row[] }>(path.value) })
const rows = computed(() => q.data.value?.data ?? [])
const at = (r: Row) => new Date(String(r.occurred_at || r.created_at || ""))

const range = ref<QuickRange>("today")
const win = computed(() => quickWindow(range.value))
const within = (r: Row, from: Date, to: Date) => { const t = at(r); return t >= from && t < to }
const inRange = computed(() => rows.value.filter((r) => within(r, win.value.from, win.value.to)))
const prevRange = computed(() => rows.value.filter((r) => within(r, win.value.prevFrom, win.value.prevTo)))
const pct = (a: number, b: number) => (b ? ((a - b) / b) * 100 : null)
const money = (list: Row[]) => list.reduce((n, r) => n + (Number(r.publisher_commission) || 0), 0)

const kpis = computed(() => {
  const n = inRange.value.length
  const p = prevRange.value.length
  if (props.kind === "clicks") return [
    { label: "Lượt click", value: n.toLocaleString("vi-VN"), delta: pct(n, p), icon: MousePointerClick, bg: "linear-gradient(140deg,#2F7BFF,#5B3DF5)" },
    { label: "Link có click", value: String(new Set(inRange.value.map((r) => r.link_id).filter(Boolean)).size), delta: null, icon: ShoppingCart, bg: "linear-gradient(140deg,#FF8A00,#FF4D8D)" },
  ]
  if (props.kind === "leads") return [
    { label: "Lead đã duyệt", value: n.toLocaleString("vi-VN"), delta: pct(n, p), icon: UserPlus, bg: "linear-gradient(140deg,#2F7BFF,#5B3DF5)" },
    { label: "Hoa hồng", value: formatMinor(money(inRange.value)), delta: pct(money(inRange.value), money(prevRange.value)), icon: Wallet, bg: "linear-gradient(140deg,#FF8A00,#FF4D8D)" },
  ]
  const ok = inRange.value.filter((r) => /approved|disburs|success|giải ngân/i.test(String(r.status_key || r.fe?.status || ""))).length
  return [
    { label: "Lead FE Credit", value: n.toLocaleString("vi-VN"), delta: pct(n, p), icon: UserPlus, bg: "linear-gradient(140deg,#2F7BFF,#5B3DF5)" },
    { label: "Đã duyệt / giải ngân", value: ok.toLocaleString("vi-VN"), delta: null, icon: Wallet, bg: "linear-gradient(140deg,#FF8A00,#FF4D8D)" },
  ]
})

// One point per hour (Hôm nay, Hôm qua), or per day (7 ngày, Tháng này).
const series = computed(() => {
  if (win.value.hourly) {
    const out = Array(24).fill(0) as number[]
    for (const r of inRange.value) out[at(r).getHours()]!++
    return { values: out, labels: ["0h", "6h", "12h", "18h", "23h"] }
  }
  const n = differenceInCalendarDays(win.value.to, win.value.from)
  const ds = Array.from({ length: n }, (_, i) => addDays(win.value.from, i))
  const values = ds.map((d) => inRange.value.filter((r) => isSameDay(at(r), d)).length)
  const step = Math.max(1, Math.floor(ds.length / 6))
  return { values, labels: ds.filter((_, i) => i % step === 0 || i === ds.length - 1).map((d) => format(d, "dd/MM")) }
})
const pathD = computed(() => {
  const v = series.value.values
  const max = Math.max(1, ...v)
  const W = 326
  const H = 120
  const pts = v.map((y, i) => [v.length === 1 ? W / 2 : (i / (v.length - 1)) * W, H - 8 - (y / max) * (H - 24)] as const)
  const line = pts.map((p, i) => `${i ? "L" : "M"}${p[0].toFixed(1)} ${p[1].toFixed(1)}`).join(" ")
  return { line, area: `${line} L${W} ${H} L0 ${H} Z`, last: pts[pts.length - 1] }
})

const ranking = computed(() => {
  const m = new Map<string, { label: string; sub: string; n: number }>()
  for (const r of inRange.value) {
    let k: string, label: string, sub = ""
    if (props.kind === "clicks") {
      k = String(r.campaign_id || "")
      label = names.campaign(r.campaign_id)
    } else if (props.kind === "fe") {
      k = String(r.status_key || r.fe?.status || "—")
      label = r.fe?.status_label && r.fe.status_label !== "--" ? r.fe.status_label : k
    } else {
      k = String(r.campaign_id || "")
      label = names.campaign(r.campaign_id)
    }
    const cur = m.get(k) ?? { label, sub, n: 0 }
    cur.n++
    m.set(k, cur)
  }
  const list = [...m.values()].sort((a, b) => b.n - a.n).slice(0, 6)
  const top = Math.max(1, ...list.map((x) => x.n))
  return list.map((x) => ({ ...x, w: (x.n / top) * 100 }))
})
// Every row of the range can be read (owner, 2026-10-11: "không bấm vào xem Lead FE Credit được"): 15 at first,
// "Xem thêm" for more, and a tap opens the row's detail sheet.
const shownN = ref(15)
watch([range, () => props.kind], () => { shownN.value = 15 })
const sorted = computed(() => [...inRange.value].sort((a, b) => at(b).getTime() - at(a).getTime()))
const recent = computed(() => sorted.value.slice(0, shownN.value))
const openRow = ref<Row | null>(null)
const detail = computed<[string, string, string?][]>(() => {
  const r = openRow.value
  if (!r) return []
  const when = Number.isNaN(at(r).getTime()) ? "" : format(at(r), "HH:mm dd/MM/yyyy")
  if (props.kind === "fe") {
    const f = r.fe ?? {}
    const keys = [...feDocOrder, ...Object.keys(f).filter((k) => !feDocOrder.includes(k)).sort()]
    return [["Publisher", String(r.publisher_name || f.agent_code || "—")] as [string, string], ...keys.filter((k) => f[k] !== undefined && f[k] !== "").map((k) => [k, feShown(k, String(f[k])), k] as [string, string, string])]
  }
  if (props.kind === "clicks") return [["Thời gian", when], ["Mã click", String(r.click_id || "")], ["Chiến dịch", names.campaign(r.campaign_id)], ["Publisher", String(r.publisher_name || "—")], ["Loại thiết bị", String(r.device || "—")], ["IP", String(r.ip || "—")], ["Hình thức", String(r.via || "—")]]
  return [["Thời gian", when], ["Chiến dịch", names.campaign(r.campaign_id)], ["Mã đơn", String(r.partner_order_id || r.external_order_id || r.id || "")], ["Publisher", names.publisher(r.publisher_id) || "—"], ["Trạng thái", statusLabel(String(r.status || ""))], ["Hoa hồng", formatMinor(Number(r.publisher_commission) || 0)]]
})
async function copyText(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast({ tone: "success", title: "Đã sao chép" })
  } catch {
    toast({ tone: "error", title: "Không sao chép được" })
  }
}
const rTitle = (r: Row) => props.kind === "fe" ? (r.fe?.full_name || r.fe?.phone_number || String(r.fe?.lead_gen_id || "Lead")) : names.campaign(r.campaign_id)
const rSub = (r: Row) => props.kind === "clicks" ? [r.publisher_name, r.via, r.device, r.ip].filter(Boolean).join(" · ") : props.kind === "fe" ? [r.publisher_name || r.fe?.agent_code, r.fe?.status_label && r.fe.status_label !== "--" ? r.fe.status_label : r.status_key].filter(Boolean).join(" · ") : `#${r.partner_order_id || r.external_order_id || r.id}`
</script>

<template>
  <div class="mx-page">
    <MxHero title="Báo cáo" fallback="/menu">
      <nav v-if="tabs.length > 1" class="mx-seg" aria-label="Loại báo cáo">
        <NuxtLink v-for="t in tabs" :key="t.kind" :to="t.to" :aria-current="t.kind === kind ? 'page' : undefined" replace>{{ t.label }}</NuxtLink>
      </nav>
    </MxHero>
    <div class="mx-tiles mx-tiles--2 mx-overlap">
      <div v-for="k in kpis" :key="k.label" class="mrp-kpi" :style="{ background: k.bg }">
        <component :is="k.icon" :size="22" />
        <small>{{ k.label }}</small>
        <b>{{ k.value }}</b>
        <em v-if="k.delta != null">{{ k.delta >= 0 ? "↑" : "↓" }} {{ Math.abs(k.delta).toLocaleString("vi-VN", { maximumFractionDigits: 1 }) }}% so với kỳ trước</em>
      </div>
    </div>
    <div class="mx-body">
      <div class="mx-chips">
        <button v-for="r in quickRanges" :key="r.key" type="button" class="mx-chip" :aria-pressed="range === r.key" @click="range = r.key">{{ r.label }}</button>
      </div>
      <section class="mx-card">
        <div class="mx-sect"><h2>{{ kind === "clicks" ? "Click" : "Lead" }} theo {{ win.hourly ? "giờ" : "ngày" }}</h2></div>
        <svg width="100%" height="130" viewBox="0 0 326 130" fill="none" preserveAspectRatio="none" aria-hidden="true" class="mrp-chart">
          <defs>
            <linearGradient id="mrp-l" x1="0" y1="0" x2="1" y2="0"><stop offset="0" stop-color="#6A4BFF" /><stop offset=".55" stop-color="#A24BFF" /><stop offset="1" stop-color="#FF6FA8" /></linearGradient>
            <linearGradient id="mrp-f" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#A24BFF" stop-opacity=".25" /><stop offset="1" stop-color="#A24BFF" stop-opacity="0" /></linearGradient>
          </defs>
          <path :d="pathD.area" fill="url(#mrp-f)" />
          <path :d="pathD.line" stroke="url(#mrp-l)" stroke-width="3.5" stroke-linecap="round" stroke-linejoin="round" vector-effect="non-scaling-stroke" />
        </svg>
        <div class="mrp-axis"><span v-for="l in series.labels" :key="l">{{ l }}</span></div>
      </section>
      <section v-if="ranking.length" class="mx-card">
        <div class="mx-sect"><h2>{{ kind === "clicks" ? "Theo chiến dịch" : kind === "fe" ? "Theo trạng thái" : "Theo chiến dịch" }}</h2></div>
        <div v-for="(x, i) in ranking" :key="i" class="mrp-rank">
          <span class="mrp-rank__n" :style="toneVar((['violet', 'blue', 'orange', 'green', 'pink', 'teal'] as const)[i % 6]!)">{{ i + 1 }}</span>
          <span class="mrp-rank__main">
            <span class="mrp-rank__top"><b>{{ x.label }}</b><b>{{ x.n }}</b></span>
            <span class="mrp-rank__bar"><i :style="{ width: `${x.w}%` }" /></span>
            <small v-if="x.sub">{{ x.sub }}</small>
          </span>
        </div>
      </section>
      <section class="mx-card">
        <div class="mx-sect"><h2>Gần đây</h2></div>
        <button v-for="r in recent" :key="String(r.id || r.click_id)" type="button" class="mx-row" @click="openRow = r">
          <span class="mx-row__main"><b>{{ rTitle(r) }}</b><small>{{ format(at(r), "HH:mm dd/MM") }}{{ rSub(r) ? ` · ${rSub(r)}` : "" }}</small></span>
          <span v-if="kind === 'leads'" class="mx-row__end"><span class="mx-money mx-money--plus">{{ formatMinor(Number(r.publisher_commission) || 0) }}</span></span>
          <span v-else-if="kind === 'fe' && r.status" class="mx-pill" :style="toneVar(statusTone(String(r.status)))">{{ statusLabel(String(r.status)) }}</span>
        </button>
        <p v-if="q.data.value && !recent.length" class="mrp-none">Chưa có dữ liệu trong khoảng này.</p>
        <button v-if="sorted.length > recent.length" type="button" class="mx-btn mx-btn--ghost mrp-more" @click="shownN += 30">Xem thêm {{ Math.min(30, sorted.length - recent.length) }} / còn {{ sorted.length - recent.length }}</button>
      </section>
      <Teleport to="body">
        <div v-if="openRow" class="mx-sheet" role="dialog" aria-modal="true" @click.self="openRow = null">
          <div class="mx-sheet__panel">
            <span class="mx-sheet__grip" />
            <div class="mx-sheet__head"><b>{{ rTitle(openRow) }}</b></div>
            <dl class="mrp-dl">
              <template v-for="[k, v, raw] in detail" :key="k">
                <dt>{{ k }}</dt>
                <dd v-if="raw === 'deeplink'"><button type="button" class="mrp-copy" @click="copyText(v)">Sao chép deeplink</button></dd>
                <dd v-else>{{ v }}</dd>
              </template>
            </dl>
            <button type="button" class="mx-btn mx-btn--ghost mrp-close" @click="openRow = null">Đóng</button>
          </div>
        </div>
      </Teleport>
    </div>
  </div>
</template>

<style scoped>
.mrp-kpi { position: relative; overflow: hidden; display: flex; flex-direction: column; gap: 4px; padding: 16px; border-radius: 22px; color: #fff; box-shadow: 0 12px 26px rgba(91, 61, 245, .25); min-width: 0; }
.mrp-kpi::after { content: ""; position: absolute; right: -24px; top: -24px; width: 90px; height: 90px; border-radius: 50%; background: rgba(255, 255, 255, .16); }
.mrp-kpi small { font-size: 12.5px; opacity: .92; }
.mrp-kpi b { font-size: 24px; font-weight: 900; line-height: 1.15; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mrp-kpi em { font-style: normal; font-size: 11.5px; font-weight: 700; }
.mrp-chart { display: block; margin-top: 10px; }
.mrp-axis { display: flex; justify-content: space-between; font-size: 11px; color: var(--mx-muted); margin-top: 4px; }
.mrp-rank { display: flex; gap: 12px; align-items: center; padding: 10px 0; border-top: 1px solid var(--mx-line); }
.mx-sect + .mrp-rank { border-top: 0; }
.mrp-rank__n { flex-shrink: 0; width: 36px; height: 36px; border-radius: 12px; display: grid; place-items: center; font-weight: 900; }
.mrp-rank__main { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 6px; }
.mrp-rank__top { display: flex; justify-content: space-between; gap: 8px; font-size: 14px; color: var(--mx-text); }
.mrp-rank__top b:first-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mrp-rank__bar { height: 7px; border-radius: 999px; background: color-mix(in srgb, var(--mx-violet) 10%, transparent); }
.mrp-rank__bar i { display: block; height: 7px; border-radius: 999px; background: var(--mx-grad); }
.mrp-rank small { font-size: 11.5px; color: var(--mx-muted); }
.mrp-more { width: 100%; margin-top: 8px; }
.mrp-dl { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 9px 14px; margin: 4px 0 0; font-size: 13.5px; }
.mrp-dl dt { color: var(--mx-muted); }
.mrp-dl dd { margin: 0; text-align: right; font-weight: 700; color: var(--mx-text); overflow-wrap: anywhere; white-space: pre-wrap; }
.mrp-copy { border: 0; background: none; padding: 0; color: var(--mx-violet); font: inherit; font-weight: 800; cursor: pointer; }
.mrp-close { width: 100%; margin-top: 14px; }
.mrp-none { margin: 6px 0; font-size: 13.5px; color: var(--mx-muted); }
</style>
