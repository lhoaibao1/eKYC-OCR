<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ChevronDown, ChevronLeft, ChevronRight, Download, Filter, LogOut, Maximize2, MoreHorizontal, RefreshCw, RotateCcw, Search, Trash2, LayoutDashboard, FolderKanban, UserPlus, Table2, ArrowDownToLine, FileCheck2, Hourglass, ReceiptText, History as HistoryIcon, Banknote, ListTree, CalendarClock, Settings as SettingsIcon, UserCheck, Percent, ScrollText, FileUp } from "lucide-vue-next"
import { statusColorHex } from "~/composables/useOrderStatuses"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import BiTaxes from "~/components/bi/BiTaxes.vue"
import BiUnassigned from "~/components/bi/BiUnassigned.vue"
import BiSlicer from "~/components/bi/BiSlicer.vue"
import BiAging from "~/components/bi/BiAging.vue"
import BiSettings from "~/components/bi/BiSettings.vue"
import BiCaseDetail from "~/components/bi/BiCaseDetail.vue"
import BiNotifications from "~/components/bi/BiNotifications.vue"
import BiConversions from "~/components/bi/BiConversions.vue"
import BiSearch from "~/components/bi/BiSearch.vue"
import BiLogs from "~/components/bi/BiLogs.vue"
import BiReportImport from "~/components/bi/BiReportImport.vue"
import BiLoadBar from "~/components/bi/BiLoadBar.vue"
import BiSplash from "~/components/bi/BiSplash.vue"
import { deviceBiometric, devicePasskey, passkeySupported } from "~/lib/passkey"
import BiSkeleton from "~/components/bi/BiSkeleton.vue"
import BiPayoutPlans from "~/components/bi/BiPayoutPlans.vue"
import BiOrders from "~/components/bi/BiOrders.vue"
import BiMemberStatements from "~/components/bi/BiMemberStatements.vue"
import BiCommissionTable from "~/components/bi/BiCommissionTable.vue"
import BiReceipts from "~/components/bi/BiReceipts.vue"
import BiStatements from "~/components/bi/BiStatements.vue"
import BiColumns from "~/components/bi/BiColumns.vue"
import { useMyColumns } from "~/composables/useMyColumns"
import { exportReconciliation } from "~/lib/reconciliation"
import { day, full, monthLabel, short, type BiRow } from "~/lib/bi"

// doisoat.3rdvn.io.vn (owner, 2026-10-30: "link đối soát phải làm giao diện i chang powerBI … link đó t sẽ làm thanh
// toán bao nhiêu và còn bao nhiêu"; desktop only). A report in the Power BI manner — pages on the left, a filters
// pane on the right, white visuals on a grey canvas that cross-filter on click — over the approved / disbursed cases
// of every project (backend/server/reconcile.go), plus two pages for the admin to record what partners paid and to
// undo an entry (reconcile_pay.go). The HUB's own /doi-soat stays view-only.
definePageMeta({ layout: "bi", middleware: ["tenant"] })
type State = "paid" | "partial" | "unpaid" | "none"
type Row = BiRow
type Data = { role: "admin" | "am" | "tl" | "member"; rows: Row[] }
type Payment = { id: string; conversion_id: string; order: string; campaign_code: string; partner: string; amount: number; paid_on: string; note: string; created_at: string; by: string }

const client = useQueryClient()
const route = useRoute()
const router = useRouter()
const session = useSessionStore()
const { signOut } = useSignOut({redirectTo:'/auth/reconcile?thoat=1'}) // no automatic Face ID right after signing out
// The app's own name and mark (3rdhubvietnam.tech), not the HUB's appearance setting (owner, 2026-10-31).
const brand = computed(() => "3RDHub Vietnam")
const uat = ref(false)
onMounted(() => { uat.value = /(?:^|;\s*)hub_env=uat(?:;|$)/.test(document.cookie) || location.host.startsWith("uat-") })

const {owner,canRead,period,from,to,months,parameters,query,data}=useReconciliation()
// Power BI opening screen until the first report data is in (owner, 2026-11-01), shown long enough to be seen.
const splash = ref(true)
const splashFrom = Date.now()
watchEffect(() => {
  if (splash.value && (data.value || query.isError.value)) setTimeout(() => { splash.value = false }, Math.max(0, 900 - (Date.now() - splashFrom)))
})
onMounted(() => { setTimeout(() => { splash.value = false }, 8000) })
const admin=computed(()=>data.value?.role==='admin')
// The accounting pages are their own release switch (Phát hành → hạng mục "doi_soat_ketoan").
const { feature } = useFeatures()
const canManage=computed(()=>data.value?.can_manage===true&&feature("doi_soat_ketoan"))
const {can}=useAccess()
const canSettings=computed(()=>can("settings.manage"))
const all=computed(()=>data.value?.rows??[])
const monthOptions=computed(()=>months.value.map(value=>({value,label:monthLabel(value)})))
const catalog=computed(()=>data.value?.projects||[])
const payments=useQuery({queryKey:computed(()=>['/api/v1/tenant/reconcile/payments',owner.value]),queryFn:()=>api<{data:Payment[]}>('/api/v1/tenant/reconcile/payments'),enabled:canManage})

// ---- pages ----
const PAGES = computed(() => [
  { key: "tong-quan", icon: LayoutDashboard, label: "Tổng quan" },
  { key: "du-an", icon: FolderKanban, label: "Theo dự án" },
  ...(data.value?.can_assign?[{key:"chua-gan",icon:UserPlus,label:"Gán Publisher"}]:[]),
  { key: "chi-tiet", icon: Table2, label: "Chi tiết case" },
  { key: "conversion", icon: ListTree, label: "Conversion" },
  // Nhập báo cáo (owner, 2026-11-20): the partner's raw report file, read like the API sync — admins only.
  ...(admin.value ? [{ key: "nhap-bao-cao", icon: FileUp, label: "Nhập báo cáo" }] : []),
  // Tìm kiếm (owner, 2026-11-14): đúng mã mới hiện, bấm xem chi tiết và sửa case ở đây.
  { key: "tim-kiem", icon: Search, label: "Tìm kiếm" },
  ...(canManage.value ? [
    { key: "tien-ve", icon: ArrowDownToLine, label: "Tiền về", group: "Thu từ đối tác" },
    { key: "bien-ban", icon: FileCheck2, label: "Biên bản đối soát" },
    { key: "cong-no", icon: Hourglass, label: "Công nợ" },
    {key:"thue",icon:ReceiptText,label:"Thuế & hóa đơn"},
    { key: "lich-su", icon: HistoryIcon, label: "Lịch sử phân bổ" },

  ] : []),
  ...(canManage.value?[{key:"doi-soat-tv",icon:UserCheck,label:"Đối soát nhân sự",group:"Chi cho thành viên"},{key:"bang-hoa-hong",icon:Percent,label:"Bảng hoa hồng"}]:[]),
  ...(feature("doi_soat_ketoan")&&(canManage.value||data.value?.can_make_orders||data.value?.can_approve_orders)?[{key:"lenh-chi",icon:Banknote,label:"Lệnh chi",...(canManage.value?{}:{group:"Chi cho thành viên"})}]:[]),
  ...(canManage.value?[{key:"lich-chi",icon:CalendarClock,label:"Lịch chi hoa hồng",...(feature("doi_soat_ketoan")&&(canManage.value||data.value?.can_make_orders||data.value?.can_approve_orders)?{}:{group:"Chi cho thành viên"})}]:[]),
  // Cài đặt of the app itself (owner, 2026-10-31: "k muốn liên quan gì đến cái HUB … cho thêm cài đặt này kia").
  // Nhật ký (owner, 2026-11-18): clicks as they arrived, postbacks sent to Partners and received — admins only.
  ...(admin.value ? [{ key: "nhat-ky", icon: ScrollText, label: "Nhật ký", group: "Hệ thống" }] : []),
  { key: "cai-dat", icon: SettingsIcon, label: "Cài đặt", ...(admin.value ? {} : { group: "Hệ thống" }) },
])
const page = computed(() => (PAGES.value.some((p) => p.key === route.query.trang) ? String(route.query.trang) : "tong-quan"))
const go = (k: string) => router.replace({ query: { ...route.query, trang: k } })
// After signing in with the password on a device that has Face ID / Touch ID / a fingerprint, offer it once (owner,
// 2026-11-01: like a banking app); "Để sau" is remembered on this device.
const pkAsk = ref(false), pkBio = ref(deviceBiometric())
onMounted(async () => {
  pkBio.value = deviceBiometric()
  let later = false
  try { later = !!localStorage.getItem("ds-passkey-later") } catch {}
  pkAsk.value = !later && !devicePasskey() && (await passkeySupported())
})
function pkLater() { pkAsk.value = false; try { localStorage.setItem("ds-passkey-later", "1") } catch {} }
function pkNow() { pkAsk.value = false; router.replace({ query: { ...route.query, trang: "cai-dat", muc: "bao-mat" } }) }
// Old addresses of the settings pages (before 2026-11-01) open the matching Cài đặt tab.
const OLD_SETTINGS: Record<string, string> = { "tai-khoan": "bao-mat", "giao-dien": "giao-dien", "phien-ban": "phien-ban" }
watchEffect(() => { const m = OLD_SETTINGS[String(route.query.trang)]; if (m) router.replace({ query: { ...route.query, trang: "cai-dat", muc: m } }) })
const navOpen = ref(true)
const paneOpen = ref(true)
const isReportPage=computed(()=>["tong-quan","du-an","chi-tiet"].includes(page.value))
const showPane=computed(()=>paneOpen.value&&isReportPage.value)

