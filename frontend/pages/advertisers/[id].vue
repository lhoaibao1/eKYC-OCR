<script setup lang="ts">
import { h } from "vue"
import { NuxtLink } from "#components"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { Building2, ExternalLink, Globe, KeyRound, Mail, MapPin, MessageCircle, Pencil, Phone, Receipt, StickyNote, Trash2, UserRound } from "lucide-vue-next"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"
import { errorMessage } from "~/lib/feedback"
import { statusBadge, statusLabel } from "~/lib/affiliate/present"
import { formatMinor } from "~/lib/format/money"
import { dayKey, formatDay, formatStamp } from "~/lib/format/date"
import { endOfMonth, format, startOfMonth, subDays, subMonths } from "date-fns"
import { toast } from "~/stores/toast"
import { statusTone, toneVar } from "~/lib/mx"

// Advertiser page: a compact header (logo, name, company, AM) and read-only details. Editing happens in a dialog
// opened with "Sửa", so nothing changes by accident.
const orderStatuses = useOrderStatuses()
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type AM = { name: string; role: string; phone: string; email: string; zalo: string }
type Profile = {
  company_name: string; tax_code: string; address: string; website: string
  am_name: string; am_phone: string; am_email: string; am_zalo: string; ams?: AM[]
  logo_url: string; api_url: string; api_pub_id: string; api_auth: string; has_api_key: boolean; api_key_tail: string; note: string
}
const id = computed(() => String(useRoute().params.id))
const { can } = useAccess()
const { locked } = useAdminCatalog()
const manage = computed(() => can("advertisers.manage"))
// Editing is Admin's (useAdminCatalog); managers here still see the API connection and payouts.
const edit = computed(() => manage.value && !locked.value)
const client = useQueryClient()
const route = useRoute()
const tab = ref(String(route.query.tab || "info"))
watch(tab, (t) => { if (route.query.tab !== t) navigateTo({ query: { ...route.query, tab: t } }, { replace: true }) })
const advertiser = useQuery({
  queryKey: computed(() => ["/api/v1/advertisers", id.value]),
  queryFn: () => api<{ data: Record<string, unknown> }>(`/api/v1/advertisers/${id.value}`),
})
const profileQuery = useQuery({
  queryKey: computed(() => ["/api/v1/advertisers", id.value, "profile"]),
  queryFn: () => api<{ data: Profile }>(`/api/v1/advertisers/${id.value}/profile`),
})
const projects = useQuery({ queryKey: ["/api/v1/projects"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/projects") })
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/campaigns") })
const conversions = useQuery({ queryKey: ["/api/v1/conversions"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/conversions") })
const row = computed(() => advertiser.data.value?.data)
const p = computed(() => profileQuery.data.value?.data)
const ownProjects = computed(() => (projects.data.value?.data ?? []).filter((item) => item.advertiser_id === id.value))
const projectIds = computed(() => new Set(ownProjects.value.map((item) => item.id)))
const ownCampaigns = computed(() => (campaigns.data.value?.data ?? []).filter((item) => projectIds.value.has(item.project_id)))
const campaignIds = computed(() => new Set(ownCampaigns.value.map((item) => item.id)))
const ownConversions = computed(() => (conversions.data.value?.data ?? []).filter((item) => campaignIds.value.has(item.campaign_id)))
// The partner's AMs (2–3 people usually); zalo.me link only for a phone number.
const ams = computed<AM[]>(() => p.value?.ams ?? [])
const zaloLink = (z: string) => (/^0\d{9}$/.test(z.replace(/\s/g, "")) ? `https://zalo.me/${z.replace(/\s/g, "")}` : undefined)
const initial = (name: string) => (name || "?").trim().split(/\s+/).slice(-1)[0]!.slice(0, 1).toUpperCase()

// Chuyển đổi (owner, 2026-10-22: "bấm vào chiến dịch/dự án để xem conversion thì lại ra chiến dịch … chưa có bộ
// lọc"): the orders of this advertiser with campaign, project and member, filtered by project, campaign, status,
// dates and text. A project or campaign row opens this tab filtered to it; its own page opens from the ↗ link.
const names = useNetworkNames()
const fQ = ref(""), fProject = ref(String(route.query.project || "")), fCampaign = ref(String(route.query.campaign || "")), fStatus = ref(""), fFrom = ref(""), fTo = ref("")
const projectName = (pid: unknown) => String(ownProjects.value.find((x) => x.id === pid)?.name ?? "—")
const campaignName = (cid: unknown) => String(ownCampaigns.value.find((x) => x.id === cid)?.name ?? "—")
const projectOptions = computed(() => ownProjects.value.map((x) => ({ value: String(x.id), label: String(x.name) })))
const campaignOptions = computed(() => ownCampaigns.value.filter((x) => !fProject.value || x.project_id === fProject.value).map((x) => ({ value: String(x.id), label: String(x.name) })))
watch(fProject, () => { if (fCampaign.value && !campaignOptions.value.some((o) => o.value === fCampaign.value)) fCampaign.value = "" })
function showOrders(kind: "project" | "campaign", value: unknown) {
  if (kind === "project") { fProject.value = String(value); fCampaign.value = "" } else { fCampaign.value = String(value); fProject.value = String(ownCampaigns.value.find((x) => x.id === value)?.project_id ?? "") }
  tab.value = "conversions"
}
// The period of the totals and the orders (owner, 2026-10-22: "không có tháng năm sao biết khi nào"); this month by
// default. It is the same Từ ngày / Đến ngày as the Chuyển đổi tab.
type Period = "month" | "last_month" | "7d" | "30d" | "all" | "custom"
const periods: [Period, string][] = [["month", "Tháng này"], ["last_month", "Tháng trước"], ["7d", "7 ngày"], ["30d", "30 ngày"], ["all", "Tất cả"], ["custom", "Tùy chọn"]]
const ymd = (d: Date) => format(d, "yyyy-MM-dd")
function rangeOf(k: Period): [string, string] {
  const now = new Date()
  switch (k) {
    case "month": return [ymd(startOfMonth(now)), ymd(now)]
    case "last_month": { const m = subMonths(now, 1); return [ymd(startOfMonth(m)), ymd(endOfMonth(m))] }
    case "7d": return [ymd(subDays(now, 6)), ymd(now)]
    case "30d": return [ymd(subDays(now, 29)), ymd(now)]
    default: return ["", ""]
  }
}
const period = ref<Period>("month")
;[fFrom.value, fTo.value] = rangeOf("month")
function pickPeriod(k: Period) {
  period.value = k
  if (k !== "custom") [fFrom.value, fTo.value] = rangeOf(k)
}
watch([fFrom, fTo], ([a, b]) => {
  const match = periods.find(([k]) => k !== "custom" && rangeOf(k)[0] === a && rangeOf(k)[1] === b)
  period.value = match ? match[0] : "custom"
})
const periodLabel = computed(() => (!fFrom.value && !fTo.value ? "Toàn bộ thời gian" : `${fFrom.value ? formatDay(fFrom.value) : "…"} – ${fTo.value ? formatDay(fTo.value) : "nay"}`))
const inPeriod = (v: unknown) => { const d = dayKey(v); return Boolean(d) && (!fFrom.value || d >= fFrom.value) && (!fTo.value || d <= fTo.value) }
const anyPeriod = computed(() => !fFrom.value && !fTo.value)
const periodOrders = computed(() => ownConversions.value.filter((x) => anyPeriod.value || inPeriod(x.created_at)))
// Doanh số = approved orders only, Đã duyệt + Đã giải ngân (owner, 2026-10-23).
const counted = (x: Record<string, unknown>) => ["approved", "paid"].includes(String(x.status)) || ["da_duyet", "da_giai_ngan"].includes(String(x.biz_status ?? ""))
const saleOf = (x: Record<string, unknown>) => (counted(x) ? Number(x.sale_amount) || 0 : 0)
// Doanh số counts on the day the order was approved / disbursed (owner, 2026-10-23: "tính dữ liệu giải ngân theo
// ngày cập nhật" — a VPBank order made 30/9 was disbursed in October): approved_on from the API.
const approvedIn = (x: Record<string, unknown>) => counted(x) && (anyPeriod.value || inPeriod(x.approved_on ?? x.created_at))
const periodApproved = computed(() => ownConversions.value.filter(approvedIn))
const periodSale = computed(() => periodApproved.value.reduce((t, x) => t + saleOf(x), 0))
const filtersOn = computed(() => Boolean(fQ.value || fProject.value || fCampaign.value || fStatus.value || fFrom.value || fTo.value))
function clearFilters() { fQ.value = fProject.value = fCampaign.value = fStatus.value = fFrom.value = fTo.value = "" }
const shownOrders = computed(() => {
  const q = fQ.value.trim().toLowerCase()
  return ownConversions.value.filter((x) => {
    if (fProject.value && x.project_id !== fProject.value) return false
    if (fCampaign.value && x.campaign_id !== fCampaign.value) return false
    if (fStatus.value && String(x.status_key ?? x.status ?? "") !== fStatus.value && String(x.status ?? "") !== fStatus.value) return false
    // In the period: came in then, or (approved) was approved / disbursed then.
    if (!anyPeriod.value && !inPeriod(x.created_at) && !approvedIn(x)) return false
    if (q && ![x.partner_order_id, x.external_order_id, x.id, campaignName(x.campaign_id), names.publisher(x.publisher_id)].join(" ").toLowerCase().includes(q)) return false
    return true
  })
})
const shownSum = computed(() => shownOrders.value.reduce<{ sale: number; commission: number }>((t, x) => approvedIn(x) ? ({ sale: t.sale + saleOf(x), commission: t.commission + (Number(x.publisher_commission) || 0) }) : t, { sale: 0, commission: 0 }))
// Orders and revenue per project / campaign for the two lists.
const tally = computed(() => {
  const by = new Map<string, { n: number; sale: number }>()
  for (const x of periodOrders.value) for (const k of [String(x.project_id), String(x.campaign_id)]) { const t = by.get(k) ?? { n: 0, sale: 0 }; t.n++; by.set(k, t) }
  for (const x of periodApproved.value) for (const k of [String(x.project_id), String(x.campaign_id)]) { const t = by.get(k) ?? { n: 0, sale: 0 }; t.sale += saleOf(x); by.set(k, t) }
  return by
})
const money = (v: unknown) => formatMinor(Number(v) || 0)
const nameLink = (kind: "project" | "campaign", r: Record<string, unknown>, to: string) => h("span", { class: "advp__nm" }, [
  h("button", { type: "button", class: "advp__nm-btn", title: "Xem chuyển đổi", onClick: () => showOrders(kind, r.id) }, String(r.name ?? "")),
  h(NuxtLink, { to, class: "advp__nm-open", title: kind === "project" ? "Mở trang dự án" : "Mở trang chiến dịch" }, () => h(ExternalLink, { size: 13 })),
])
const projectColumns = computed(() => [
  { accessorKey: "name", header: "Chiến dịch", cell: (i: { row: { original: Record<string, unknown> } }) => nameLink("project", i.row.original, projectPath(i.row.original.id, campaigns.data.value?.data)) },
  { id: "camps", header: "Chiến dịch", accessorFn: (r: Record<string, unknown>) => ownCampaigns.value.filter((c) => c.project_id === r.id).length },
  { id: "orders", header: "Đơn", accessorFn: (r: Record<string, unknown>) => tally.value.get(String(r.id))?.n ?? 0 },
  { id: "sale", header: "Doanh số đã duyệt", accessorFn: (r: Record<string, unknown>) => tally.value.get(String(r.id))?.sale ?? 0, cell: (i: { getValue: () => unknown }) => money(i.getValue()) },
  { accessorKey: "status", header: "Trạng thái", cell: (i: { getValue: () => unknown }) => statusBadge(i.getValue()) },
])
const campaignColumns = computed(() => [
  { accessorKey: "name", header: "Chiến dịch", cell: (i: { row: { original: Record<string, unknown> } }) => nameLink("campaign", i.row.original, campaignPath(i.row.original)) },
  { id: "project", header: "Dự án", accessorFn: (r: Record<string, unknown>) => projectName(r.project_id) },
  { id: "orders", header: "Đơn", accessorFn: (r: Record<string, unknown>) => tally.value.get(String(r.id))?.n ?? 0 },
  { id: "sale", header: "Doanh số đã duyệt", accessorFn: (r: Record<string, unknown>) => tally.value.get(String(r.id))?.sale ?? 0, cell: (i: { getValue: () => unknown }) => money(i.getValue()) },
  { accessorKey: "status", header: "Trạng thái", cell: (i: { getValue: () => unknown }) => statusBadge(i.getValue()) },
])
const orderColumns = computed(() => [
  { accessorKey: "created_at", header: "Ngày phát sinh", cell: (i: { getValue: () => unknown }) => formatStamp(i.getValue()) },
  { accessorKey: "updated_at", header: "Ngày cập nhật", cell: (i: { getValue: () => unknown }) => formatStamp(i.getValue()) },
  { accessorKey: "approved_on", header: "Ngày duyệt / GN", cell: (i: { getValue: () => unknown }) => (i.getValue() ? formatStamp(i.getValue()) : "—") },
  { id: "trans", header: "Trans_id", accessorFn: (r: Record<string, unknown>) => r.partner_order_id || r.external_order_id },
  { id: "campaign", header: "Chiến dịch", accessorFn: (r: Record<string, unknown>) => campaignName(r.campaign_id) },
  { id: "project", header: "Dự án", accessorFn: (r: Record<string, unknown>) => projectName(r.project_id) },
  { id: "publisher", header: "Publisher", accessorFn: (r: Record<string, unknown>) => names.publisher(r.publisher_id) },
  { accessorKey: "sale_amount", header: "Giá trị đơn", cell: (i: { getValue: () => unknown }) => money(i.getValue()) },
  { accessorKey: "publisher_commission", header: "Hoa hồng", cell: (i: { getValue: () => unknown }) => money(i.getValue()) },
  ...(manage.value ? [{ accessorKey: "advertiser_payout", header: "Chi trả Advertiser", cell: (i: { getValue: () => unknown }) => money(i.getValue()) }] : []),
  { id: "status", header: "Trạng thái", accessorFn: (r: Record<string, unknown>) => orderStatuses.label(r.biz_status) || r.status, cell: (i: { row: { original: Record<string, unknown> } }) => orderStatuses.badge(i.row.original) },
])
const payout = computed(() => Number(row.value?.advertiser_payout) || 0)
const error = computed(() => (advertiser.error.value instanceof ApiError ? localizeMessage(advertiser.error.value.message) : advertiser.isError.value ? "Không mở được Advertiser." : ""))
const authLabel: Record<string, string> = { "": "Chưa chọn", "query:token": "Trên đường dẫn (?token=)", "query:token_private": "Trên đường dẫn (?token_private=)", "query:api-key": "Trên đường dẫn (?api-key=)", "header:x-api-key": "Header x-api-key", "header:authorization-token": "Authorization: Token", "header:authorization-bearer": "Authorization: Bearer", unknown: "Chưa rõ" }
const dash = (v?: string) => v || "—"
const StatusChip = () => statusBadge(row.value?.status)

// Edit dialog: name/status here, the profile in AdvertiserProfileCard.
const editOpen = ref(false)
const form = reactive({ name: "", status: "active" })
watch(editOpen, (o) => { if (o && row.value) Object.assign(form, { name: String(row.value.name ?? ""), status: String(row.value.status ?? "active") }) })
const busy = ref(false)
async function saveBasics() {
  if (!row.value) return
  busy.value = true
  try {
    await api(`/api/v1/advertisers/${id.value}`, { method: "PUT", body: { name: form.name, status: form.status, integration_status: row.value.integration_status || "unconfigured", connection: row.value.connection ?? {} } })
    await client.invalidateQueries({ queryKey: ["/api/v1/advertisers"] })
    toast({ tone: "success", title: "Đã lưu tên và trạng thái" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    busy.value = false
  }
}
async function remove() {
  if (!(await askConfirm({ kind: "delete", title: `Xóa Advertiser “${row.value?.name}”? Không hoàn tác được.` }))) return
  try {
    await api(`/api/v1/advertisers/${id.value}`, { method: "DELETE" })
    await client.invalidateQueries({ queryKey: ["/api/v1/advertisers"] })
    toast({ tone: "success", title: "Đã xóa Advertiser" })
    await navigateTo("/partner/advertisers")
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  }
}
// Phone (owner, 2026-10-12: no squeezed desktop).
const phone = usePhone()
const advTabs = [["info", "Thông tin"], ["projects", "Dự án"], ["campaigns", "Chiến dịch"], ["conversions", "Đơn"]] as const
</script>
<template>
  <div v-if="phone && row" class="mx-page advm">
    <MxHero :title="String(row.name)" :sub="p?.company_name || 'Chưa có tên công ty'" fallback="/partner/advertisers">
      <template #right><button v-if="edit" type="button" class="mx-hero__btn" @click="editOpen = true"><Pencil :size="16" /> Sửa</button></template>
      <div class="advm-id">
        <span class="advm-logo"><img v-if="p?.logo_url" :src="p.logo_url" alt="" /><b v-else>{{ String(row.name).slice(0, 1) }}</b></span>
        <div class="advm-chips">
          <span>{{ statusLabel(String(row.status)) }}</span>
          <span>{{ row.integration_status === "configured" ? "Đã nối API" : "Chưa nối API" }}</span>
        </div>
      </div>
    </MxHero>
    <section class="mx-card mx-overlap advm-stats">
      <div><b>{{ ownProjects.length }}</b><small>Dự án</small></div>
      <div><b>{{ ownCampaigns.length }}</b><small>Chiến dịch</small></div>
      <div><b>{{ periodOrders.length }}</b><small>Đơn</small></div>
      <div><b>{{ formatMinor(periodSale) }}</b><small>Doanh số</small></div>
      <div class="advm-period">
        <small>{{ periodLabel }}</small>
        <div class="mx-chips"><button v-for="[k, l] in periods.filter(([k]) => k !== 'custom')" :key="k" type="button" class="mx-chip" :aria-pressed="period === k" @click="pickPeriod(k)">{{ l }}</button></div>
      </div>
    </section>
    <div class="mx-body">
      <div class="mx-chips">
        <button v-for="[k, l] in advTabs" :key="k" type="button" class="mx-chip" :aria-pressed="tab === k" @click="tab = k">{{ l }}</button>
      </div>
      <template v-if="tab === 'info'">
        <section class="mx-card">
          <div class="mx-sect"><h2>AM phụ trách</h2></div>
          <template v-for="(a, i) in ams" :key="i">
            <p class="advm-am"><b>{{ a.name || "Chưa có tên" }}</b><small v-if="a.role"> · {{ a.role }}</small></p>
            <a v-if="a.phone" :href="`tel:${a.phone}`" class="mx-row"><span class="mx-row__icon" :style="toneVar('green')"><Phone :size="20" /></span><span class="mx-row__main"><b>{{ a.phone }}</b><small>Gọi điện</small></span></a>
            <a v-if="a.email" :href="`mailto:${a.email}`" class="mx-row"><span class="mx-row__icon" :style="toneVar('blue')"><Mail :size="20" /></span><span class="mx-row__main"><b>{{ a.email }}</b><small>Gửi email</small></span></a>
            <a v-if="a.zalo" :href="zaloLink(a.zalo)" target="_blank" rel="noopener" class="mx-row"><span class="mx-row__icon" :style="toneVar('teal')"><MessageCircle :size="20" /></span><span class="mx-row__main"><b>{{ a.zalo }}</b><small>Zalo / Telegram</small></span></a>
          </template>
          <p v-if="!ams.length" class="mx-note">Chưa có thông tin AM.</p>
        </section>
        <section class="mx-card">
          <div class="mx-sect"><h2>Công ty</h2></div>
          <dl class="mx-dl advm-dl">
            <dt>Tên công ty</dt><dd>{{ dash(p?.company_name) }}</dd>
            <dt>Mã số thuế</dt><dd>{{ dash(p?.tax_code) }}</dd>
            <dt>Địa chỉ</dt><dd>{{ dash(p?.address) }}</dd>
            <dt>Website</dt><dd><a v-if="p?.website" :href="p.website" target="_blank" rel="noopener">{{ p.website.replace(/^https?:\/\//, "") }}</a><template v-else>—</template></dd>
          </dl>
        </section>
        <section v-if="manage" class="mx-card">
          <div class="mx-sect"><h2>Kết nối API</h2></div>
          <dl class="mx-dl advm-dl">
            <dt>Trạng thái</dt><dd>{{ row.integration_status === "configured" ? "Đã cấu hình" : "Chưa cấu hình" }}</dd>
            <dt>Endpoint</dt><dd>{{ p?.api_url || "—" }}</dd>
            <dt>Pub ID</dt><dd>{{ p?.api_pub_id || "—" }}</dd>
            <dt>Xác thực</dt><dd>{{ authLabel[p?.api_auth ?? ""] ?? p?.api_auth }}</dd>
            <dt>API key</dt><dd>{{ p?.has_api_key ? `••••${p.api_key_tail}` : "Chưa có" }}</dd>
          </dl>
        </section>
        <section v-if="p?.note" class="mx-card"><div class="mx-sect"><h2>Ghi chú</h2></div><p class="mx-note advm-note">{{ p.note }}</p></section>
        <section class="mx-card"><div class="mx-sect"><h2>Chi trả</h2></div><p class="mx-note advm-note">Hoa hồng đối tác ghi nhận trên toàn bộ đơn (gồm chờ xử lý, chờ đối soát và từ chối): <b>{{ formatMinor(payout) }}</b></p></section>
        <button v-if="edit" type="button" class="mx-btn mx-btn--danger" @click="remove"><Trash2 :size="18" /> Xóa Advertiser</button>
      </template>
      <section v-else-if="tab === 'projects'" class="mx-card">
        <button v-for="x in ownProjects" :key="String(x.id)" type="button" class="mx-row advm-rowbtn" @click="showOrders('project', x.id)">
          <span class="mx-row__main"><b>{{ x.name }}</b><small>{{ tally.get(String(x.id))?.n ?? 0 }} đơn · {{ formatMinor(tally.get(String(x.id))?.sale ?? 0) }}</small></span>
          <span class="mx-pill" :style="toneVar(x.status === 'active' ? 'green' : 'red')">{{ statusLabel(String(x.status)) }}</span>
        </button>
        <p v-if="!ownProjects.length" class="mx-note">Advertiser này chưa có dự án.</p>
      </section>
      <section v-else-if="tab === 'campaigns'" class="mx-card">
        <button v-for="x in ownCampaigns" :key="String(x.id)" type="button" class="mx-row advm-rowbtn" @click="showOrders('campaign', x.id)">
          <span class="mx-row__main"><b>{{ x.name }}</b><small>{{ projectName(x.project_id) }} · {{ tally.get(String(x.id))?.n ?? 0 }} đơn</small></span>
          <span class="mx-pill" :style="toneVar(x.status === 'active' ? 'green' : 'red')">{{ statusLabel(String(x.status)) }}</span>
        </button>
        <p v-if="!ownCampaigns.length" class="mx-note">Chưa có chiến dịch.</p>
      </section>
      <section v-else class="mx-card">
        <div class="advm-filters">
          <Select v-model="fProject" :options="projectOptions" placeholder="Tất cả dự án" />
          <Select v-model="fCampaign" :options="campaignOptions" placeholder="Tất cả chiến dịch" />
          <Select v-model="fStatus" :options="orderStatuses.filterOptions.value" placeholder="Tất cả trạng thái" />
          <p class="mx-note">{{ shownOrders.length }} đơn · {{ formatMinor(shownSum.sale) }}<button v-if="filtersOn" type="button" class="advm-clear" @click="clearFilters">Xóa lọc</button></p>
        </div>
        <div v-for="x in shownOrders.slice(0, 100)" :key="String(x.id)" class="mx-row">
          <span class="mx-row__main"><b>#{{ x.partner_order_id || x.external_order_id }}</b><small>{{ campaignName(x.campaign_id) }} · {{ names.publisher(x.publisher_id) }}</small><small>{{ x.created_at ? new Date(String(x.created_at)).toLocaleString("vi-VN") : "" }}</small></span>
          <span class="mx-row__end"><span class="mx-money">{{ formatMinor(Number(x.sale_amount) || 0) }}</span><span class="mx-pill" :style="toneVar(statusTone(String(x.status === 'paid' ? 'approved' : x.status)))">{{ orderStatuses.label(x.biz_status) || statusLabel(String(x.status)) }}</span></span>
        </div>
        <p v-if="!shownOrders.length" class="mx-note">{{ filtersOn ? "Không có đơn khớp bộ lọc." : "Chưa có đơn đi qua chiến dịch của Advertiser này." }}</p>
      </section>
    </div>
    <FormDialog v-if="edit" v-model:open="editOpen" :title="`Sửa ${row.name}`" description="Tên, trạng thái, thông tin công ty, AM và kết nối API.">
      <div class="advp__edit">
        <section class="nova-card advp__box">
          <div class="advp__basics">
            <Field label="Tên Advertiser"><Input v-model="form.name" /></Field>
            <Field label="Trạng thái"><Select v-model="form.status" :options="[{ value: 'active', label: 'Đang hoạt động' }, { value: 'disabled', label: 'Tạm ngưng' }]" placeholder="" /></Field>
          </div>
          <div><Button type="button" variant="outline" :disabled="busy || !form.name.trim()" @click="saveBasics">Lưu tên & trạng thái</Button></div>
        </section>
        <AdvertiserProfileCard :id="id" />
      </div>
    </FormDialog>
  </div>
  <div v-else class="advp">
    <NuxtLink to="/partner/advertisers" class="advp__back">← Advertiser</NuxtLink>
    <AdminManagedNote v-if="locked && manage" what="Advertiser" />
    <ErrorState v-if="error" :title="error" body="Không hiển thị Advertiser thay thế." />
    <LoadingState v-else-if="advertiser.isPending.value" />
    <template v-else-if="row">
      <section class="advp__hero">
        <div class="advp__band">
          <div v-if="edit" class="advp__acts">
            <button type="button" class="advp__btn" @click="editOpen = true"><Pencil :size="15" /> Sửa</button>
            <button type="button" class="advp__btn advp__btn--del" :title="ownProjects.length ? 'Còn dự án — chuyển sang Tạm ngưng thay vì xóa' : 'Xóa Advertiser'" @click="remove"><Trash2 :size="15" /></button>
          </div>
        </div>
        <div class="advp__head">
          <span class="advp__logo"><img v-if="p?.logo_url" :src="p.logo_url" alt="" /><b v-else>{{ String(row.name).slice(0, 1) }}</b></span>
          <div class="advp__id">
            <h1>{{ row.name }}</h1>
            <p class="advp__company"><Building2 :size="14" /> {{ p?.company_name || "Chưa có tên công ty" }}</p>
            <div class="advp__chips">
              <StatusChip />
              <span class="advp__pill" :class="row.integration_status === 'configured' ? 'is-ok' : 'is-off'"><i /> {{ row.integration_status === "configured" ? "Đã nối API" : "Chưa nối API" }}</span>
              <a v-if="p?.website" :href="p.website" target="_blank" rel="noopener" class="advp__pill advp__pill--link"><Globe :size="13" /> {{ p.website.replace(/^https?:\/\//, "").replace(/\/$/, "") }}</a>
            </div>
          </div>
        </div>
        <div class="advp__stats">
          <div><b>{{ ownProjects.length }}</b><span>Dự án</span></div>
          <div><b>{{ ownCampaigns.length }}</b><span>Chiến dịch</span></div>
          <div><b>{{ periodOrders.length }}</b><span>Đơn · {{ periodLabel }}</span></div>
          <div><b>{{ formatMinor(periodSale) }}</b><span>Doanh số đã duyệt · {{ periodLabel }}</span></div>
        </div>
        <div class="advp__period">
          <span class="advp__period-label">Thời gian</span>
          <button v-for="[k, l] in periods" :key="k" type="button" :aria-pressed="period === k" @click="pickPeriod(k)">{{ l }}</button>
          <template v-if="period === 'custom'">
            <div class="advp__range"><DateRangePicker v-model:from="fFrom" v-model:to="fTo" /></div>
          </template>
        </div>
      </section>

      <Tabs v-model="tab">
        <TabsList class="flex h-auto flex-wrap">
          <TabsTrigger value="info">Thông tin</TabsTrigger>
          <TabsTrigger value="projects">Dự án</TabsTrigger>
          <TabsTrigger value="campaigns">Chiến dịch</TabsTrigger>
          <TabsTrigger value="conversions">Chuyển đổi</TabsTrigger>
          <TabsTrigger value="payout">Chi trả</TabsTrigger>
        </TabsList>
        <TabsContent value="info" class="mt-4">
          <div class="advp__info">
            <div class="advp__col">
              <section class="advp__card">
                <h3>AM phụ trách · {{ ams.length }}</h3>
                <div v-for="(a, i) in ams" :key="i" class="advp__am">
                  <span class="advp__avatar">{{ initial(a.name) }}</span>
                  <div class="advp__am-id">
                    <b>{{ a.name || "Chưa có tên" }}</b>
                    <small>{{ a.role || `AM phía ${row.name}` }}</small>
                    <small class="advp__am-line">{{ [a.phone, a.email, a.zalo && a.zalo !== a.phone ? `Zalo ${a.zalo}` : ""].filter(Boolean).join(" · ") }}</small>
                  </div>
                  <div class="advp__am-acts">
                    <a v-if="a.phone" :href="`tel:${a.phone}`" class="advp__round" title="Gọi"><Phone :size="16" /></a>
                    <a v-if="a.email" :href="`mailto:${a.email}`" class="advp__round" title="Gửi email"><Mail :size="16" /></a>
                    <a v-if="a.zalo && zaloLink(a.zalo)" :href="zaloLink(a.zalo)" target="_blank" rel="noopener" class="advp__round" title="Nhắn Zalo"><MessageCircle :size="16" /></a>
                  </div>
                </div>
                <p v-if="!ams.length" class="advp__empty">Chưa có thông tin AM. <button v-if="edit" type="button" @click="editOpen = true">Thêm ngay</button></p>
              </section>
              <section class="advp__card">
                <h3>Công ty</h3>
                <ul class="advp__rows">
                  <li><span class="advp__ic"><Building2 :size="15" /></span><div><small>Tên công ty</small><span :class="{ 'advp__none': !p?.company_name }">{{ p?.company_name || "Chưa có" }}</span></div></li>
                  <li><span class="advp__ic"><Receipt :size="15" /></span><div><small>Mã số thuế</small><span :class="{ 'advp__none': !p?.tax_code }">{{ p?.tax_code || "Chưa có" }}</span></div></li>
                  <li><span class="advp__ic"><MapPin :size="15" /></span><div><small>Địa chỉ</small><span :class="{ 'advp__none': !p?.address }">{{ p?.address || "Chưa có" }}</span></div></li>
                  <li><span class="advp__ic"><Globe :size="15" /></span><div><small>Website</small><a v-if="p?.website" :href="p.website" target="_blank" rel="noopener">{{ p.website }} <ExternalLink :size="12" /></a><span v-else class="advp__none">Chưa có</span></div></li>
                </ul>
              </section>
            </div>
            <div class="advp__col">
              <section v-if="manage" class="advp__card">
                <h3>Kết nối API</h3>
                <p class="advp__conn" :class="row.integration_status === 'configured' ? 'is-ok' : 'is-off'"><i /> {{ row.integration_status === "configured" ? "Đã cấu hình — sẵn sàng đồng bộ" : "Chưa cấu hình" }}</p>
                <dl class="advp__code">
                  <dt>Endpoint</dt><dd>{{ p?.api_url || "—" }}</dd>
                  <dt>Pub ID</dt><dd>{{ p?.api_pub_id || "—" }}</dd>
                  <dt>Xác thực</dt><dd>{{ authLabel[p?.api_auth ?? ""] ?? p?.api_auth }}</dd>
                  <dt>API key</dt><dd>{{ p?.has_api_key ? `••••••••${p.api_key_tail}` : "Chưa có" }}</dd>
                </dl>
              </section>
              <section v-if="p?.note" class="advp__card advp__card--note">
                <h3><StickyNote :size="15" /> Ghi chú</h3>
                <p>{{ p.note }}</p>
              </section>
            </div>
          </div>
        </TabsContent>
        <TabsContent value="projects" class="mt-4">
          <p class="advp__hint">Bấm tên dự án để xem chuyển đổi của dự án đó; biểu tượng ↗ mở trang dự án.</p>
          <DataTable :rows="ownProjects" :columns="projectColumns as never" empty-title="Chưa có dự án" empty-body="Advertiser này chưa có dự án." />
        </TabsContent>
        <TabsContent value="campaigns" class="mt-4">
          <p class="advp__hint">Bấm tên chiến dịch để xem chuyển đổi của chiến dịch đó; biểu tượng ↗ mở trang chiến dịch.</p>
          <DataTable :rows="ownCampaigns" :columns="campaignColumns as never" empty-title="Chưa có chiến dịch" empty-body="Chưa có chiến dịch trên dự án của Advertiser này." />
        </TabsContent>
        <TabsContent value="conversions" class="mt-4">
          <div class="nova-toolbar advp__filters">
            <Field label="Tìm kiếm"><Input v-model="fQ" placeholder="Mã đơn, chiến dịch, publisher" /></Field>
            <Field label="Dự án"><Select v-model="fProject" :options="projectOptions" placeholder="Tất cả dự án" /></Field>
            <Field label="Chiến dịch"><Select v-model="fCampaign" :options="campaignOptions" placeholder="Tất cả chiến dịch" /></Field>
            <Field label="Trạng thái"><Select v-model="fStatus" :options="orderStatuses.filterOptions.value" placeholder="Tất cả trạng thái" /></Field>
            <Field label="Khoảng ngày"><DateRangePicker v-model:from="fFrom" v-model:to="fTo" /></Field>
            <Button v-if="filtersOn" type="button" variant="outline" class="advp__clear" @click="clearFilters">Xóa lọc</Button>
          </div>
          <p class="advp__sum"><b>{{ shownOrders.length }}</b> đơn · doanh số (đã duyệt) <b>{{ formatMinor(shownSum.sale) }}</b> · hoa hồng <b>{{ formatMinor(shownSum.commission) }}</b></p>
          <DataTable :rows="shownOrders" :columns="orderColumns as never" :export-name="`Chuyển đổi - ${row.name}`" nowrap empty-title="Không có chuyển đổi" :empty-body="filtersOn ? 'Không có đơn khớp bộ lọc.' : 'Chưa có chuyển đổi đi qua chiến dịch của Advertiser này.'" />
        </TabsContent>
        <TabsContent value="payout" class="mt-4">
          <Card class="p-4 text-sm">Hoa hồng đối tác ghi nhận trên toàn bộ đơn trong phạm vi của bạn (gồm cả chờ xử lý, chờ đối soát và từ chối): {{ formatMinor(payout) }}.</Card>
        </TabsContent>
      </Tabs>

      <FormDialog v-if="edit" v-model:open="editOpen" :title="`Sửa ${row.name}`" description="Tên, trạng thái, thông tin công ty, AM và kết nối API." size="lg">
        <div class="advp__edit">
          <section class="nova-card advp__box">
            <div class="advp__basics">
              <Field label="Tên Advertiser"><Input v-model="form.name" /></Field>
              <Field label="Trạng thái"><Select v-model="form.status" :options="[{ value: 'active', label: 'Đang hoạt động' }, { value: 'disabled', label: 'Tạm ngưng' }]" placeholder="" /></Field>
            </div>
            <div><Button type="button" variant="outline" :disabled="busy || !form.name.trim()" @click="saveBasics">Lưu tên & trạng thái</Button></div>
          </section>
          <AdvertiserProfileCard :id="id" />
        </div>
      </FormDialog>
    </template>
  </div>
</template>
<style scoped>
.advm-id { display: flex; align-items: center; gap: 12px; margin-top: 12px; }
.advm-logo { width: 56px; height: 56px; flex-shrink: 0; border-radius: 16px; background: #fff; display: grid; place-items: center; padding: 6px; }
.advm-logo img { max-width: 100%; max-height: 100%; object-fit: contain; }
.advm-logo b { font-size: 24px; font-weight: 900; color: var(--mx-violet); }
.advm-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.advm-chips span { height: 24px; padding: 0 10px; border-radius: 8px; background: rgba(255, 255, 255, .2); font-size: 12px; font-weight: 700; display: inline-flex; align-items: center; }
.advm-stats { display: grid; grid-template-columns: 1fr 1fr; gap: 14px; }
.advm-stats div { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
.advm-stats b { font-size: 17px; font-weight: 800; overflow: hidden; text-overflow: ellipsis; }
.advm-stats small { font-size: 12px; color: var(--mx-muted); }
.advm-am { margin: 10px 0 0; font-size: 15px; }
.advm-dl { margin-top: 10px; }
.advm-dl dd { word-break: normal; overflow-wrap: anywhere; }
.advm-dl a { color: var(--mx-violet); }
.advm-note { margin-top: 8px; font-size: 13.5px; }
/* One column that never grows past the screen: a wide table scrolls inside itself (owner, 2026-10-23: the page ran
   off the right edge and could not be moved). */
.advp { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; min-width: 0; }
.advp :deep([role="tabpanel"]), .advp > * { min-width: 0; max-width: 100%; }
.advp :deep(svg) { display: inline-block !important; vertical-align: -2px; flex: none; }
.advp__back { justify-self: start; color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.advp__back:hover { color: var(--hub-accent, #6d4aff); }

/* hero */
.advp__hero { position: relative; overflow: hidden; border: 1px solid var(--color-border-default); border-radius: 24px; background: var(--color-neutral-primary, #fff); box-shadow: 0 12px 32px -24px rgba(30, 20, 80, .35); }
.advp__band { position: relative; height: 96px; background:
  radial-gradient(circle at 1px 1px, color-mix(in srgb, var(--hub-accent, #6d4aff) 22%, transparent) 1px, transparent 0) 0 0 / 14px 14px,
  linear-gradient(120deg, color-mix(in srgb, var(--hub-accent, #6d4aff) 26%, transparent), color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent) 70%); }
.advp__acts { position: absolute; top: 14px; right: 16px; display: flex; gap: 8px; }
.advp__btn { display: inline-flex; align-items: center; gap: 6px; height: 36px; padding: 0 14px; border: 1px solid rgba(255, 255, 255, .7); border-radius: 999px; background: rgba(255, 255, 255, .85); color: #1f1640; font: inherit; font-size: .88rem; font-weight: 600; cursor: pointer; backdrop-filter: none; transition: background .15s, transform .15s; }
.advp__btn:hover { background: #fff; transform: translateY(-1px); }
.advp__btn--del { width: 36px; padding: 0; justify-content: center; color: #dc2626; }
.advp__head { display: flex; align-items: flex-end; gap: 18px; padding: 0 24px; margin-top: -48px; flex-wrap: wrap; }
.advp__logo { position: relative; display: grid; place-items: center; flex: none; width: 104px; height: 104px; padding: 12px; border-radius: 26px; background: #fff; border: 1px solid var(--color-border-default); box-shadow: 0 10px 24px -12px rgba(30, 20, 80, .35); }
.advp__logo img { max-width: 100%; max-height: 100%; object-fit: contain; }
.advp__logo b { font-size: 2.4rem; font-weight: 800; color: var(--hub-accent, #6d4aff); }
.advp__id { flex: 1; min-width: 220px; display: grid; gap: 6px; padding: 58px 0 4px; }
.advp__id h1 { margin: 0; font-size: 1.6rem; font-weight: 750; line-height: 1.15; color: inherit; letter-spacing: -.01em; }
.advp__company { display: flex; align-items: center; gap: 6px; margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .92rem; }
.advp__chips { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.advp__pill { display: inline-flex; align-items: center; gap: 6px; height: 26px; padding: 0 11px; border-radius: 999px; font-size: .78rem; font-weight: 600; background: color-mix(in srgb, currentColor 7%, transparent); color: inherit; text-decoration: none; }
.advp__pill i, .advp__conn i { width: 7px; height: 7px; border-radius: 50%; background: currentColor; }
.advp__pill.is-ok, .advp__conn.is-ok { color: #15803d; background: rgba(22, 163, 74, .1); }
.advp__pill.is-off, .advp__conn.is-off { color: #b45309; background: rgba(217, 119, 6, .1); }
.advp__pill--link { font-weight: 500; }
.advp__pill--link:hover { color: var(--hub-accent, #6d4aff); }
.advp__period { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin: -6px 24px 20px; }
.advp__period-label { margin-right: 4px; font-size: .8rem; font-weight: 600; color: var(--hub-muted, var(--color-body-subtle)); }
.advp__period button { height: 32px; padding: 0 12px; border-radius: 999px; border: 1px solid var(--color-border-default); background: transparent; color: inherit; font: inherit; font-size: .84rem; font-weight: 600; cursor: pointer; }
.advp__period button[aria-pressed="true"] { border-color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); color: var(--hub-accent, #6d4aff); }
.advp__date { width: 160px; }
.advm-period { grid-column: 1 / -1; display: grid; gap: 6px; }
.advm-period small { font-size: 12px; color: var(--mx-muted); }
.advp__stats { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); margin: 18px 24px 20px; border: 1px solid var(--color-border-default); border-radius: 16px; overflow: hidden; }
.advp__stats div { display: grid; gap: 2px; padding: 12px 16px; }
.advp__stats div + div { border-left: 1px solid var(--color-border-default); }
.advp__stats b { font-size: 1.25rem; font-weight: 700; font-variant-numeric: tabular-nums; }
.advp__stats span { font-size: .78rem; color: var(--hub-muted, var(--color-body-subtle)); }

/* info */
.advp__info { display: grid; grid-template-columns: minmax(0, 1.5fr) minmax(0, 1fr); gap: 16px; align-items: start; }
.advp__col { display: grid; gap: 16px; }
.advp__card { display: grid; gap: 14px; padding: 20px; border: 1px solid var(--color-border-default); border-radius: 20px; background: var(--color-neutral-primary, #fff); }
.advp__card h3 { display: flex; align-items: center; gap: 8px; margin: 0; font-size: .8rem; font-weight: 700; letter-spacing: .06em; text-transform: uppercase; color: var(--hub-muted, var(--color-body-subtle)); }
.advp__am { display: flex; align-items: center; gap: 14px; }
.advp__am + .advp__am { padding-top: 12px; border-top: 1px solid var(--color-border-default); }
.advp__am-line { font-size: .8rem; overflow-wrap: anywhere; }
.advp__hint { margin: 0 0 8px; font-size: .84rem; color: var(--hub-muted, var(--color-body-subtle)); }
.advp__filters { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)) auto; gap: 10px; align-items: end; margin-bottom: 8px; }
.advp__clear { height: 40px; }
.advp__sum { margin: 0 0 8px; font-size: .88rem; color: var(--hub-muted, var(--color-body-subtle)); }
.advp__sum b { color: var(--hub-text, inherit); }
:deep(.advp__nm) { display: inline-flex; align-items: center; gap: 6px; }
:deep(.advp__nm-btn) { padding: 0; border: 0; background: none; color: var(--hub-accent, #6d4aff); font: inherit; font-weight: 600; cursor: pointer; text-align: left; }
:deep(.advp__nm-btn:hover) { text-decoration: underline; }
:deep(.advp__nm-open) { display: inline-grid; place-items: center; width: 24px; height: 24px; border-radius: 6px; color: var(--hub-muted, #6b7280); }
:deep(.advp__nm-open:hover) { color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 8%, transparent); }
.advm-rowbtn { width: 100%; border: 0; background: none; font: inherit; color: inherit; text-align: left; cursor: pointer; }
.advm-filters { display: grid; gap: 8px; margin-bottom: 6px; }
.advm-clear { margin-left: 8px; padding: 0; border: 0; background: none; color: var(--mx-violet); font: inherit; font-weight: 700; }
.advp__avatar { display: grid; place-items: center; flex: none; width: 52px; height: 52px; border-radius: 50%; font-size: 1.25rem; font-weight: 700; color: #fff; background: linear-gradient(135deg, var(--hub-accent, #6d4aff), color-mix(in srgb, var(--hub-accent, #6d4aff) 55%, #ec4899)); }
.advp__am-id { flex: 1; min-width: 0; display: grid; gap: 2px; }
.advp__am-id b { font-size: 1.05rem; }
.advp__am-id small { color: var(--hub-muted, var(--color-body-subtle)); }
.advp__am-acts { display: flex; gap: 8px; }
.advp__round { display: grid; place-items: center; width: 40px; height: 40px; border-radius: 50%; color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); transition: background .15s, transform .15s; }
.advp__round:hover { background: color-mix(in srgb, var(--hub-accent, #6d4aff) 18%, transparent); transform: translateY(-1px); }
.advp__rows { list-style: none; margin: 0; padding: 0; display: grid; gap: 4px; }
.advp__rows li { display: flex; align-items: center; gap: 12px; padding: 8px 6px; border-radius: 12px; }
.advp__rows li:hover { background: color-mix(in srgb, currentColor 3%, transparent); }
.advp__rows li > div { display: grid; gap: 1px; min-width: 0; }
.advp__rows small { font-size: .74rem; color: var(--hub-muted, var(--color-body-subtle)); }
.advp__rows span, .advp__rows a { font-size: .92rem; overflow-wrap: anywhere; }
.advp__rows a { color: var(--hub-accent, #6d4aff); text-decoration: none; }
.advp__ic { display: grid; place-items: center; flex: none; width: 34px; height: 34px; border-radius: 10px; color: var(--hub-accent, #6d4aff); background: color-mix(in srgb, var(--hub-accent, #6d4aff) 9%, transparent); }
.advp__none { color: var(--hub-muted, #9ca3af); font-style: italic; }
.advp__empty { margin: 0; color: var(--hub-muted, var(--color-body-subtle)); font-size: .9rem; }
.advp__empty button { border: 0; padding: 0; background: none; color: var(--hub-accent, #6d4aff); font: inherit; cursor: pointer; text-decoration: underline; }
.advp__conn { display: inline-flex; align-items: center; gap: 8px; justify-self: start; margin: 0; padding: 6px 12px; border-radius: 999px; font-size: .84rem; font-weight: 600; }
.advp__code { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 10px 14px; margin: 0; padding: 14px 16px; border-radius: 14px; background: color-mix(in srgb, currentColor 4%, transparent); font-size: .86rem; }
.advp__code dt { color: var(--hub-muted, var(--color-body-subtle)); }
.advp__code dd { margin: 0; font-family: ui-monospace, SFMono-Regular, monospace; font-size: .82rem; overflow-wrap: anywhere; }
.advp__card--note p { margin: 0; white-space: pre-wrap; line-height: 1.55; }
.advp__edit { display: grid; gap: 14px; }
.advp__box { display: grid; gap: 10px; }
.advp__basics { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
@media (max-width: 1200px) { .advp__filters { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
@media (max-width: 900px) { .advp__info { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 640px) {
  .advp__stats { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .advp__stats div:nth-child(3) { border-left: 0; }
  .advp__stats div:nth-child(n + 3) { border-top: 1px solid var(--color-border-default); }
  .advp__head { padding: 0 16px; }
  .advp__basics { grid-template-columns: minmax(0, 1fr); }
}
.advp__range { width: 260px; max-width: 100%; }
</style>