// ---- filters (multi-select, like the filters pane) ----
type Dim = "lead_status" | "project" | "partner" | "campaign" | "am" | "tl" | "sale" | "month" | "state"
const STATE_LABEL=computed<Record<State,string>>(()=>admin.value?{paid:'Đã trả đủ',partial:'Trả một phần',unpaid:'Chưa trả',none:'Chưa ghi nhận'}:{paid:'Đã thanh toán',partial:'Thanh toán một phần',unpaid:'Chưa thanh toán',none:'Chưa có hoa hồng'})
const stateOf=(r:Row):State=>admin.value?r.partner_state:(r.commission_state||(r.mine_total<=0?'none':r.mine_paid>=r.mine_total?'paid':r.mine_paid>0?'partial':'unpaid'))
const DIMS = computed(() => [
  { key:"lead_status" as Dim,label:"Trạng thái lead",get:(r:Row)=>r.status_label||"Đã duyệt" },
  { key:"project" as Dim,label:"Dự án",get:(r:Row)=>r.project_id },
  { key: "partner" as Dim, label: "Đối tác", get: (r: Row) => r.partner || "(Trống)" },
  { key: "campaign" as Dim, label: "Chiến dịch", get: (r: Row) => r.campaign_code },
  { key: "month" as Dim, label: "Tháng duyệt", get: (r: Row) => monthLabel(r.month) },
  { key: "state" as Dim, label: admin.value?"Tình trạng thanh toán đối tác":"Thanh toán hoa hồng", get: (r: Row) => STATE_LABEL.value[stateOf(r)] },
  ...(admin.value || data.value?.role === "am" ? [{ key: "am" as Dim, label: "AM", get: (r: Row) => r.am_name || "(Trống)" }, { key: "tl" as Dim, label: "TeamLead", get: (r: Row) => r.tl_name || "(Trống)" }] : []),
  ...(data.value?.role !== "member" ? [{ key: "sale" as Dim, label: "Sale", get: (r: Row) => r.sale_name || "(Trống)" }] : []),
])
const getter = (d: Dim) => DIMS.value.find((x) => x.key === d)?.get ?? (() => "")
const sel = reactive<Record<Dim, Set<string>>>({ lead_status:new Set(), project: new Set(), partner: new Set(), campaign: new Set(), am: new Set(), tl: new Set(), sale: new Set(), month: new Set(), state: new Set() })
const anyFilter = computed(() => Object.values(sel).some((s) => s.size > 0))
function resetFilters() { for (const s of Object.values(sel)) s.clear() }
watch(owner,()=>{resetFilters();tableSearch.value='';historySearch.value=''})
const match = (r: Row, skip?: Dim) => DIMS.value.every((d) => d.key === skip || !sel[d.key].size || sel[d.key].has(d.get(r)))
const rows = computed(() => all.value.filter((r) => match(r)))
// Clicking a visual filters by that one value; clicking it again clears it.
function pick(d: Dim, v: string) {
  const s = sel[d]
  if (s.size === 1 && s.has(v)) s.clear()
  else { s.clear(); s.add(v) }
}
const on = (d: Dim, v: string) => !sel[d].size || sel[d].has(v)
const values = (d: Dim) => {
  const g = getter(d)
  const counts = new Map<string, number>()
  for (const r of all.value.filter((x) => match(x, d))) counts.set(g(r), (counts.get(g(r)) ?? 0) + 1)
  // Months in time order (Th8/2026 before Th10/2026), the rest alphabetically.
  const order = (v: string) => { const m = /^Th(\d+)\/(\d+)$/.exec(v); return m ? Number(m[2]) * 100 + Number(m[1]) : 0 }
  const universe = d === "project" ? catalog.value.map(p=>p.id) : d==="campaign" ? (data.value?.campaigns||[]).map(c=>c.code) : [...new Set(all.value.map(g))]
  return universe.map(value=>[value,counts.get(value)||0] as [string,number]).sort((a, b) => order(a[0]) - order(b[0]) || a[0].localeCompare(b[0], "vi"))
}
function toggleValue(d: Dim, v: string) { sel[d].has(v) ? sel[d].delete(v) : sel[d].add(v) }
const summary = (d: Dim) => (sel[d].size ? `là ${[...sel[d]].slice(0, 2).join(", ")}${sel[d].size > 2 ? ` +${sel[d].size - 2}` : ""}` : "là (Tất cả)")

// ---- numbers ----
const owed = (r: Row) => r.partner_owed ?? 0
const got = (r: Row) => r.partner_got ?? 0
const left = (r: Row) => r.partner_left ?? 0
const sum = (l: Row[], f: (r: Row) => number) => l.reduce((n, r) => n + f(r), 0)
const cards = computed(() => {
  const l = rows.value
  if (admin.value) {
    return [
      { label: "Số case", value: full(l.length) },
      { label: "Doanh số giải ngân", value: short(sum(l, (r) => r.sale_amount)) },
      { label: "Đối tác phải trả", value: short(sum(l, owed)) },
      { label: "Đối tác đã trả", value: short(sum(l, got)) },
      { label: "Còn lại", value: short(sum(l, left)), warn: true },
    ]
  }
  return [
    { label: "Số case", value: full(l.length) },
    { label: "Tiền của bạn", value: short(sum(l, (r) => r.mine_total)) },
    { label: "Đã nhận", value: short(sum(l, (r) => r.mine_paid)) },
    { label: "Sẵn sàng nhận", value: short(sum(l, (r) => r.mine_ready)) },
    { label: "Chưa đến hạn", value: short(sum(l, (r) => r.mine_later)), warn: true },
  ]
})
const ratio = computed(() => {
  const l = rows.value
  const a = admin.value ? sum(l, owed) : sum(l, (r) => r.mine_total)
  const b = admin.value ? sum(l, got) : sum(l, (r) => r.mine_paid)
  return a ? b / a : 0
})
// Gauge arc (half circle, radius 70, centre 90,90).
const gaugePath = computed(() => {
  const t = Math.min(1, Math.max(0, ratio.value))
  const ang = Math.PI * (1 - t)
  return `M 20 90 A 70 70 0 0 1 ${(90 + 70 * Math.cos(ang)).toFixed(2)} ${(90 - 70 * Math.sin(ang)).toFixed(2)}`
})

// Clustered bars by partner: owed vs paid (admin) / earned vs received (others).
const SERIES = computed(() => (admin.value ? [{ label: "Phải trả", color: "#12239E" }, { label: "Đã trả", color: "#118DFF" }] : [{ label: "Tiền của bạn", color: "#12239E" }, { label: "Đã nhận", color: "#118DFF" }]))
const pair = (r: Row): [number, number] => (admin.value ? [owed(r), got(r)] : [r.mine_total, r.mine_paid])
function groupBy(list: Row[], key: (r: Row) => string) {
  const m = new Map<string, { key: string; a: number; b: number; n: number; sale: number }>()
  for (const r of list) {
    const k = key(r)
    const g = m.get(k) ?? { key: k, a: 0, b: 0, n: 0, sale: 0 }
    const [a, b] = pair(r)
    g.a += a; g.b += b; g.n++; g.sale += r.sale_amount
    m.set(k, g)
  }
  return [...m.values()]
}
const partnerRows = computed(() => all.value.filter((r) => match(r, "partner")))
const byPartner = computed(() => groupBy(partnerRows.value, getter("partner")).sort((x, y) => y.a - x.a).slice(0, 10))
const maxPartner = computed(() => Math.max(1, ...byPartner.value.map((g) => Math.max(g.a, g.b))))
const monthRows = computed(() => all.value.filter((r) => match(r, "month")))
const byMonth = computed(() => groupBy(monthRows.value, (r) => r.month).sort((x, y) => x.key.localeCompare(y.key)))
const maxMonth = computed(() => Math.max(1, ...byMonth.value.map((g) => g.a)))
const ticks = computed(() => [0, 0.25, 0.5, 0.75, 1].map((t) => ({ t, label: short(maxMonth.value * t) })))
const stateRows = computed(() => all.value.filter((r) => match(r, "state")))
const DONUT_COLORS: Record<State, string> = { paid: "#118DFF", partial: "#12239E", unpaid: "#E66C37", none: "#A19F9D" }
const donut = computed(() => {
  const l = stateRows.value
  const parts = ((admin.value?["paid", "partial", "unpaid"]:["paid", "partial", "unpaid","none"]) as State[]).map((s) => ({ s, label: STATE_LABEL.value[s], n: l.filter((r) => stateOf(r) === s).length, color: DONUT_COLORS[s] }))
  const tot = parts.reduce((n, p) => n + p.n, 0) || 1
  const R = 60, C = 2 * Math.PI * R
  let off = 0
  return parts.map((p) => {
    const len = (p.n / tot) * C
    const seg = { ...p, pct: Math.round((p.n / tot) * 100), dash: `${len.toFixed(2)} ${C.toFixed(2)}`, offset: (-off).toFixed(2) }
    off += len
    return seg
  })
})
const saleRows = computed(() => all.value.filter((r) => match(r, "sale")))
const matrix = computed(() => {
  const g = getter(admin.value || data.value?.role !== "member" ? "sale" : "campaign")
  const m = new Map<string, { key: string; n: number; sale: number; a: number; b: number }>()
  for (const r of saleRows.value) {
    const k = g(r)
    const x = m.get(k) ?? { key: k, n: 0, sale: 0, a: 0, b: 0 }
    const [a, b] = pair(r)
    x.n++; x.sale += r.sale_amount; x.a += a; x.b += b
    m.set(k, x)
  }
  return [...m.values()].sort((x, y) => y.sale - x.sale)
})
// Theo dự án / chiến dịch (owner, 2026-10-31: "Tổng quan phải có từng chiến dịch/dự án"): one row per project,
// its campaigns under it; a row filters the whole report like any other visual.
const projRows = computed(() => all.value.filter((r) => match(r, "project") && match(r, "campaign")))
const byProject = computed(() => {
  const m = new Map<string, { key: string; name: string; n: number; sale: number; a: number; b: number; camps: Map<string, { key: string; name: string; n: number; sale: number; a: number; b: number }> }>()
  for (const r of projRows.value) {
    const pk = r.project_id || r.project_name || "—"
    const p = m.get(pk) ?? { key: pk, name: r.project_name || "—", n: 0, sale: 0, a: 0, b: 0, camps: new Map() }
    const c = p.camps.get(r.campaign_code) ?? { key: r.campaign_code, name: r.campaign_name || r.campaign_code, n: 0, sale: 0, a: 0, b: 0 }
    const [x, y] = pair(r)
    for (const g of [p, c]) { g.n++; g.sale += r.sale_amount; g.a += x; g.b += y }
    p.camps.set(r.campaign_code, c); m.set(pk, p)
  }
  return [...m.values()].sort((x, y) => y.sale - x.sale).map((p) => ({ ...p, camps: [...p.camps.values()].sort((x, y) => y.sale - x.sale) }))
})
const openProj = ref(new Set<string>())
function toggleProj(k: string) { const n = new Set(openProj.value); if (n.has(k)) n.delete(k); else n.add(k); openProj.value = n }
const pctPaid = (g: { a: number; b: number }) => (g.a > 0 ? `${Math.round((g.b / g.a) * 100)}%` : "—")
const matrixTotal = computed(() => matrix.value.reduce((t, x) => ({ n: t.n + x.n, sale: t.sale + x.sale, a: t.a + x.a, b: t.b + x.b }), { n: 0, sale: 0, a: 0, b: 0 }))
// Columns each person picks for themselves, per table (owner, 2026-11-07: "làm tất cả các modules"). Sort, search,
// the case details pane and Excel export keep every column.
const projTreeCols = useMyColumns("ds.overview.projects", () => [
  { key: "name", label: "Dự án / Chiến dịch", required: true },
  { key: "n", label: "Số case", cls: "n" },
  { key: "sale", label: "Giải ngân", cls: "n" },
  { key: "a", label: SERIES.value[0]!.label, cls: "n" },
  { key: "b", label: SERIES.value[1]!.label, cls: "n" },
  { key: "left", label: "Còn lại", cls: "n" },
  { key: "pct", label: "Tỷ lệ", cls: "n" },
])
const matrixCols = useMyColumns("ds.overview.matrix", () => [
  { key: "key", label: data.value?.role !== "member" ? "Sale" : "Chiến dịch", required: true },
  { key: "n", label: "Số case", cls: "n" },
  { key: "sale", label: "Giải ngân", cls: "n" },
  { key: "a", label: SERIES.value[0]!.label, cls: "n" },
  { key: "b", label: SERIES.value[1]!.label, cls: "n" },
])
const projectsCols = useMyColumns("ds.projects", [
  { key: "name", label: "Dự án", required: true },
  { key: "partner", label: "Đối tác" },
  { key: "count", label: "Lead đã duyệt", cls: "n" },
  { key: "total", label: "Hoa hồng", cls: "n" },
  { key: "paid", label: "Đã thanh toán hoa hồng", cls: "n" },
  { key: "unpaid", label: "Chưa thanh toán hoa hồng", cls: "n" },
])
const historyCols = useMyColumns("ds.payments", [
  { key: "paid_on", label: "Ngày" },
  { key: "order", label: "Mã đơn", required: true },
  { key: "partner", label: "Đối tác" },
  { key: "campaign", label: "Chiến dịch" },
  { key: "amount", label: "Số tiền", cls: "n" },
  { key: "note", label: "Ghi chú" },
  { key: "by", label: "Người nhập" },
  { key: "created_at", label: "Lúc nhập" },
])

// ---- Chi tiết case: a table visual with sorting and a total row ----
type Col = { key: string; label: string; num?: boolean; get: (r: Row) => string | number; show?: boolean }
const cols = computed<Col[]>(() => ([
  { key: "order", label: "Mã đơn", get: (r: Row) => r.order || r.id.slice(0, 8) },
  { key: "partner", label: "Đối tác", get: (r: Row) => r.partner },
  { key: "project", label: "Dự án", get:(r:Row)=>r.project_name },
  { key: "campaign", label: "Chiến dịch", get: (r: Row) => r.campaign_code },
  { key: "sale", label: "Sale", get: (r: Row) => r.sale_name, show: data.value?.role !== "member" },
  { key: "tl", label: "TeamLead", get: (r: Row) => r.tl_name || "", show: admin.value || data.value?.role === "am" },
  { key: "am", label: "AM", get: (r: Row) => r.am_name || "", show: admin.value },
  { key: "approved", label: "Ngày duyệt", get: (r: Row) => r.approved_at },
  { key: "disbursed", label: "Ngày giải ngân", get: (r: Row) => r.disbursed_at || "" },
  { key: "sale_amount", label: "Giải ngân", num: true, get: (r: Row) => r.sale_amount },
  { key: "owed", label: "Phải trả", num: true, get: owed, show: admin.value },
  { key: "got", label: "Đã trả", num: true, get: got, show: admin.value },
  { key: "left", label: "Còn lại", num: true, get: left, show: admin.value },
  { key: "lead_status", label:"Trạng thái lead",get:(r:Row)=>r.status_label||"Đã duyệt" },
  { key: "state", label: "Tình trạng thanh toán", get: (r: Row) => STATE_LABEL.value[stateOf(r)] },
  { key: "mine", label: admin.value ? "Hoa hồng phải chi" : "Tiền của bạn", num: true, get: (r: Row) => r.mine_total },
  { key: "mine_paid", label: admin.value ? "Đã chi" : "Đã nhận", num: true, get: (r: Row) => r.mine_paid },
  // The whole commission by who gets it, from the campaign's table and Khoán / Chia (owner, 2026-11-16).
  { key: "level", label: "Mức HH", get: (r: Row) => r.level || "", show: admin.value },
  { key: "pub_bonus", label: "HH Pub", num: true, get: (r: Row) => r.pub_bonus ?? 0, show: admin.value },
  { key: "tl_bonus", label: "HH TeamLead", num: true, get: (r: Row) => r.tl_bonus ?? 0, show: admin.value },
  { key: "am_bonus", label: "HH AM", num: true, get: (r: Row) => r.am_bonus ?? 0, show: admin.value },
  { key: "hod_bonus", label: "HH HOD", num: true, get: (r: Row) => r.hod_bonus ?? 0, show: admin.value },
  { key: "bonus_total", label: "Tổng HH Pub + quản lý", num: true, get: (r: Row) => r.bonus_total ?? 0, show: admin.value },
] as Col[]).filter((c) => c.show !== false))
// The person's columns of Chi tiết case; `cols` (all of them) still drives sort, search fallback and the details pane.
const casesCols = useMyColumns("ds.cases", () => cols.value.map((c) => ({ key: c.key, label: c.label, cls: c.num ? "n" : undefined, required: c.key === "order" })))
const shownCaseCols = computed(() => { const by = new Map(cols.value.map((c) => [c.key, c])); return casesCols.shown.map((d) => by.get(d.key)!).filter(Boolean) })
const sortBy = ref("approved")
const sortDesc = ref(true)
const tableSearch = ref("")
function sortOn(k: string) { if (sortBy.value === k) sortDesc.value = !sortDesc.value; else { sortBy.value = k; sortDesc.value = true } }
const tableRows = computed(() => {
  const c = cols.value.find((x) => x.key === sortBy.value) ?? cols.value[0]!
  const q = tableSearch.value.trim().toLowerCase()
  const l = rows.value.filter((r) => !q || `${r.order} ${r.partner} ${r.project_name} ${r.campaign_code} ${r.sale_name}`.toLowerCase().includes(q))
  return [...l].sort((a, b) => {
    const x = c.get(a), y = c.get(b)
    const d = typeof x === "number" && typeof y === "number" ? x - y : String(x).localeCompare(String(y), "vi")
    return sortDesc.value ? -d : d
  })
})
const cell = (c: Col, r: Row) => {
  const v = c.get(r)
  if (c.key === "approved") return day(String(v))
  if (c.key === "disbursed") return v ? day(String(v)) : "—"
  return c.num ? full(Number(v)) : v
}
// Bấm một case → khung chi tiết bên phải (components/bi/BiCaseDetail.vue).
const detailId = ref("")
const detailRow = computed(() => rows.value.find((r) => r.id === detailId.value) ?? null)
const detailFields = computed(() => (detailRow.value ? cols.value.filter((c) => c.key !== "order").map((c) => ({ label: c.label, value: String(cell(c, detailRow.value!) ?? "") })) : []))
watch(page, () => { detailId.value = "" })
const colTotal = (c: Col) => (c.num ? full(tableRows.value.reduce((n, r) => n + Number(c.get(r)), 0)) : "")

// A dedicated reconciliation workbook, recomputed by the API with the same RBAC and selected rows.
const exporting = ref(false)
async function exportXlsx() {
  exporting.value = true
  try {
    await exportReconciliation(parameters.value, tableRows.value, [...sel.project], DIMS.value.map(d=>`${d.label}: ${sel[d.key].size?[...sel[d.key]].map(value=>d.key==='project'?catalog.value.find(p=>p.id===value)?.name||value:value).join(', '):'Tất cả'}`).concat(`Tìm kiếm: ${tableSearch.value||'Không'}`))
  } catch (err) { toast({ tone: "error", title: errorMessage(err, "Không xuất được file") }) }
  finally { exporting.value = false }
}
const projectRows=computed(()=>catalog.value.filter(p=>!sel.project.size||sel.project.has(p.id)).map(p=>{
 const leads=tableRows.value.filter(r=>r.project_id===p.id)
 return {...p,count:leads.length,total:leads.reduce((n,r)=>n+r.mine_total,0),paid:leads.reduce((n,r)=>n+r.mine_paid,0),unpaid:leads.reduce((n,r)=>n+(r.mine_unpaid??Math.max(r.mine_total-r.mine_paid,0)),0)}
}))

async function refresh() {
  try{await client.invalidateQueries({predicate:q=>String(q.queryKey[0]).startsWith('/api/v1/tenant/reconcile')||String(q.queryKey[0]).startsWith('/api/v1/tenant/finance/')},{throwOnError:true});toast({tone:'success',title:'Đã làm mới dữ liệu'})}
  catch(err){toast({tone:'error',title:errorMessage(err,'Không làm mới được dữ liệu')})}
}

const history = computed(() => payments.data.value?.data ?? [])
const historySearch = ref("")
const historyRows = computed(() => {
  const q = historySearch.value.trim().toLowerCase()
  return history.value.filter((p) => !q || `${p.order} ${p.partner} ${p.campaign_code} ${p.note}`.toLowerCase().includes(q))
})
async function removePayment(p: Payment) {
  if (!(await askConfirm({ kind: "danger", title: `Xóa khoản ${full(p.amount)} đ của case ${p.order || p.campaign_code} (ngày ${day(p.paid_on)})? Số còn lại của case tăng lại tương ứng.`, ok: "Xóa" }))) return
  try {
    await api(`/api/v1/tenant/reconcile/payments/${p.id}`, { method: "DELETE" })
    await Promise.all([client.invalidateQueries({ queryKey: ["/api/v1/tenant/reconcile"] }), client.invalidateQueries({ queryKey: ["/api/v1/tenant/reconcile/payments"] })])
    toast({ tone: "success", title: "Đã xóa khoản thanh toán" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  }
}
</script>

<template>
  <div class="bi">
    <header class="bi-top">
      <div class="bi-top__l"><svg class="bi-mark" viewBox="0 0 64 64" width="24" height="24" aria-hidden="true"><rect width="64" height="64" rx="15" fill="#0B2A6F"/><rect x="11" y="17" width="42" height="30" rx="13" fill="none" stroke="#fff" stroke-width="4.4"/><rect x="22.5" y="25.5" width="5.6" height="13" rx="2.8" fill="#fff"/><path d="M35.5 35a6.6 6.6 0 0 1 11 0" stroke="#FF6A2B" stroke-width="4.4" fill="none" stroke-linecap="round"/></svg><b>3RDHub <span class="bi-mark__o">Vietnam</span></b><span class="bi-sep">›</span><span>Đối soát</span><small v-if="data?.generated_at">Cập nhật {{new Date(data.generated_at).toLocaleTimeString('vi-VN')}}</small><span v-if="uat" class="bi-uat">UAT</span></div>
      <div class="bi-top__r"><button type="button" class="bi-who" title="Cài đặt" @click="go('cai-dat')">{{ session.user?.display_name || session.user?.email }}</button><BiNotifications /><button type="button" class="bi-topbtn" title="Cài đặt" aria-label="Cài đặt" :class="{ 'is-on': page === 'cai-dat' }" @click="go('cai-dat')"><SettingsIcon :size="17" /></button><button type="button" class="bi-topbtn" title="Đăng xuất" @click="signOut"><LogOut :size="16" /></button></div>
    </header>
    <!-- Page tabs on top, under the title bar (owner, 2026-11-16: "các tab t muốn nó ở trên chứ k phải ở dưới chiếm chỗ"). -->
    <nav class="bi-tabs" aria-label="Trang">
      <button v-for="p in PAGES" :key="p.key" type="button" :class="{ 'is-on': page === p.key }" :aria-current="page === p.key ? 'page' : undefined" @click="go(p.key)">{{ p.label }}</button>
    </nav>
    <div class="bi-actions">
      <button type="button" @click="refresh"><RefreshCw :size="15" /> Làm mới</button>
      <button v-if="isReportPage" type="button" :disabled="!data || !canRead || query.isFetching.value || query.isError.value || exporting" @click="exportXlsx"><Download :size="15" /> Xuất báo cáo đối soát</button>
      <button v-if="isReportPage" type="button" :disabled="!anyFilter" @click="resetFilters"><RotateCcw :size="15" /> Đặt lại bộ lọc</button>
      <span class="bi-actions__sp" />
      <div v-if="isReportPage" class="bi-period"><BiSlicer label="Kỳ báo cáo" :model-value="[period]" :options="[{value:'all',label:'Tất cả thời gian'},{value:'months',label:'Theo tháng duyệt'}]" :multiple="false" :clearable="false" @update:model-value="period=$event[0]||period"/></div>
      <div v-if="isReportPage&&period==='months'" class="bi-period"><span>Tháng duyệt từ</span><BiSlicer label="Từ tháng duyệt" :options="monthOptions" :model-value="[from]" :multiple="false" :clearable="false" @update:model-value="from=$event[0]||from"/></div>
      <div v-if="isReportPage&&period==='months'" class="bi-period"><span>đến</span><BiSlicer label="Đến tháng duyệt" :options="monthOptions" :model-value="[to]" :multiple="false" :clearable="false" @update:model-value="to=$event[0]||to"/></div>
      <button v-if="isReportPage" type="button" :class="{ 'is-on': paneOpen }" @click="paneOpen = !paneOpen"><Filter :size="15" /> Bộ lọc</button>
    </div>

    <div class="bi-body" :class="{ 'no-nav': !navOpen, 'no-pane': !showPane }">
      <nav class="bi-nav" aria-label="Trang">
        <button type="button" class="bi-nav__toggle" :aria-label="navOpen ? 'Thu gọn' : 'Mở rộng'" @click="navOpen = !navOpen"><component :is="navOpen ? ChevronLeft : ChevronRight" :size="16" /></button>
        <template v-if="navOpen">
          <h3>Trang</h3>
          <template v-for="p in PAGES" :key="p.key">
            <h3 v-if="'group' in p && p.group" class="bi-nav__group">{{ p.group }}</h3>
            <button type="button" class="bi-nav__item" :class="{ 'is-on': page === p.key }" @click="go(p.key)"><component :is="p.icon" v-if="'icon' in p" :size="16" class="bi-nav__ico" />{{ p.label }}</button>
          </template>
        </template>
      </nav>

      <main class="bi-canvas">
        <BiLoadBar class="bi-canvas__load" />
        <BiSplash :show="splash" />
        <aside v-if="pkAsk && !splash && page !== 'cai-dat'" class="bi-pk-ask" role="dialog" aria-label="Bật đăng nhập nhanh">
          <b>Lần sau đăng nhập bằng {{ pkBio.label }}?</b>
          <span>Như app ngân hàng, không cần nhập email và mật khẩu.</span>
          <div><button type="button" class="pay-btn" @click="pkNow">Bật ngay</button><button type="button" class="ghost-btn" @click="pkLater">Để sau</button></div>
        </aside>
        <p v-if="!canRead" class="bi-msg" role="alert">Bạn chưa được cấp quyền Xem Đối soát. Liên hệ quản trị viên để cấp quyền trong Phân quyền.</p>
        <p v-else-if="query.isError.value" class="bi-msg">{{ errorMessage(query.error.value, "Không tải được dữ liệu đối soát") }}</p>
        <BiSkeleton v-else-if="!data && query.isPending.value" :kind="isReportPage ? 'report' : 'table'" />
        <template v-else-if="data">
          <!-- Tổng quan -->
          <div v-if="page === 'tong-quan'" class="bi-page bi-page--overview">
            <section class="v v-slicer">
              <header class="v-h"><h4>Tháng duyệt</h4></header>
              <div class="v-slicer__list">
                <button v-for="[m, n] in values('month')" :key="m" type="button" :class="{ 'is-on': sel.month.has(m) }" @click="toggleValue('month', m)"><i />{{ m }} <small>{{ n }}</small></button>
              </div>
            </section>
            <section v-for="c in cards" :key="c.label" class="v v-card">
              <b :class="{ warn: c.warn }">{{ c.value }}</b><span>{{ c.label }}</span>
            </section>
            <section class="v v-gauge">
              <header class="v-h"><h4>{{ admin ? "Tỷ lệ đã trả" : "Tỷ lệ đã nhận" }}</h4></header>
              <svg viewBox="0 0 180 104" class="v-gauge__svg" role="img" :aria-label="`${Math.round(ratio * 100)}%`">
                <path d="M 20 90 A 70 70 0 0 1 160 90" fill="none" stroke="#E6E6E6" stroke-width="22" />
                <path v-if="ratio > 0" :d="gaugePath" pathLength="100" class="v-gauge__arc" fill="none" stroke="#118DFF" stroke-width="22" />
                <text x="90" y="84" text-anchor="middle" class="v-gauge__val">{{ Math.round(ratio * 100) }}%</text>
                <text x="20" y="102" text-anchor="middle" class="v-gauge__lim">0%</text>
                <text x="160" y="102" text-anchor="middle" class="v-gauge__lim">100%</text>
              </svg>
            </section>

            <section class="v v-bars">
              <header class="v-h"><h4>{{ SERIES[0]!.label }} và {{ SERIES[1]!.label }} theo Đối tác</h4><span class="v-tools"><Maximize2 :size="13" /><MoreHorizontal :size="14" /></span></header>
              <div class="v-legend"><span v-for="s in SERIES" :key="s.label"><i :style="{ background: s.color }" />{{ s.label }}</span></div>
              <p v-if="!byPartner.length" class="v-empty">(Trống)</p>
              <div class="v-bars__plot">
                <button v-for="g in byPartner" :key="g.key" type="button" class="v-bars__row" :class="{ dim: !on('partner', g.key) }" @click="pick('partner', g.key)">
                  <span class="v-bars__cat">{{ g.key }}</span>
                  <span class="v-bars__pair">
                    <span class="v-bars__bar"><i :style="{ width: `${(g.a / maxPartner) * 100}%`, background: SERIES[0]!.color }" /><em>{{ short(g.a) }}</em></span>
                    <span class="v-bars__bar"><i :style="{ width: `${(g.b / maxPartner) * 100}%`, background: SERIES[1]!.color }" /><em>{{ short(g.b) }}</em></span>
                  </span>
                </button>
              </div>
            </section>

            <section class="v v-donut">
              <header class="v-h"><h4>Số case theo Tình trạng thanh toán</h4><span class="v-tools"><Maximize2 :size="13" /><MoreHorizontal :size="14" /></span></header>
              <div class="v-legend"><span v-for="d in donut" :key="d.s"><i :style="{ background: d.color }" />{{ d.label }}</span></div>
              <div class="v-donut__wrap">
                <svg viewBox="0 0 160 160" class="v-donut__svg">
                  <circle cx="80" cy="80" r="60" fill="none" stroke="#F0F0F0" stroke-width="28" />
                  <circle v-for="d in donut" :key="d.s" cx="80" cy="80" r="60" fill="none" :stroke="d.color" stroke-width="28" :stroke-dasharray="d.dash" :stroke-dashoffset="d.offset" transform="rotate(-90 80 80)" :class="{ dim: !on('state', d.label) }" style="cursor: pointer" @click="pick('state', d.label)" />
                </svg>
                <ul class="v-donut__labels">
                  <li v-for="d in donut" :key="d.s" :class="{ dim: !on('state', d.label) }" @click="pick('state', d.label)"><b>{{ d.n }}</b> ({{ d.pct }}%)<span>{{ d.label }}</span></li>
                </ul>
              </div>
            </section>

            <section class="v v-cols">
              <header class="v-h"><h4>{{ SERIES[1]!.label }} và Còn lại theo Tháng duyệt</h4><span class="v-tools"><Maximize2 :size="13" /><MoreHorizontal :size="14" /></span></header>
              <div class="v-legend"><span><i style="background: #118DFF" />{{ SERIES[1]!.label }}</span><span><i style="background: #E66C37" />Còn lại</span></div>
              <div class="v-cols__plot">
                <div class="v-cols__axis"><span v-for="t in [...ticks].reverse()" :key="t.t">{{ t.label }}</span></div>
                <div class="v-cols__area">
                  <div class="v-cols__grid"><i v-for="t in ticks" :key="t.t" :style="{ bottom: `${t.t * 100}%` }" /></div>
                  <button v-for="g in byMonth" :key="g.key" type="button" class="v-cols__col" :class="{ dim: !on('month', monthLabel(g.key)) }" @click="pick('month', monthLabel(g.key))">
                    <span class="v-cols__stack">
                      <em class="v-cols__lbl">{{ short(g.a) }}</em>
                      <i :style="{ height: `${(Math.max(g.a - g.b, 0) / maxMonth) * 100}%`, background: '#E66C37' }" />
                      <i :style="{ height: `${(g.b / maxMonth) * 100}%`, background: '#118DFF' }" />
                    </span>
                    <small>{{ monthLabel(g.key) }}</small>
                  </button>
                </div>
              </div>
            </section>

            <section class="v v-proj">
              <header class="v-h"><h4>Theo Dự án và Chiến dịch</h4><span style="display: flex; align-items: center; gap: 8px"><BiColumns :cols="projTreeCols" /><span class="v-tools"><Maximize2 :size="13" /><MoreHorizontal :size="14" /></span></span></header>
              <div class="v-scroll">
                <table class="v-table">
                  <thead><tr><th v-for="k in projTreeCols.shown" :key="k.key" :class="k.cls">{{ k.label }}</th></tr></thead>
                  <tbody>
                    <template v-for="p in byProject" :key="p.key">
                      <tr class="v-proj__p" @click="toggleProj(p.key)">
                        <template v-for="k in projTreeCols.shown" :key="k.key">
                          <td v-if="k.key === 'name'"><component :is="openProj.has(p.key) ? ChevronDown : ChevronRight" :size="14" class="v-proj__chev" /><b>{{ p.name }}</b> <small class="bi-muted">{{ p.camps.length }} chiến dịch</small></td>
                          <td v-else-if="k.key === 'n'" class="n">{{ full(p.n) }}</td>
                          <td v-else-if="k.key === 'sale'" class="n">{{ full(p.sale) }}</td>
                          <td v-else-if="k.key === 'a'" class="n">{{ full(p.a) }}</td>
                          <td v-else-if="k.key === 'b'" class="n">{{ full(p.b) }}</td>
                          <td v-else-if="k.key === 'left'" class="n">{{ full(Math.max(p.a - p.b, 0)) }}</td>
                          <td v-else-if="k.key === 'pct'" class="n">{{ pctPaid(p) }}</td>
                        </template>
                      </tr>
                      <template v-if="openProj.has(p.key)">
                        <tr v-for="c in p.camps" :key="p.key + c.key" class="v-proj__c" :class="{ dim: !on('campaign', c.key) }" @click="pick('campaign', c.key)">
                          <template v-for="k in projTreeCols.shown" :key="k.key">
                            <td v-if="k.key === 'name'"><span>{{ c.key }}</span> <small class="bi-muted">{{ c.name }}</small></td>
                            <td v-else-if="k.key === 'n'" class="n">{{ full(c.n) }}</td>
                            <td v-else-if="k.key === 'sale'" class="n">{{ full(c.sale) }}</td>
                            <td v-else-if="k.key === 'a'" class="n">{{ full(c.a) }}</td>
                            <td v-else-if="k.key === 'b'" class="n">{{ full(c.b) }}</td>
                            <td v-else-if="k.key === 'left'" class="n">{{ full(Math.max(c.a - c.b, 0)) }}</td>
                            <td v-else-if="k.key === 'pct'" class="n">{{ pctPaid(c) }}</td>
                          </template>
                        </tr>
                      </template>
                    </template>
                    <tr v-if="!byProject.length"><td :colspan="projTreeCols.colspan()" class="v-empty">(Trống)</td></tr>
                  </tbody>
                </table>
              </div>
            </section>

            <section class="v v-matrix">
              <header class="v-h"><h4>{{ data.role !== "member" ? "Theo Sale" : "Theo Chiến dịch" }}</h4><span style="display: flex; align-items: center; gap: 8px"><BiColumns :cols="matrixCols" /><span class="v-tools"><Maximize2 :size="13" /><MoreHorizontal :size="14" /></span></span></header>
              <div class="v-scroll">
                <table class="v-table">
                  <thead><tr><th v-for="k in matrixCols.shown" :key="k.key" :class="k.cls">{{ k.label }}</th></tr></thead>
                  <tbody>
                    <tr v-for="x in matrix" :key="x.key" :class="{ dim: data.role !== 'member' && !on('sale', x.key) }" @click="data.role !== 'member' && pick('sale', x.key)">
                      <template v-for="k in matrixCols.shown" :key="k.key">
                        <td v-if="k.key === 'key'">{{ x.key }}</td>
                        <td v-else-if="k.key === 'n'" class="n">{{ full(x.n) }}</td>
                        <td v-else-if="k.key === 'sale'" class="n">{{ full(x.sale) }}</td>
                        <td v-else-if="k.key === 'a'" class="n">{{ full(x.a) }}</td>
                        <td v-else-if="k.key === 'b'" class="n">{{ full(x.b) }}</td>
                      </template>
                    </tr>
                  </tbody>
                  <tfoot><tr><template v-for="k in matrixCols.shown" :key="k.key">
                    <td v-if="k.key === 'key'">Tổng</td>
                    <td v-else class="n">{{ full(matrixTotal[k.key as "n" | "sale" | "a" | "b"]) }}</td>
                  </template></tr></tfoot>
                </table>
              </div>
            </section>
          </div>

          <div v-else-if="page==='du-an'" class="bi-page">
            <section class="v v-full"><header class="v-h"><h4>Tổng hợp {{projectRows.length}} dự án · gồm dự án có 0 lead đã duyệt</h4><BiColumns :cols="projectsCols" /></header><div class="v-scroll"><table class="v-table v-table--projects">
              <thead><tr><th v-for="k in projectsCols.shown" :key="k.key" :class="k.cls">{{ k.label }}</th></tr></thead>
              <tbody>
                <tr v-for="project in projectRows" :key="project.id"><template v-for="k in projectsCols.shown" :key="k.key">
                  <td v-if="k.key === 'name'">{{project.name}}</td>
                  <td v-else-if="k.key === 'partner'">{{project.partner||'—'}}</td>
                  <td v-else-if="k.key === 'count'" class="n">{{full(project.count)}}</td>
                  <td v-else-if="k.key === 'total'" class="n">{{full(project.total)}}</td>
                  <td v-else-if="k.key === 'paid'" class="n">{{full(project.paid)}}</td>
                  <td v-else-if="k.key === 'unpaid'" class="n">{{full(project.unpaid)}}</td>
                </template></tr>
                <tr v-if="!projectRows.length"><td :colspan="projectsCols.colspan()" class="v-empty">Chưa có dự án.</td></tr>
              </tbody></table></div></section>
          </div>
          <!-- Chi tiết case -->
          <div v-else-if="page === 'chi-tiet'" class="bi-page">
            <section class="v v-full">
              <header class="v-h"><h4>Chi tiết case · {{ full(tableRows.length) }}</h4><span style="display: flex; align-items: center; gap: 8px"><label class="v-search"><Search :size="14" /><input v-model="tableSearch" placeholder="Tìm mã đơn, đối tác, sale" /></label><BiColumns :cols="casesCols" /></span></header>
              <div class="v-scroll v-scroll--tall">
                <table class="v-table v-table--sticky">
                  <thead><tr><th v-for="c in shownCaseCols" :key="c.key" :class="{ n: c.num }" @click="sortOn(c.key)">{{ c.label }}<span v-if="sortBy === c.key">{{ sortDesc ? " ▼" : " ▲" }}</span></th></tr></thead>
                  <tbody>
                    <tr v-for="r in tableRows" :key="r.id" class="row-click" :class="{ 'is-picked': detailId === r.id }" tabindex="0" @click="detailId = r.id" @keydown.enter="detailId = r.id">
                      <td v-for="c in shownCaseCols" :key="c.key" :class="{ n: c.num, ['st-' + stateOf(r)]: c.key === 'state' }"><span v-if="c.key==='lead_status'" class="bi-lead-status" :style="{color:statusColorHex[r.status_color||'green'],background:(statusColorHex[r.status_color||'green']||'#107c41')+'20'}">{{cell(c,r)}}</span><template v-else>{{cell(c,r)}}</template></td>
                    </tr>
                  </tbody>
                  <tfoot><tr><td v-for="c in shownCaseCols" :key="c.key" :class="{ n: c.num }">{{ c.key === "order" ? "Tổng" : colTotal(c) }}</td></tr></tfoot>
                </table>
              </div>
            </section>
          </div>

          <BiUnassigned v-else-if="page==='chua-gan'"/>
          <BiTaxes v-else-if="page==='thue'"/>
          <BiReceipts v-else-if="page === 'tien-ve'" />
          <BiStatements v-else-if="page === 'bien-ban'" />
          <BiAging v-else-if="page === 'cong-no'" />
          <BiMemberStatements v-else-if="page === 'doi-soat-tv'" />
          <BiCommissionTable v-else-if="page === 'bang-hoa-hong'" />
          <BiOrders v-else-if="page === 'lenh-chi'" />
          <BiSettings v-else-if="page === 'cai-dat'" :can-appearance="canSettings" :can-orders="canManage && canSettings" />
          <BiSearch v-else-if="page === 'tim-kiem'" />
          <BiLogs v-else-if="page === 'nhat-ky'" :campaigns="(data?.campaigns ?? []).map((x) => ({ code: x.code, name: x.name }))" />
          <BiReportImport v-else-if="page === 'nhap-bao-cao'" :campaigns="(data?.campaigns ?? []).map((x) => ({ code: x.code, name: x.name }))" />
          <BiConversions v-else-if="page === 'conversion'" :campaigns="(data?.campaigns ?? []).map((x) => ({ code: x.code, name: x.name }))" />
          <BiPayoutPlans v-else-if="page === 'lich-chi'" />

          <!-- Lịch sử thanh toán -->
          <div v-else-if="page === 'lich-su'" class="bi-page">
            <section class="v v-full">
              <header class="v-h"><h4>Lịch sử phân bổ · {{ full(historyRows.length) }} khoản · {{ full(historyRows.reduce((n, p) => n + p.amount, 0)) }} đ</h4><span style="display: flex; align-items: center; gap: 8px"><label class="v-search"><Search :size="14" /><input v-model="historySearch" placeholder="Tìm mã đơn, đối tác, ghi chú" /></label><BiColumns :cols="historyCols" /></span></header>
              <div class="v-scroll v-scroll--tall">
                <table class="v-table v-table--sticky">
                  <thead><tr><th v-for="k in historyCols.shown" :key="k.key" :class="k.cls">{{ k.label }}</th><th /></tr></thead>
                  <tbody>
                    <tr v-for="p in historyRows" :key="p.id">
                      <template v-for="k in historyCols.shown" :key="k.key">
                        <td v-if="k.key === 'paid_on'">{{ day(p.paid_on) }}</td>
                        <td v-else-if="k.key === 'order'">{{ p.order }}</td>
                        <td v-else-if="k.key === 'partner'">{{ p.partner }}</td>
                        <td v-else-if="k.key === 'campaign'">{{ p.campaign_code }}</td>
                        <td v-else-if="k.key === 'amount'" class="n">{{ full(p.amount) }}</td>
                        <td v-else-if="k.key === 'note'" class="note">{{ p.note }}</td>
                        <td v-else-if="k.key === 'by'">{{ p.by }}</td>
                        <td v-else-if="k.key === 'created_at'">{{ new Date(p.created_at).toLocaleString("vi-VN", { hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit" }) }}</td>
                      </template>
                      <td><button type="button" class="del" :aria-label="`Xóa khoản ${p.order}`" @click="removePayment(p)"><Trash2 :size="14" /></button></td>
                    </tr>
                    <tr v-if="!historyRows.length"><td :colspan="historyCols.colspan(1)" class="v-empty">Chưa có khoản thanh toán nào.</td></tr>
                  </tbody>
                </table>
              </div>
            </section>
          </div>
        </template>
      </main>

      <aside v-if="showPane" class="bi-pane" aria-label="Bộ lọc">
        <header><h3>Bộ lọc</h3><button type="button" :disabled="!anyFilter" @click="resetFilters">Xóa tất cả</button></header>
        <p class="bi-pane__sub">Bộ lọc trên mọi trang</p>
        <div v-for="d in DIMS" :key="d.key" class="bi-filter-slicer"><BiSlicer :label="d.label" :options="values(d.key).map(([value,count])=>({value,label:d.key==='project'?catalog.find(p=>p.id===value)?.name||value:d.key==='campaign'?`${value} — ${data?.campaigns.find(c=>c.code===value)?.name||value}`:value,count}))" :model-value="[...sel[d.key]]" @update:model-value="sel[d.key]=new Set($event)"/></div>
      </aside>
    </div>

    <BiCaseDetail v-if="detailRow" :id="detailRow.id" :title="detailRow.order || detailRow.id.slice(0, 8)" :fields="detailFields" @close="detailId = ''" />
  </div>
</template>

<style>
/* Not scoped, so the page components (components/bi/*) share it; every rule sits under .bi (CSS nesting). */
.bi-lead-status{display:inline-block;padding:2px 6px;border-radius:3px}.bi { --bi-font: "Segoe UI", "Segoe UI Web (West European)", -apple-system, BlinkMacSystemFont, Roboto, "Helvetica Neue", Arial, sans-serif; --bi-ink: #252423; --bi-sub: #605E5C; --bi-line: #E1DFDD; --bi-canvas: #EAEAEA; display: grid; grid-template-rows: 48px 34px 40px minmax(0, 1fr); height: 100dvh; min-width: 1100px; background: var(--bi-canvas); color: var(--bi-ink); font-family: var(--bi-font); font-size: 13px; color-scheme: light; }
.bi {
  & button { font: inherit; color: inherit; cursor: pointer; }
  & button:disabled { opacity: .45; cursor: default; }
  .bi-top { display: flex; align-items: center; justify-content: space-between; padding: 0 16px; background: #1B1A19; color: #fff; }
  .bi-top__l { display: flex; align-items: center; gap: 10px; font-size: 14px; }
  .bi-top__l b { font-weight: 600; }
  .bi-mark { flex: none; border-radius: 5px; box-shadow: 0 0 0 1px #ffffff26; }
  .bi-mark__o { color: #FF6A2B; }
  .bi-sep { opacity: .5; }
  .bi-uat { padding: 1px 8px; border-radius: 3px; background: #D97706; font-size: 11px; font-weight: 700; letter-spacing: .08em; }
  .bi-top__r { display: flex; align-items: center; gap: 12px; }
  .bi-who { padding: 0 6px; height: 32px; border: 0; background: transparent; color: #fff !important; font: inherit; font-size: 13px; opacity: .9; cursor: pointer; }
  .bi-who:hover { opacity: 1; background: #ffffff1a; }
  .bi-topbtn { display: grid; place-items: center; width: 32px; height: 32px; border: 0; border-radius: 4px; background: transparent; color: #fff !important; }
  .bi-topbtn:hover, .bi-topbtn.is-on { background: rgba(255, 255, 255, .12); }
  .bi-actions { display: flex; align-items: center; gap: 4px; padding: 0 12px; background: #fff; border-bottom: 1px solid var(--bi-line); }
  .bi-actions button { display: inline-flex; align-items: center; gap: 6px; height: 30px; padding: 0 10px; border: 0; border-radius: 3px; background: transparent; }
  .bi-actions button:hover:not(:disabled), .bi-actions button.is-on { background: #F3F2F1; }
  .bi-actions__sp { flex: 1; }
  .bi-actions .bi-slicer__label{display:none}.bi-period .bi-slicer{width:155px}.bi-filter-slicer{background:#fff;border:1px solid #e1dfdd;padding:9px 10px;margin-bottom:10px}.bi-filter-slicer .bi-slicer__trigger{margin-top:3px}
  .bi-period { display: inline-flex; align-items: center; gap: 6px; margin-right: 6px; color: var(--bi-sub); }
  & select, & input:not([type="checkbox"]) { height: 28px; padding: 0 8px; border: 1px solid #8A8886; border-radius: 2px; background: #fff; color: var(--bi-ink); font: inherit; }
  & input[type="checkbox"] { width: 14px; height: 14px; accent-color: #118DFF; }
  .bi-body { display: grid; grid-template-columns: 200px minmax(0, 1fr) 260px; min-height: 0; }
  .bi-body.no-nav { grid-template-columns: 36px minmax(0, 1fr) 260px; }
  .bi-body.no-pane { grid-template-columns: 200px minmax(0, 1fr); }
  .bi-body.no-nav.no-pane { grid-template-columns: 36px minmax(0, 1fr); }
  .bi-nav { position: relative; display: flex; flex-direction: column; gap: 2px; padding: 12px 8px; background: #fff; border-right: 1px solid var(--bi-line); overflow: auto; }
  .bi-nav h3 { margin: 4px 8px 8px; font-size: 13px; font-weight: 600; color: var(--bi-ink) !important; }
  .bi-nav__toggle { align-self: flex-end; display: grid; place-items: center; width: 24px; height: 24px; border: 0; background: transparent; border-radius: 3px; }
  .bi-nav__item { padding: 8px 10px; border: 0; border-left: 3px solid transparent; background: transparent; text-align: left; border-radius: 0; }
  .bi-nav__item:hover { background: #F3F2F1; }
  .bi-nav__item.is-on { border-left-color: #F2C811; background: #F3F2F1; font-weight: 600; }
  .bi-canvas__load { position: sticky; top: -16px; z-index: 5; margin: -16px -16px 14px; }
  .bi-canvas { min-width: 0; overflow: auto; padding: 16px; }
  .bi-msg { margin: 40px auto; max-width: 520px; padding: 16px; background: #fff; border: 1px solid var(--bi-line); text-align: center; }
  .bi-page { display: grid; gap: 12px; }
  .v { position: relative; display: flex; flex-direction: column; gap: 8px; min-width: 0; padding: 12px 14px; background: #fff; box-shadow: 0 1px 2px rgba(0, 0, 0, .08); border-radius: 2px; }
  .v-h { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  .v-h h4 { margin: 0; font-size: 14px; font-weight: 600; color: var(--bi-ink) !important; }
  /* owner, 2026-11-07 (chọn cột): the Cột button sits on the right of a header even between h4 and other buttons; .bi-cols-bar = small right-aligned bar above a table. */
  .v-h > .bi-cols__btn { margin-left: auto; }
  .bi-cols-bar { display: flex; justify-content: flex-end; margin: 4px 0; }
  .v-tools { display: flex; gap: 8px; color: var(--bi-sub); opacity: 0; transition: opacity .1s; }
  .v:hover .v-tools { opacity: 1; }
  .v-legend { display: flex; flex-wrap: wrap; gap: 4px 14px; font-size: 12px; color: var(--bi-sub); }
  .v-legend span { display: inline-flex; align-items: center; gap: 5px; }
  .v-legend i { width: 9px; height: 9px; border-radius: 50%; display: inline-block; }
  .v-empty { margin: 0; color: var(--bi-sub); text-align: center; padding: 16px; }
  .dim { opacity: .3; }
  .v-slicer { grid-column: span 2; grid-row: span 1; }
  .v-slicer__list { display: grid; gap: 2px; max-height: 120px; overflow: auto; }
  .v-slicer__list button { display: flex; align-items: center; gap: 8px; padding: 3px 4px; border: 0; background: transparent; text-align: left; }
  .v-slicer__list i { width: 12px; height: 12px; border: 1px solid #605E5C; border-radius: 2px; flex: none; }
  .v-slicer__list button.is-on i { background: #118DFF; border-color: #118DFF; box-shadow: inset 0 0 0 2px #fff; }
  .v-slicer__list small { margin-left: auto; color: var(--bi-sub); }
  .v-card { grid-column: span 2; justify-content: center; align-items: center; text-align: center; min-height: 120px; }
  .v-card b { font-size: clamp(20px, 1.9vw, 30px); font-weight: 300; color: var(--bi-ink); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .v-card b.warn { color: #D64550; }
  .v-card span { font-size: 13px; color: var(--bi-sub); }
  .v-gauge { grid-column: span 2; }
  .v-gauge h4, .v-card span { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .v-gauge__svg { width: 100%; max-height: 110px; }
  .v-gauge__val { font-size: 22px; font-weight: 300; fill: var(--bi-ink); }
  .v-gauge__lim { font-size: 10px; fill: var(--bi-sub); }
  .bi-page--overview { grid-template-columns: repeat(14, minmax(0, 1fr)); grid-auto-flow: row dense; }
  .v-bars { grid-column: span 9; min-height: 330px; }
  .v-bars__plot { display: grid; gap: 6px; }
  .v-bars__row { display: grid; grid-template-columns: 130px minmax(0, 1fr); gap: 10px; align-items: center; padding: 2px 0; border: 0; background: transparent; text-align: left; }
  .v-bars__cat { font-size: 12px; color: var(--bi-ink); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .v-bars__pair { display: grid; gap: 2px; }
  .v-bars__bar { display: flex; align-items: center; gap: 6px; height: 13px; }
  .v-bars__bar i { display: block; height: 100%; min-width: 1px; }
  .v-bars__bar em { font-style: normal; font-size: 11px; color: var(--bi-sub); white-space: nowrap; }
  .v-donut { grid-column: span 5; min-height: 330px; }
  .v-donut__wrap { display: flex; align-items: center; gap: 18px; flex: 1; }
  .v-donut__svg { width: 170px; height: 170px; flex: none; }
  .v-donut__labels { list-style: none; margin: 0; padding: 0; display: grid; gap: 10px; }
  .v-donut__labels li { display: grid; cursor: pointer; font-size: 13px; }
  .v-donut__labels li b { font-size: 16px; font-weight: 600; }
  .v-donut__labels li span { color: var(--bi-sub); font-size: 12px; }
  .v-cols { grid-column: span 7; min-height: 320px; }
  .v-cols__plot { display: grid; grid-template-columns: 54px minmax(0, 1fr); gap: 6px; flex: 1; min-height: 220px; }
  .v-cols__axis { display: flex; flex-direction: column; justify-content: space-between; padding-bottom: 14px; margin-top: 12px; font-size: 10px; color: var(--bi-sub); text-align: right; }
  .v-cols__area { position: relative; display: flex; align-items: stretch; justify-content: space-around; gap: 10px; padding-bottom: 20px; margin-top: 18px; }
  .v-cols__grid { position: absolute; inset: 0 0 20px; pointer-events: none; }
  .v-cols__grid i { position: absolute; left: 0; right: 0; border-top: 1px dotted #C8C6C4; }
  .v-cols__col { position: relative; display: flex; flex-direction: column; justify-content: flex-end; align-items: center; flex: 1; max-width: 90px; border: 0; background: transparent; padding: 0; }
  .v-cols__stack { position: relative; display: flex; flex-direction: column; justify-content: flex-end; width: 60%; height: 100%; }
  .v-cols__stack i { display: block; width: 100%; }
  .v-cols__lbl { position: absolute; top: -2px; left: 50%; transform: translate(-50%, -100%); font-style: normal; font-size: 11px; color: var(--bi-sub); white-space: nowrap; }
  .v-cols__col small { position: absolute; bottom: -20px; font-size: 11px; color: var(--bi-sub); white-space: nowrap; }
  .v-matrix { grid-column: span 7; min-height: 320px; }
  .v-proj { grid-column: 1 / -1; }
  .v-proj__p { cursor: pointer; background: #FAF9F8; }
  .v-proj__p td:first-child { display: flex; align-items: center; gap: 6px; }
  .v-proj__chev { flex: none; color: #605E5C; }
  .v-proj__c { cursor: pointer; }
  .v-proj__c td:first-child { padding-left: 32px !important; }
  .v-scroll { overflow: auto; flex: 1; min-height: 0; }
  .v-scroll--tall { max-height: calc(100dvh - 48px - 40px - 34px - 140px); }
  .v-table { width: 100%; border-collapse: collapse; font-size: 12px; font-variant-numeric: tabular-nums; }
  .v-table th { padding: 6px 8px; text-align: left; font-weight: 600; color: var(--bi-ink); border-bottom: 1px solid #C8C6C4; white-space: nowrap; cursor: pointer; background: #fff; }
  .v-table td { padding: 5px 8px; border-bottom: 1px solid #F3F2F1; white-space: nowrap; }
  .v-table tbody tr:hover td { background: #F3F2F1; }
  .v-table tbody tr { cursor: default; }
  .v-matrix .v-table tbody tr { cursor: pointer; }
  .v-table tfoot td { font-weight: 700; border-top: 1px solid #C8C6C4; border-bottom: 0; background: #fff; }
  .v-table--sticky thead th { position: sticky; top: 0; z-index: 1; }
  .v-table--sticky tfoot td { position: sticky; bottom: 0; }
  .v-table .n { text-align: right; }
  .v-table td.left { color: #D64550; font-weight: 600; }
  .v-table td.note { max-width: 280px; overflow: hidden; text-overflow: ellipsis; }
  .st-paid { color: #118DFF; }
  .st-partial { color: #12239E; }
  .st-unpaid { color: #D64550; }
  .v-full { min-height: 0; }
  .v-search { display: inline-flex; align-items: center; gap: 6px; color: var(--bi-sub); }
  .v-search input { width: 240px; }
  .chk { width: 30px; }
  tr.picked td { background: #EAF4FF; }
  .pay-bar { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; padding: 8px 10px; background: #FAF9F8; border: 1px solid var(--bi-line); }
  .pay-bar label { display: inline-flex; align-items: center; gap: 6px; color: var(--bi-sub); }
  .pay-note { flex: 1; min-width: 260px; }
  .pay-note input { flex: 1; }
  .pay-sum { color: var(--bi-sub); }
  .pay-sum b { color: var(--bi-ink); }
  .pay-btn { display: inline-flex; align-items: center; justify-content: center; gap: 6px; white-space: nowrap; height: 32px; padding: 0 16px; border: 0; border-radius: 2px; background: #118DFF; color: #fff !important; font-weight: 600 !important; }
  .pay-hint { margin: 0; font-size: 12px; color: var(--bi-sub); }
  .pay-amt { width: 130px; text-align: right; }
  .del { display: grid; place-items: center; width: 26px; height: 26px; border: 0; border-radius: 2px; background: transparent; color: #A4262C !important; }
  .del:hover { background: #FDE7E9; }
  .bi-pane { display: flex; flex-direction: column; gap: 8px; padding: 12px; background: #fff; border-left: 1px solid var(--bi-line); overflow: auto; }
  .bi-pane header { display: flex; align-items: center; justify-content: space-between; }
  .bi-pane h3 { margin: 0; font-size: 16px; font-weight: 600; color: var(--bi-ink) !important; }
  .bi-pane header button { border: 0; background: transparent; color: #0F6CBD; }
  .bi-pane__sub { margin: 0 0 4px; font-size: 12px; color: var(--bi-sub); }
  .fcard { border: 1px solid var(--bi-line); background: #fff; }
  .fcard.is-set { border-left: 3px solid #118DFF; }
  .fcard__h { width: 100%; display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 8px 10px; border: 0; background: #F3F2F1; text-align: left; }
  .fcard__h span { display: grid; min-width: 0; }
  .fcard__h small { color: var(--bi-sub); font-size: 11px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .fcard__h .up { transform: rotate(180deg); }
  .fcard__b { display: grid; gap: 4px; padding: 8px 10px; }
  .fcard__search { display: flex; align-items: center; gap: 6px; padding: 0 6px; border-bottom: 1px solid #8A8886; color: var(--bi-sub); }
  .fcard__search input { border: 0 !important; height: 26px !important; padding: 0 !important; flex: 1; min-width: 0; outline: none; }
  .fcard__list { display: grid; gap: 2px; max-height: 220px; overflow: auto; }
  .fcard__opt { display: flex; align-items: center; gap: 8px; padding: 2px 0; font-size: 12px; cursor: pointer; }
  .fcard__opt span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .fcard__opt small { color: var(--bi-sub); }
  .bi-tabs { display: flex; align-items: stretch; gap: 0; padding: 0 12px; background: #fff; border-bottom: 1px solid var(--bi-line); overflow-x: auto; scrollbar-width: thin; }
  .bi-tabs button { flex: none; white-space: nowrap; padding: 0 16px; border: 0; border-bottom: 3px solid transparent; background: transparent; color: var(--bi-sub); }
  .bi-tabs button:hover { background: #F3F2F1; }
  .bi-tabs button.is-on { border-bottom-color: #F2C811; color: var(--bi-ink); font-weight: 600; background: #fff; }
  & :focus-visible { outline: 2px solid #118DFF; outline-offset: 1px; }
  /* Thu từ đối tác (components/bi/*) */
  .bi-split { grid-template-columns: minmax(0, 1fr); }
  .bi-nav__item { display: flex !important; align-items: center; gap: 10px; }
  .bi-nav__ico { flex: none; color: #605E5C; }
  .bi-nav__item.is-on .bi-nav__ico { color: #252423; }
  .bi-nav__group { margin: 14px 8px 4px !important; font-size: 11px !important; font-weight: 600; text-transform: uppercase; letter-spacing: .06em; color: var(--bi-sub) !important; }
  .frm { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px 14px; }
  .frm label { display: grid; gap: 4px; color: var(--bi-sub); font-size: 12px; }
  .frm label.wide { grid-column: span 3; }
  .frm input, .frm select { width: 100%; }
  .frm input:disabled { background: #F3F2F1; color: var(--bi-ink); }
  .frm input.warn { color: #D64550; font-weight: 600; }
  .frm input[type="file"] { height: auto; padding: 4px; }
  .frm-mode { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 18px; padding: 8px 10px; background: #FAF9F8; border: 1px solid var(--bi-line); }
  .frm-mode label { display: inline-flex; align-items: center; gap: 6px; cursor: pointer; }
  .frm-sum { margin-left: auto; color: var(--bi-sub); }
  .frm-sum b { color: var(--bi-ink); }
  .frm-sum b.warn, .warn { color: #D64550; }
  .frm-act { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; }
  .frm-acts { display: flex; gap: 8px; margin-left: auto; }
  .frm-inline { display: flex; align-items: center; gap: 8px; }
  .ghost-btn { display: inline-flex; align-items: center; justify-content: center; gap: 6px; white-space: nowrap; height: 32px; padding: 0 14px; border: 1px solid #8A8886; border-radius: 2px; background: #fff; }
  .ghost-btn:hover:not(:disabled) { background: #F3F2F1; }
  .link-btn { display: inline-flex; align-items: center; gap: 6px; border: 0; background: transparent; color: #0F6CBD !important; }
  .files { white-space: normal; }
  .files > * { margin: 2px 6px 2px 0; vertical-align: middle; }
  .files a { display: inline-flex; align-items: center; gap: 3px; max-width: 180px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: #0F6CBD; text-decoration: none; }
  .files .add { display: inline-flex; align-items: center; padding: 1px 8px; border: 1px dashed #8A8886; border-radius: 2px; color: var(--bi-sub); cursor: pointer; }
  .files .add input { display: none; }
  .acts { white-space: nowrap; }
  .acts button { display: inline-grid; place-items: center; width: 26px; height: 26px; border: 0; border-radius: 2px; background: transparent; }
  .acts button:hover { background: #F3F2F1; }
  .row-click { cursor: pointer !important; }
  .v-table tr.is-picked td { background: #DEECF9 !important; }
  .st { display: inline-block; padding: 1px 8px; border-radius: 2px; font-size: 11px; font-weight: 600; }
  .s-draft { background: #F3F2F1; color: var(--bi-sub); }
  .s-sent { background: #FFF4CE; color: #8A6A00; }
  .s-ok { background: #DFF6DD; color: #107C10; }
  .s-lock { background: #12239E; color: #fff; }
  .bi-aging { grid-template-columns: repeat(4, minmax(0, 1fr)); }
  .bi-aging .v-card { grid-column: auto; min-height: 96px; }
  .v-wide { grid-column: 1 / -1; }
  .aging-bar { display: flex; align-items: center; gap: 6px; }
  .aging-track { display: flex; height: 16px; min-width: 2px; }
  .aging-track i { display: block; height: 100%; }
  .aging-bar em { font-style: normal; font-size: 11px; color: var(--bi-sub); white-space: nowrap; }
  /* Chi cho sale / quản lý */
  .s-bad { background: #FDE7E9; color: #A4262C; }
  .muted { color: var(--bi-sub); font-weight: 400; }
  .mk { display: grid; gap: 8px; padding: 10px; border: 1px solid var(--bi-line); background: #FAF9F8; }
  .frm label.wide2 { grid-column: span 2; }
  .roles { display: grid; grid-template-columns: 1fr 1fr; gap: 16px; }
  .role { display: grid; gap: 6px; align-content: start; padding: 12px; border: 1px solid var(--bi-line); }
  .role small { color: var(--bi-sub); }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; min-height: 26px; }
  .chip { display: inline-flex; align-items: center; gap: 4px; padding: 2px 4px 2px 10px; border-radius: 12px; background: #EAF4FF; color: #12239E; font-size: 12px; }
  .chip button { display: grid; place-items: center; width: 18px; height: 18px; border: 0; border-radius: 50%; background: transparent; }
  .chip button:hover { background: rgba(0, 0, 0, .08); }
}

/* Power BI motion (owner, 2026-11-01): visuals rise in one after another on every page, bars and columns grow,
   the donut turns in and the gauge sweeps. Pages are v-if, so this replays when switching pages. */
.bi-page > .v, .bi-page > section, .bi-aging > .v { animation: bi-in .45s cubic-bezier(.2, .7, .2, 1) both; }
.bi-page > :nth-child(2) { animation-delay: .04s; } .bi-page > :nth-child(3) { animation-delay: .08s; }
.bi-page > :nth-child(4) { animation-delay: .12s; } .bi-page > :nth-child(5) { animation-delay: .16s; }
.bi-page > :nth-child(6) { animation-delay: .2s; } .bi-page > :nth-child(7) { animation-delay: .24s; }
.bi-page > :nth-child(8) { animation-delay: .28s; } .bi-page > :nth-child(9) { animation-delay: .32s; }
.bi-page > :nth-child(n+10) { animation-delay: .36s; }
.v-bars__bar i { transform-origin: left center; animation: bi-grow-x .8s cubic-bezier(.2, .7, .2, 1) .25s both; }
.v-cols__stack i { transform-origin: center bottom; animation: bi-grow-y .8s cubic-bezier(.2, .7, .2, 1) .3s both; }
.v-cols__lbl, .v-bars__bar em { animation: bi-fade .4s ease .9s both; }
.v-donut__svg { animation: bi-donut .9s cubic-bezier(.2, .7, .2, 1) .2s both; }
.v-gauge__arc { stroke-dasharray: 100; animation: bi-sweep 1s cubic-bezier(.2, .7, .2, 1) .3s both; }
.v-card b { animation: bi-in .5s cubic-bezier(.2, .7, .2, 1) .2s both; }
.v-table tbody tr { animation: bi-fade .35s ease both; }
@keyframes bi-in { from { opacity: 0; transform: translateY(10px); } to { opacity: 1; transform: none; } }
@keyframes bi-fade { from { opacity: 0; } to { opacity: 1; } }
@keyframes bi-grow-x { from { transform: scaleX(0); } to { transform: scaleX(1); } }
@keyframes bi-grow-y { from { transform: scaleY(0); } to { transform: scaleY(1); } }
@keyframes bi-donut { from { opacity: 0; transform: rotate(-120deg) scale(.7); } to { opacity: 1; transform: none; } }
@keyframes bi-sweep { from { stroke-dashoffset: 100; } to { stroke-dashoffset: 0; } }
@media (prefers-reduced-motion: reduce) { .bi-page *, .bi-page { animation: none !important; } }
.bi-pk-ask { position: fixed; right: 20px; bottom: 50px; z-index: 900; display: grid; gap: 6px; width: 320px; padding: 16px 18px; background: #fff; border-radius: 2px; box-shadow: 0 6.4px 14.4px #00000021, 0 1.2px 3.6px #0000001a; font-size: 13px; color: #252423; animation: bi-in .45s cubic-bezier(.2, .7, .2, 1) .6s both; }
.bi-pk-ask b { font-size: 15px; } .bi-pk-ask span { color: #605E5C; }
.bi-pk-ask div { display: flex; gap: 8px; margin-top: 6px; }
</style>
