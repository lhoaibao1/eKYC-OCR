<script setup lang="ts">
const ember = useEmberDock()
import { artColors } from "~/lib/aurora"
import { Download } from "lucide-vue-next"
import { ChevronDown, ChevronUp } from "lucide"
import "~/assets/offer-catalog.css"
import { cardTags, effectChoices, highlightChoices } from "~/lib/affiliate/catalogTags"
import CampaignTags from "~/components/campaign/CampaignTags.vue"
import CardEffect from "~/components/campaign/CardEffect.vue"
import { normalizeImage } from "~/lib/image/normalize"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { CalendarDays, Link2, Settings2, ChevronLeft, ChevronRight, Star, ImageOff, Info, Pencil, Plus, Tag, Trash2, Upload, UserRound, Zap } from "lucide-vue-next"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"
import { errorMessage } from "~/lib/feedback"
import { formatMinor } from "~/lib/format/money"
import { vMoney } from "~/lib/biMoney"
import { blankOffer, formatCount, rateChannels, rateDraft, rateRange, rateValue, referralTableErrors, toRate, type RateDraft, type OfferRate, sameCategory, offerPayout, offerPeriod, offerSections, type Industry, type OfferContent, type OfferStats } from "~/lib/affiliate/offer"
import CampaignComments from "~/components/campaign/CampaignComments.vue"
import CampaignManage from "~/components/campaign/CampaignManage.vue"
import { manageTabs } from "~/lib/affiliate/campaignTabs"
import RichEditor from "~/components/campaign/RichEditor.vue"
import { plainToHtml } from "~/lib/richText"

import { toast } from "~/stores/toast"
import { ChevronDown as ChevronDownIcon } from "lucide-vue-next"
import { coverColors, initials, toneVar } from "~/lib/mx"
import { goBack } from "~/composables/useAppBack"
import { shrinkImage } from "~/lib/image/shrink"
import { membershipStatuses } from "~/lib/options"

const openSections = ref<Record<string, boolean>>({})

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
// Phone screen (approved concept H2, 2026-10-09): cover on top, a card over it, the commission in gold, stats,
// my rates, the policies, and a sticky bar with the one action that applies (register / waiting / make a link).
const phone = usePhone()
const route = useRoute()
const client = useQueryClient()
const { can } = useAccess()
const param = computed(() => String(route.params.id))
// Opened by the campaign's code (/campaigns/TINVAY) or, from old links, by its system id.
const code = useCampaignCode(param)
const id = computed(() => (code.byCode.value ? String(code.found.value?.id ?? "") : param.value))
const campaignKey = computed(() => ["/api/v1/campaigns", id.value])
const campaign = useQuery({
  queryKey: campaignKey,
  enabled: computed(() => Boolean(id.value)),
  queryFn: () => api<{ data: Record<string, unknown> }>(`/api/v1/campaigns/${id.value}`),
})
const projects = useQuery({
  queryKey: ["/api/v1/projects"],
  queryFn: () => api<{ data: { id: string; name: string; advertiser_id: string }[] }>("/api/v1/projects"),
})
const advertisers = useQuery({
  queryKey: ["/api/v1/advertisers"],
  queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/advertisers"),
})
const row = computed(() => campaign.data.value?.data)
// An old address with the system id becomes the code address.
watch(row, (r) => {
  if (r?.slug && !code.byCode.value) navigateTo({ path: campaignPath(r), query: route.query, hash: route.hash }, { replace: true })
})
const offer = computed<OfferContent>(() => ({ ...blankOffer(), ...((row.value?.offer as OfferContent | undefined) ?? {}) }))
// The tags and effect the admin chose for this campaign show here too, not only on its card in the list.
const marks = computed(() => cardTags({ offer: offer.value }))
const stats = computed(() => row.value?.stats as OfferStats | undefined)
// Similar campaigns for the side column: same industry first, then the busiest, then the newest.
type ListRow = Record<string, unknown> & { id?: string; name?: string; participants?: number; created_at?: string; rating?: { avg: number; count: number }; offer?: { banner_url?: string; thumb_url?: string; category?: string; commission_rates?: OfferRate[]; referral?: boolean } }
const allCampaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: ListRow[] }>("/api/v1/campaigns") })
const similar = computed(() => {
  const mine = String((offer.value as { category?: string }).category || "")
  return (allCampaigns.data.value?.data ?? [])
    .filter((c) => String(c.id) !== id.value && c.status !== "archived")
    .map((c) => ({ c, same: mine && sameCategory(String(c.offer?.category || ""), mine) ? 1 : 0 }))
    .sort((a, b) => b.same - a.same || (Number(b.c.participants) || 0) - (Number(a.c.participants) || 0) || String(b.c.created_at ?? "").localeCompare(String(a.c.created_at ?? "")))
    .slice(0, 5)
    .map((x) => x.c)
})
const project = computed(() => projects.data.value?.data.find((item) => item.id === row.value?.project_id))
const advertiserName = computed(() => advertisers.data.value?.data.find((item) => item.id === project.value?.advertiser_id)?.name || "")
const payout = computed(() => offerPayout(row.value?.commission))
// Headline: the levels typed on this page when there are any, else the campaign's configured payout.
const myRates = useMyRates()
const headline = computed(() => myRates.headline(row.value?.id, row.value?.commission, offer.value.commission_rates))
const period = computed(() => (row.value ? offerPeriod(row.value) : ""))
const manage = computed(() => can("campaigns.manage"))
const { locked } = useAdminCatalog()
// Pictures and content are Admin's (useAdminCatalog): managers here still see the settings tabs and approve members.
const edit = computed(() => manage.value && !locked.value)
// Dự án gộp vào đây (owner, 2026-10-27): a manager sees the campaign's configuration as tabs next to its offer page.
const pageTabs = [{ key: "info", label: "Thông tin chiến dịch" }, ...manageTabs]
const wantTab = route.query.tab === "sync" || route.query.tab === "macros" ? "config" : route.query.tab
const mtab = ref(typeof wantTab === "string" && pageTabs.some((t) => t.key === wantTab) ? wantTab : "info")
watch(mtab, (t) => navigateTo({ query: { ...route.query, tab: t === "info" ? undefined : t } }, { replace: true }))
// Register before making links (owner, 2026-09-30): an open campaign accepts at once, one needing approval waits
// for an admin. Admins (who make links for others) keep the link button.
const join = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", id.value, "join"]),
  enabled: computed(() => Boolean(id.value)),
  queryFn: () => api<{ data: { status: string; eligibility: string; has_publisher: boolean; open?: boolean } }>(`/api/v1/campaigns/${id.value}/join`),
})
// A paused, not yet started or ended campaign takes no registrations and no new links (owner, 2026-10-07).
const closed = computed(() => join.data.value?.data.open === false)
const joinStatus = computed(() => join.data.value?.data.status ?? "")
const canLink = computed(() => manage.value || joinStatus.value === "approved")
const joinLabel = computed(() => ({ pending: "Đã đăng ký · chờ duyệt", rejected: "Không được duyệt", disabled: "Đã tạm dừng", invited: "Được mời · chờ xác nhận" } as Record<string, string>)[joinStatus.value] ?? joinStatus.value)
const joining = ref(false)
async function doJoin() {
  joining.value = true
  try {
    const res = await api<{ data: { status: string; eligibility: string; has_publisher: boolean } }>(`/api/v1/campaigns/${id.value}/join`, { method: "POST", body: {} })
    client.setQueryData(["/api/v1/campaigns", id.value, "join"], res)
    toast({ tone: "success", title: res.data.status === "approved" ? "Đã tham gia chiến dịch — tạo link được rồi" : "Đã đăng ký, chờ quản trị viên duyệt" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đăng ký được") })
  } finally {
    joining.value = false
  }
}
const linkTo = computed(() => `/tracking?campaign=${id.value}`)
const error = computed(() => (code.query.isError.value ? `Không có chiến dịch mã “${param.value}”.` : campaign.error.value instanceof ApiError ? localizeMessage(campaign.error.value.message) : campaign.isError.value ? "Không mở được chiến dịch." : ""))

const pct = new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 2 })
const cvr = computed(() => (stats.value?.cvr == null ? "" : `${pct.format(stats.value.cvr * 100)} %`))
const epc = computed(() => (stats.value?.epc_minor == null ? "" : formatMinor(Math.round(stats.value.epc_minor))))
const approval = computed(() => (stats.value?.approval_rate == null ? "" : `${pct.format(stats.value.approval_rate * 100)} %`))

// No levels entered yet: show the one payout the system really applies, not an invented breakdown.
const rates = computed(() => myRates.ratesFor(row.value?.id, offer.value.commission_rates))
const showChannel = computed(() => rates.value.some((r) => r.channel))
const showNote = computed(() => rates.value.some((r) => r.note))
// Mời CTV (owner, 2026-11-07): the campaign's rows are tiers by the invitee's first disbursed order value.
const referral = computed(() => offer.value.referral === true)
const channelLabel = (c: string) => rateChannels.find((x) => x.value === c)?.label ?? "Tất cả"
function section(key: string) {
  const text = offer.value.sections[key] || ""
  if (!text && key === "intro") return String(row.value?.content || "")
  return text
}

// Gallery: several images per campaign, shown as a slider. The first one is the cover used on cards.
const gallery = computed(() => offer.value.banners ?? (offer.value.banner_url ? [{ url: offer.value.banner_url, thumb: "" }] : []))
const slide = ref(0)
const current = computed(() => gallery.value[Math.min(slide.value, Math.max(gallery.value.length - 1, 0))])
let slideTimer = 0
function go(step: number) {
  const n = gallery.value.length
  if (n) slide.value = (slide.value + step + n) % n
}
function pauseSlides() {
  window.clearInterval(slideTimer)
}
function playSlides() {
  pauseSlides()
  if (gallery.value.length > 1) slideTimer = window.setInterval(() => go(1), 5000)
}
watch(() => gallery.value.length, (n) => {
  if (slide.value >= n) slide.value = Math.max(n - 1, 0)
  playSlides()
})
onMounted(playSlides)
onBeforeUnmount(pauseSlides)

const bannerBusy = ref(false)
const uploadNote = ref("")
async function galleryCall(run: () => Promise<Response>, ok: string, fail: string) {
  bannerBusy.value = true
  try {
    const res = await run()
    const payload = await res.json().catch(() => ({}))
    if (!res.ok) throw new ApiError(res.status, payload?.error?.code ?? "error", payload?.error?.message ?? fail)
    await refresh()
    toast({ tone: "success", title: ok })
    return true
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, fail) })
    return false
  } finally {
    bannerBusy.value = false
    uploadNote.value = ""
  }
}
async function uploadBanner(event: Event) {
  const input = event.target as HTMLInputElement
  const files = [...(input.files ?? [])]
  input.value = ""
  if (!files.length) return
  const room = 10 - gallery.value.length
  if (files.length > room) {
    toast({ tone: "error", title: room > 0 ? `Chỉ thêm được ${room} ảnh nữa (tối đa 10).` : "Đã đủ 10 ảnh." })
    return
  }
  bannerBusy.value = true
  uploadNote.value = "Đang nén ảnh…"
  const body = new FormData()
  for (const file of files) body.append("file", await shrinkImage(await normalizeImage(file)))
  uploadNote.value = "Đang tải lên…"
  const before = gallery.value.length
  if (await galleryCall(() => fetch(`/api/v1/campaigns/${id.value}/banner`, { method: "POST", credentials: "include", body }), files.length > 1 ? `Đã thêm ${files.length} ảnh` : "Đã thêm ảnh", "Không tải được ảnh")) slide.value = before
}
async function removeBanner() {
  const art = current.value
  if (!art) return
  await galleryCall(() => fetch(`/api/v1/campaigns/${id.value}/banner?url=${encodeURIComponent(art.url)}`, { method: "DELETE", credentials: "include" }), "Đã gỡ ảnh", "Không gỡ được ảnh")
}
async function makeCover() {
  const art = current.value
  if (!art || slide.value === 0) return
  const urls = [art.url, ...gallery.value.filter((g) => g.url !== art.url).map((g) => g.url)]
  if (await galleryCall(() => fetch(`/api/v1/campaigns/${id.value}/banner/order`, { method: "PUT", credentials: "include", headers: { "content-type": "application/json" }, body: JSON.stringify({ urls }) }), "Đã đặt làm ảnh bìa", "Không đổi được ảnh bìa")) slide.value = 0
}
async function refresh() {
  await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
}

// Publisher memberships (admin only): approve or add a publisher on this campaign.
const joinedCount = computed(() => (memberships.data.value?.data ?? []).filter((m) => m.status === "approved").length)
const pendingCount = computed(() => (memberships.data.value?.data ?? []).filter((m) => m.status === "pending").length)
const memberships = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", id.value, "memberships"]),
  queryFn: () => api<{ data: { publisher_id: string; status: string }[] }>(`/api/v1/campaigns/${id.value}/memberships`),
  enabled: computed(() => manage.value && Boolean(id.value)),
})
const publishers = useQuery({
  queryKey: ["/api/v1/publishers"],
  queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/publishers"),
  enabled: manage,
})
const publisherName = (pid: string) => publishers.data.value?.data.find((p) => p.id === pid)?.name || pid.slice(0, 8)
const publisherOptions = computed(() => (publishers.data.value?.data ?? []).map((p) => ({ value: p.id, label: p.name })))
const newPublisher = ref("")
const newStatus = ref("approved")
const memberBusy = ref(false)
async function saveMember(publisherId: string, status: string) {
  if (!publisherId || !status) return
  memberBusy.value = true
  try {
    await api(`/api/v1/campaigns/${id.value}/memberships`, { method: "PUT", body: { publisher_id: publisherId, status } })
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    newPublisher.value = ""
    toast({ tone: "success", title: "Đã lưu Publisher tham gia" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    memberBusy.value = false
  }
}
const industries = useQuery({
  queryKey: ["/api/v1/catalog-industries"],
  queryFn: () => api<{ data: Industry[] }>("/api/v1/catalog-industries"),
  enabled: manage,
})
// Keep a category that is no longer in the list selectable, so opening the editor never drops it silently.
const industryOptions = computed(() => {
  const list = (industries.data.value?.data ?? []).map((it) => ({ value: it.name, label: it.name }))
  const current = draft.value.category
  if (current && !list.some((it) => it.value === current)) list.push({ value: current, label: `${current} (không còn trong danh sách)` })
  return list
})

// Content editor
const editOpen = ref(false)
const saving = ref(false)
const draft = ref<OfferContent>(blankOffer())
const rateRows = ref<RateDraft[]>([])
const rateErrors = ref<string[]>([])
const pristine = ref("")
const snapshot = () => JSON.stringify([draft.value, rateRows.value])
watch(editOpen, (open) => {
  if (!open) return
  const copy: OfferContent = JSON.parse(JSON.stringify(offer.value))
  rateRows.value = (copy.commission_rates ?? []).length ? copy.commission_rates.map(rateDraft) : [rateDraft()]
  rateErrors.value = []
  for (const item of offerSections) copy.sections[item.key] = copy.sections[item.key] || (item.key === "intro" ? String(row.value?.content || "") : "")
  copy.labels = copy.labels ?? []
  copy.highlights = copy.highlights ?? []
  copy.effect = copy.effect ?? ""
  draft.value = copy
  pristine.value = snapshot()
})
const dirty = computed(() => editOpen.value && snapshot() !== pristine.value)
function addRow() {
  if (rateRows.value.length < 30) rateRows.value.push(rateDraft())
}
function removeRow(index: number) {
  rateRows.value.splice(index, 1)
  rateErrors.value.splice(index, 1)
}
function toggleHighlight(value: string) {
  const list = draft.value.highlights ?? []
  draft.value.highlights = list.includes(value) ? list.filter((v) => v !== value) : [...list, value]
}
async function saveOffer() {
  const parsed = rateRows.value.map((d) => toRate(d, referral.value))
  rateErrors.value = parsed.map((p) => p.error ?? "")
  if (referral.value && !rateErrors.value.some(Boolean)) rateErrors.value = referralTableErrors(parsed.map((p) => p.rate))
  if (rateErrors.value.some(Boolean)) {
    toast({ tone: "error", title: "Kiểm tra lại bảng hoa hồng" })
    return
  }
  saving.value = true
  try {
    const body = { ...draft.value, commission_rates: parsed.flatMap((p) => (p.rate ? [p.rate] : [])) }
    await api(`/api/v1/campaigns/${id.value}/offer`, { method: "PUT", body })
    pristine.value = snapshot()
    await refresh()
    editOpen.value = false
    toast({ tone: "success", title: "Đã lưu nội dung chiến dịch" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được nội dung") })
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <div v-if="row && !error && manage && mtab !== 'info'" class="cmp">
    <NuxtLink to="/campaigns" class="cmp__back">← Chiến dịch</NuxtLink>
    <h1 class="cmp__title">{{ row.name }} <code v-if="row.slug">{{ row.slug }}</code></h1>
    <nav class="cmp__tabs" role="tablist">
      <button v-for="t in pageTabs" :key="t.key" type="button" role="tab" :aria-selected="mtab === t.key" @click="mtab = t.key">{{ t.label }}</button>
    </nav>
    <CampaignManage :campaign="row" :tab="mtab" @changed="campaign.refetch()" />
  </div>
  <div v-else-if="phone && row && !error" class="au cd2">
    <nav v-if="manage" class="cmp__tabs cmp__tabs--phone" role="tablist">
      <button v-for="t in pageTabs" :key="t.key" type="button" role="tab" :aria-selected="mtab === t.key" @click="mtab = t.key">{{ t.label }}</button>
    </nav>
    <!-- Chi tiết chiến dịch, "VIP Aurora" (owner, 2026-10-24, canvas H_CampaignDetail): the campaign's picture with
         back, category and name; what this person earns per order and the settlement cycle; the introduction, the
         pictures to download, the commission table and the rules; Lấy link giới thiệu docked at the bottom. -->
    <div class="au-art cd2__hero" :style="artColors(String(row.name))">
      <img v-if="gallery[0]?.url" :src="gallery[0].url" alt="" />
      <div class="cd2__fade" />
      <button type="button" class="au-round cd2__back" aria-label="Quay lại" @click="goBack('/campaigns')"><ChevronLeft :size="22" :stroke-width="2.2" /></button>
      <span v-if="joinStatus === 'approved'" class="au-st cd2__state" style="--tone: #4ade9b">Đã tham gia</span>
      <span v-else-if="joinStatus === 'pending'" class="au-st cd2__state" style="--tone: #ffc857">Chờ duyệt</span>
      <div class="cd2__title"><span>{{ [offer.category, advertiserName].filter(Boolean).join(" · ") || "Chiến dịch" }}</span><b>{{ row.name }}</b></div>
    </div>
    <div class="cd2__stats">
      <div class="au-glass"><span class="au-muted">Hoa hồng / đơn</span><b class="au-plus">{{ headline.text }}{{ headline.unit }}</b></div>
      <div class="au-glass"><span class="au-muted">Chu kỳ đối soát</span><b>{{ offer.settlement_cycle || period || "—" }}</b></div>
    </div>
    <div class="au-body cd2__body">
      <NuxtLink :to="`/assistant?campaign=${id}`" class="au-card" style="display:flex;align-items:center;gap:10px;text-decoration:none;color:inherit"><span class="au-ico">AI</span><span>Hỏi trợ lý: cách lên đơn &amp; traffic cho chiến dịch này</span></NuxtLink>
      <section class="au-card">
        <h2>Giới thiệu</h2>
        <div v-if="section('intro')" class="rich cd2__text" v-html="plainToHtml(section('intro'))" />
        <p v-else class="au-muted">Chưa có nội dung.</p>
      </section>
      <section v-if="gallery.length" class="au-card">
        <h2>Hình ảnh &amp; tài liệu</h2>
        <div class="cd2__media">
          <div v-for="(g, i) in gallery" :key="g.url" class="cd2__file">
            <div class="cd2__thumb"><img :src="g.thumb || g.url" :alt="`${row.name} ${i + 1}`" loading="lazy" /></div>
            <div class="cd2__fileline"><span>Ảnh {{ i + 1 }}</span><a :href="g.url" :download="`${String(row.name)}-${i + 1}`" target="_blank" rel="noopener" class="au-round cd2__dl" :aria-label="`Tải ảnh ${i + 1}`"><Download :size="18" /></a></div>
          </div>
        </div>
      </section>
      <section v-if="rates.length" class="au-card">
        <h2>{{ referral ? "Hoa hồng theo giá trị đơn" : "Hoa hồng theo loại" }}</h2>
        <p v-if="referral" class="au-muted cd2__ratenote">Người được mời định danh xong và có đơn giải ngân đầu tiên trong khoảng nào thì bạn được lên 1 đơn với mức đó.</p>
        <div v-for="(r, i) in rates" :key="i" class="au-kv"><span>{{ r.label }}<small v-if="r.note || r.channel || rateRange(r)" class="au-muted cd2__ratenote">{{ [rateRange(r), r.channel ? channelLabel(r.channel) : "", r.note].filter(Boolean).join(" · ") }}</small></span><span class="au-plus">{{ rateValue(r) }}</span></div>
      </section>
      <details v-for="item in offerSections.filter((x) => x.key !== 'intro')" :key="item.key" class="au-card cd2__acc">
        <summary><h2>{{ item.label }}</h2><ChevronDownIcon :size="18" class="au-muted" /></summary>
        <div v-if="section(item.key)" class="rich cd2__text" v-html="plainToHtml(section(item.key))" />
        <p v-else class="au-muted">Chưa có nội dung.</p>
      </details>
      <CampaignComments :campaign-id="id" />
    </div>
    <Teleport to="body">
    <div class="au-dock">
      <span v-if="closed" class="au-btn au-btn--glass" style="width: 100%">Chiến dịch đang tạm dừng</span>
      <NuxtLink v-else-if="canLink" :to="linkTo" class="au-btn"><Link2 :size="20" />Lấy link giới thiệu</NuxtLink>
      <button v-else-if="!joinStatus" type="button" class="au-btn" :disabled="joining || join.isPending.value" @click="doJoin">Đăng ký tham gia</button>
      <span v-else class="au-btn au-btn--glass" style="width: 100%">{{ joinLabel }}</span>
    </div>
    </Teleport>
  </div>
  <div v-else-if="error" class="grid gap-4">
    <ErrorState :title="error" body="Không hiển thị chiến dịch thay thế." />
  </div>
  <LoadingState v-else-if="campaign.isPending.value" />
  <div v-else-if="row" class="offer-page">
    <NuxtLink to="/campaigns" class="offer-back">← Chiến dịch</NuxtLink>
    <nav v-if="manage" class="cmp__tabs" role="tablist">
      <button v-for="t in pageTabs" :key="t.key" type="button" role="tab" :aria-selected="mtab === t.key" @click="mtab = t.key">{{ t.label }}</button>
    </nav>

    <section class="offer-hero">
      <div class="offer-hero__art" @mouseenter="pauseSlides" @mouseleave="playSlides">
        <div v-if="gallery.length" class="offer-gallery__track" :style="{ transform: `translateX(-${slide * 100}%)` }">
          <img v-for="(g, i) in gallery" :key="g.url" :src="g.url" :alt="`${row.name} ${i + 1}`" :loading="i === 0 ? 'eager' : 'lazy'" decoding="async" />
        </div>
        <div v-else class="offer-hero__empty">
          <ImageOff :size="34" />
          <span>Chưa có ảnh chiến dịch</span>
        </div>
        <template v-if="gallery.length > 1">
          <button type="button" class="offer-promo__nav offer-promo__nav--prev" aria-label="Ảnh trước" @click="go(-1)"><ChevronLeft :size="18" /></button>
          <button type="button" class="offer-promo__nav offer-promo__nav--next" aria-label="Ảnh sau" @click="go(1)"><ChevronRight :size="18" /></button>
          <div class="offer-promo__dots">
            <button v-for="(g, i) in gallery" :key="g.url" type="button" :aria-label="`Ảnh ${i + 1}`" :aria-current="i === slide" @click="slide = i" />
          </div>
        </template>
        <div v-if="edit" class="offer-hero__tools">
          <span v-if="uploadNote" class="offer-tool offer-tool--note">{{ uploadNote }}</span>
          <label class="offer-tool" :class="{ 'is-busy': bannerBusy || gallery.length >= 10 }" :title="gallery.length >= 10 ? 'Tối đa 10 ảnh' : 'Chọn một hoặc nhiều ảnh'">
            <Upload :size="15" /> Thêm ảnh
            <input type="file" accept="image/*,.heic,.heif" multiple hidden :disabled="bannerBusy || gallery.length >= 10" @change="uploadBanner" />
          </label>
          <button v-if="gallery.length > 1 && slide > 0" type="button" class="offer-tool" :disabled="bannerBusy" @click="makeCover"><Star :size="15" /> Làm ảnh bìa</button>
          <button v-if="gallery.length" type="button" class="offer-tool" :disabled="bannerBusy" @click="removeBanner"><Trash2 :size="15" /> Gỡ ảnh này</button>
        </div>
        <CardEffect v-if="marks.effect" :kind="marks.effect" />
        <span v-if="edit && gallery.length" class="offer-gallery__count">{{ slide + 1 }}/{{ gallery.length }}{{ slide === 0 ? " · ảnh bìa" : "" }}</span>
      </div>
      <div class="offer-hero__body">
        <div class="offer-hero__head">
          <h1>{{ row.name }}</h1>
          <p v-if="row.slug" class="offer-code">Mã chiến dịch: <code>{{ row.slug }}</code></p>
          <CampaignTags :chips="marks.chips" class="offer-hero__marks" />
          <span v-if="offer.badge" class="offer-badge"><Zap :size="15" /> {{ offer.badge }}</span>
        </div>
        <p class="offer-hero__pay">Hoa hồng {{ headline.text }}{{ headline.unit }}</p>
        <ul class="offer-hero__meta">
          <li v-if="offer.category"><Tag :size="16" /> {{ offer.category }}</li>
          <li v-if="advertiserName">Từ {{ advertiserName }}</li>
          <li v-if="period"><CalendarDays :size="16" /> Thời hạn: {{ period }}</li>
          <li v-for="(l, i) in offer.labels ?? []" :key="`lb${i}`">
            <NuxtLink v-if="l.url" :to="l.url" :external="/^https?:/.test(l.url)" :target="/^https?:/.test(l.url) ? '_blank' : undefined" class="offer-label-link"><Link2 :size="16" /> {{ l.text }}</NuxtLink>
            <template v-else><Tag :size="16" /> {{ l.text }}</template>
          </li>
        </ul>
        <div class="offer-hero__actions">
          <button type="button" class="offer-ghost" @click="ember.openChat(id)">Hỏi Ember</button>
          <span v-if="closed" class="offer-cta offer-cta--wait">Chiến dịch đang tạm dừng</span>
          <NuxtLink v-else-if="canLink" class="offer-cta" :to="linkTo">Tạo link ngay</NuxtLink>
          <button v-else-if="!joinStatus" type="button" class="offer-cta" :disabled="joining || join.isPending.value" @click="doJoin">{{ "Đăng ký tham gia" }}</button>
          <span v-else class="offer-cta offer-cta--wait">{{ joinLabel }}</span>
          <button v-if="manage" type="button" class="offer-ghost" @click="mtab = 'settings'"><Settings2 :size="15" /> Cấu hình &amp; postback</button>
          <FormDialog v-if="edit" v-model:open="editOpen" title="Nội dung chiến dịch" description="Nội dung Publisher thấy trên trang này. Bảng hoa hồng là mức Publisher thực nhận." :dirty="dirty" size="lg">
            <template #trigger><button type="button" class="offer-ghost"><Pencil :size="15" /> Sửa nội dung</button></template>
            <form class="offer-editor" @submit.prevent="saveOffer">
              <div class="offer-editor__grid">
                <Field label="Ngành hàng"><Select v-model="draft.category" :options="industryOptions" placeholder="Chưa chọn ngành" />
                  <small v-if="!industryOptions.length" class="offer-muted">Chưa có ngành hàng. Thêm ở trang Chiến dịch, nút “Ngành hàng”.</small></Field>
                <Field label="Nhãn nhanh"><Input v-model="draft.badge" placeholder="Ví dụ: 1 phút lên đơn" maxlength="40" /></Field>
                <Field label="Chu kỳ đối soát"><Input v-model="draft.settlement_cycle" placeholder="Ví dụ: 30 ngày" maxlength="200" /></Field>
                <Field label="Thời gian thanh toán"><Input v-model="draft.payment_schedule" placeholder="Ví dụ: Ngày 18 và 25 hàng tháng" maxlength="200" /></Field>
              </div>
              <div class="offer-marks-edit">
                <p class="offer-labels-edit__title">Trên trang Chiến dịch <small>(tag hiện trên thẻ của chiến dịch này; HOT hoặc Nổi bật thì thẻ có viền màu chạy)</small></p>
                <div class="offer-marks-edit__chips">
                  <label v-for="h in highlightChoices" :key="h.value" class="offer-marks-edit__chip" :class="{ on: (draft.highlights ?? []).includes(h.value) }">
                    <input type="checkbox" :checked="(draft.highlights ?? []).includes(h.value)" @change="toggleHighlight(h.value)" />
                    <span>{{ h.label }}</span>
                  </label>
                </div>
                <Field label="Hiệu ứng trong thẻ"><Select v-model="draft.effect" :options="effectChoices" placeholder="Không có hiệu ứng" /></Field>
              </div>
              <div class="offer-labels-edit">
                <p class="offer-labels-edit__title">Nhãn thêm <small>(hiện cạnh ngành hàng và thời hạn; có link thì bấm được)</small></p>
                <div v-for="(l, i) in draft.labels ?? []" :key="i" class="offer-labels-edit__row">
                  <Input v-model="l.text" placeholder="Chữ hiển thị, vd. Xem bảng giá" maxlength="60" />
                  <Input v-model="l.url" placeholder="Link (không bắt buộc): https://… hoặc /campaigns/…" spellcheck="false" />
                  <button type="button" class="offer-labels-edit__x" title="Bỏ nhãn" @click="draft.labels!.splice(i, 1)"><Trash2 :size="15" /></button>
                </div>
                <button v-if="(draft.labels ?? []).length < 5" type="button" class="offer-labels-edit__add" @click="(draft.labels ??= []).push({ text: '', url: '' })"><Plus :size="14" /> Thêm nhãn</button>
              </div>
              <fieldset v-if="referral" class="offer-rates offer-rates--ref">
                <legend>Bảng hoa hồng Mời CTV</legend>
                <p class="offer-editor__hint">Người mời được lên <b>1 đơn</b> khi người được mời định danh xong và có <b>đơn giải ngân đầu tiên</b> có giá trị trong khoảng của dòng; hoa hồng là số tiền của dòng đó. Đơn dưới bậc thấp nhất thì chờ đơn sau. Để trống “Đơn đến” = không giới hạn (chỉ dòng cao nhất).</p>
                <div class="offer-rates__head" aria-hidden="true"><span>Phân loại</span><span>Đơn từ (đ)</span><span>Đơn đến (đ)</span><span>Hoa hồng</span><span>Ghi chú</span><span /></div>
                <div v-for="(r, i) in rateRows" :key="i" class="offer-rates__row" :class="{ 'has-error': rateErrors[i] }">
                  <Input v-model="r.label" placeholder="VD: 1–5 triệu" maxlength="120" aria-label="Phân loại" />
                  <div class="offer-amount">
                    <input v-model="r.from" v-money class="offer-amount__input" inputmode="numeric" placeholder="1.000.000" aria-label="Đơn từ (đ)" />
                    <span>đ</span>
                  </div>
                  <div class="offer-amount">
                    <input v-model="r.to" v-money class="offer-amount__input" inputmode="numeric" placeholder="Để trống" aria-label="Đơn đến (đ)" />
                    <span>đ</span>
                  </div>
                  <div class="offer-amount">
                    <input v-model="r.value" v-money class="offer-amount__input" inputmode="numeric" placeholder="20.000" aria-label="Hoa hồng" />
                    <span>₫</span>
                  </div>
                  <Input v-model="r.note" placeholder="Tùy chọn" maxlength="200" aria-label="Ghi chú" />
                  <button type="button" class="offer-icon" aria-label="Xóa dòng" @click="removeRow(i)"><Trash2 :size="15" /></button>
                  <p v-if="rateErrors[i]" class="offer-rates__error">{{ rateErrors[i] }}</p>
                </div>
                <div class="offer-editor__row-actions">
                  <button type="button" class="offer-ghost" :disabled="rateRows.length >= 30" @click="addRow"><Plus :size="14" /> Thêm bậc</button>
                </div>
                <p class="offer-editor__hint">Đổi bảng thì các đơn Mời CTV chưa chi được tính lại ngay theo mức mới.</p>
              </fieldset>
              <fieldset v-else class="offer-rates">
                <legend>Bảng hoa hồng</legend>
                <p class="offer-editor__hint">Mỗi dòng là một mức: hoa hồng theo <b>%</b> giá trị đơn hoặc một <b>số tiền</b> cố định mỗi đơn. Đây là mức Publisher <b>thực nhận</b>: đơn tính theo dòng đúng phân loại của đơn, chưa rõ phân loại thì theo dòng đầu. Người có giá riêng ở Khoán hoa hồng thì theo giá riêng.</p>
                <div class="offer-rates__head" aria-hidden="true"><span>Phân loại</span><span>Kênh</span><span>Kiểu</span><span>Mức</span><span>Ghi chú</span><span /></div>
                <div v-for="(r, i) in rateRows" :key="i" class="offer-rates__row" :class="{ 'has-error': rateErrors[i] }">
                  <Input v-model="r.label" placeholder="VD: Khách hàng rủi ro thấp" maxlength="120" aria-label="Phân loại" />
                  <Select v-model="r.channel" :options="rateChannels" placeholder="" aria-label="Kênh" />
                  <div class="offer-kind" role="radiogroup" aria-label="Kiểu hoa hồng">
                    <button type="button" role="radio" :aria-checked="r.kind === 'percent'" @click="r.kind = 'percent'">%</button>
                    <button type="button" role="radio" :aria-checked="r.kind === 'fixed'" @click="r.kind = 'fixed'">₫</button>
                  </div>
                  <div class="offer-amount">
                    <input v-model="r.value" class="offer-amount__input" :inputmode="r.kind === 'percent' ? 'decimal' : 'numeric'" :placeholder="r.kind === 'percent' ? '2,45' : '400.000'" aria-label="Mức hoa hồng" />
                    <span>{{ r.kind === "percent" ? "%" : "₫" }}</span>
                  </div>
                  <Input v-model="r.note" placeholder="Tùy chọn" maxlength="200" aria-label="Ghi chú" />
                  <button type="button" class="offer-icon" aria-label="Xóa dòng" @click="removeRow(i)"><Trash2 :size="15" /></button>
                  <p v-if="rateErrors[i]" class="offer-rates__error">{{ rateErrors[i] }}</p>
                </div>
                <div class="offer-editor__row-actions">
                  <button type="button" class="offer-ghost" :disabled="rateRows.length >= 30" @click="addRow"><Plus :size="14" /> Thêm mức hoa hồng</button>
                </div>
                <p class="offer-editor__hint">Đổi bảng thì các đơn chưa chi được tính lại ngay theo mức mới.</p>
              </fieldset>
              <Field v-for="item in offerSections" :key="item.key" :label="item.label">
                <RichEditor v-model="draft.sections[item.key]" :upload-url="`/api/v1/campaigns/${id}/content-image`" />
              </Field>
              <div class="offer-editor__save">
                <Button type="submit" :disabled="saving">{{ "Lưu nội dung" }}</Button>
              </div>
            </form>
          </FormDialog>
        </div>
        <hr />
        <p class="offer-hero__people"><UserRound :size="17" /> {{ formatCount(row.participants) }} Người tham gia</p>
        <p class="offer-hero__people">
          <Star :size="17" :class="{ 'offer-star-on': (row.rating as { count?: number } | undefined)?.count }" />
          <template v-if="(row.rating as { count?: number } | undefined)?.count">{{ new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 1 }).format((row.rating as { avg: number }).avg) }} / 5 · {{ (row.rating as { count: number }).count }} lượt đánh giá</template>
          <template v-else>Chưa có đánh giá</template>
        </p>
        <hr />
      </div>
    </section>

    <div class="offer-layout">
      <div class="offer-main">
        <section v-if="offer.settlement_cycle || offer.payment_schedule" class="offer-note">
          <ul>
            <li v-if="offer.settlement_cycle"><b>Chu kỳ đối soát:</b> {{ offer.settlement_cycle }}</li>
            <li v-if="offer.payment_schedule"><b>Thời gian thanh toán:</b> {{ offer.payment_schedule }}</li>
          </ul>
        </section>

        <section class="offer-box">
          <h2>Dữ liệu 3 tháng gần nhất</h2>
          <div class="offer-stats">
            <div>
              <span title="Số đơn ÷ số click trong 90 ngày">CVR <Info :size="13" /></span>
              <b v-if="cvr">{{ cvr }}</b><em v-else>Chưa có dữ liệu</em>
            </div>
            <div>
              <span title="Hoa hồng đã duyệt ÷ số click trong 90 ngày">EPC <Info :size="13" /></span>
              <b v-if="epc">{{ epc }}</b><em v-else>Chưa có dữ liệu</em>
            </div>
            <div>
              <span title="Đơn duyệt ÷ đơn đã có kết quả trong 90 ngày">Tỉ lệ duyệt <Info :size="13" /></span>
              <b v-if="approval">{{ approval }}</b><em v-else>Chưa có dữ liệu</em>
            </div>
          </div>
        </section>

        <section class="offer-box">
          <h2>Hoa hồng</h2>
          <p v-if="referral" class="offer-muted">Người được mời định danh xong và có đơn giải ngân đầu tiên trong khoảng nào thì bạn được lên 1 đơn Mời CTV với mức đó.</p>
          <div class="offer-table">
            <table>
              <thead>
                <tr>
                  <th>Phân loại</th>
                  <th v-if="referral">Giá trị đơn giải ngân đầu tiên</th>
                  <th v-if="showChannel">Kênh</th>
                  <th>Hoa hồng</th>
                  <th v-if="showNote">Ghi chú</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="(r, i) in rates" :key="i">
                  <td>{{ r.label }}</td>
                  <td v-if="referral">{{ rateRange(r) || "—" }}</td>
                  <td v-if="showChannel">{{ channelLabel(r.channel) }}</td>
                  <td class="offer-table__pay">{{ rateValue(r) }}<small>{{ r.kind === "percent" ? " / giá trị đơn" : " / đơn" }}</small></td>
                  <td v-if="showNote" class="offer-muted">{{ r.note }}</td>
                </tr>
                <tr v-if="!rates.length">
                  <td>Mọi đơn hợp lệ</td>
                  <td class="offer-table__pay">{{ payout }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <section class="offer-box offer-acc">
          <details v-for="item in offerSections" :key="item.key" @toggle="openSections[item.key] = ($event.target as HTMLDetailsElement).open">
            <summary>{{ item.label }} <AnimatedIcon :icon="openSections[item.key] ? ChevronUp : ChevronDown" :size="18" /></summary>
            <!-- Content is cleaned on the server before it is stored (backend/server/rich_text.go). -->
            <div v-if="section(item.key)" class="rich" v-html="plainToHtml(section(item.key))" />
            <p v-else class="offer-muted">Chưa có nội dung.</p>
          </details>
        </section>

        <CampaignComments :campaign-id="id" />
      </div>

      <aside class="offer-side">
        <section class="offer-box offer-similar">
          <h2>Chiến dịch tương tự</h2>
          <p v-if="!similar.length" class="offer-muted">Chưa có chiến dịch nào khác.</p>
          <NuxtLink v-for="s in similar" :key="String(s.id)" :to="campaignPath(s)" class="offer-similar__item">
            <span class="offer-similar__art">
              <img v-if="s.offer?.thumb_url || s.offer?.banner_url" :src="String(s.offer?.thumb_url || s.offer?.banner_url)" alt="" loading="lazy" />
              <ImageOff v-else :size="18" />
            </span>
            <span class="offer-similar__text">
              <b>{{ s.name }}</b>
              <small>Hoa hồng <strong>{{ myRates.headline(s.id, s.commission, s.offer?.commission_rates).text }}</strong></small>
              <small class="offer-similar__meta">
                <span v-if="s.rating?.count"><Star :size="12" class="offer-star-on" /> {{ new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 1 }).format(s.rating.avg) }}</span>
                <span><UserRound :size="12" /> {{ formatCount(s.participants) }}</span>
                <span v-if="s.offer?.category">{{ s.offer.category }}</span>
              </small>
            </span>
          </NuxtLink>
        </section>
        <section v-if="manage" class="offer-box offer-joined">
          <h2>Publisher tham gia</h2>
          <p class="offer-muted">{{ joinedCount }} người đã tham gia{{ pendingCount ? ` · ${pendingCount} người chờ duyệt` : "" }}.</p>
          <NuxtLink :to="`/partner/participants?campaign=${row.id}`" class="offer-joined__link">Quản lý Publisher tham gia →</NuxtLink>
        </section>
      </aside>
    </div>

    <div class="offer-bar">
      <div class="offer-bar__info">
        <strong>{{ row.name }}</strong>
        <span v-if="offer.badge" class="offer-badge offer-badge--sm"><Zap :size="13" /> {{ offer.badge }}</span>
        <span class="offer-bar__pay">{{ headline.text }}{{ headline.unit.replace(" / ", "/") }}</span>
      </div>
      <span v-if="closed" class="offer-cta offer-cta--wait">Chiến dịch đang tạm dừng</span>
          <NuxtLink v-else-if="canLink" class="offer-cta" :to="linkTo">Tạo link ngay</NuxtLink>
          <button v-else-if="!joinStatus" type="button" class="offer-cta" :disabled="joining || join.isPending.value" @click="doJoin">{{ "Đăng ký tham gia" }}</button>
          <span v-else class="offer-cta offer-cta--wait">{{ joinLabel }}</span>
    </div>
  </div>
</template><style scoped>
.mcd { padding-bottom: calc(120px + env(safe-area-inset-bottom)); }
.mcd__top { position: relative; overflow: hidden; }
.mcd__top :deep(.mx-cover) { border-radius: 0; height: calc(250px + var(--sat, 0px)) !important; }
.mcd__bar { position: absolute; left: 16px; right: 16px; top: calc(14px + var(--sat, 0px)); z-index: 3; display: flex; justify-content: space-between; }
.mcd__glass { background: rgba(0, 0, 0, .25); backdrop-filter: none; }
.mcd__info { position: relative; z-index: 2; margin: -70px 16px 0; padding: 22px 18px 18px; gap: 14px; border-radius: 28px; }
.mcd__logo { position: absolute; top: -32px; left: 18px; width: 64px; height: 64px; border-radius: 20px; background: #fff; display: grid; place-items: center; font-weight: 900; font-size: 20px; box-shadow: 0 8px 20px rgba(0, 0, 0, .12); }
.mcd__state { align-self: flex-end; margin-top: -8px; }
.mcd__info h1 { margin: 0; font-size: 21px; font-weight: 900; letter-spacing: -.02em; color: var(--mx-text) !important; }
.mcd__tags { display: flex; gap: 6px; flex-wrap: wrap; }
.mcd__gold { display: flex; align-items: center; justify-content: space-between; padding: 14px; border-radius: 18px; background: linear-gradient(135deg, #fff6d6, #ffe7a3); }
.mcd__gold span { display: flex; flex-direction: column; }
.mcd__gold small { font-size: 12px; color: #8a6200; font-weight: 700; }
.mcd__gold b { font-size: 24px; font-weight: 900; color: #5a3b00; letter-spacing: -.02em; }
.mcd__dot { flex-shrink: 0; width: 10px; height: 10px; border-radius: 50%; }
.mcd__acc { border-top: 1px solid var(--mx-line); }
.mcd__acc:first-child { border-top: 0; }
.mcd__acc summary { list-style: none; border-top: 0; }
.mcd__acc summary::-webkit-details-marker { display: none; }
.mcd__accicon { width: 34px; height: 34px; border-radius: 11px; }
.mcd__chev { flex-shrink: 0; color: var(--mx-muted); transition: transform .2s ease; }
.mcd__acc[open] .mcd__chev { transform: rotate(180deg); }
.mcd__text { margin: 0 0 14px; font-size: 14px; line-height: 1.55; color: var(--mx-text); }
.mcd__muted { color: var(--mx-muted); }
.mcd__sticky { position: fixed; left: 12px; right: 12px; bottom: calc(16px + env(safe-area-inset-bottom)); z-index: 45; display: flex; align-items: center; gap: 12px; padding: 10px 10px 10px 18px; border-radius: 24px; background: var(--mx-card); box-shadow: 0 12px 34px rgba(40, 20, 90, .18); }
.mcd__sticky > span:first-child { flex: 1; min-width: 0; display: flex; flex-direction: column; }
.mcd__sticky small { font-size: 11.5px; color: var(--mx-muted); }
.mcd__sticky b { font-size: 16px; font-weight: 900; color: var(--mx-text); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
</style>
<style>
/* The campaign page's own action bar takes the bottom: the tab bar steps aside on it. */
@media (max-width: 767px) { html .hub-astra .nova-main:has(.mcd) .m-tabbar { display: none !important; } }
</style>

<style>
.cd2 { padding-bottom: calc(180px + env(safe-area-inset-bottom)); }
.cd2__hero { position: relative; height: calc(230px + var(--sat, env(safe-area-inset-top, 0px))); }
.cd2__fade { position: absolute; left: 0; right: 0; bottom: 0; height: 110px; background: linear-gradient(180deg, rgba(7, 6, 15, 0), #07060f); z-index: 1; }
.cd2__back { position: absolute !important; left: 12px; top: calc(14px + var(--sat, env(safe-area-inset-top, 0px))); z-index: 2; }
.cd2__state { position: absolute !important; right: 14px; top: calc(24px + var(--sat, env(safe-area-inset-top, 0px))); z-index: 2; }
.cd2__title { position: absolute !important; left: 16px; right: 16px; bottom: 30px; z-index: 2; display: grid; }
.cd2__title span { font-size: 13px; opacity: .9; }
.cd2__title b { font-size: 30px; font-weight: 600; line-height: 1.15; overflow-wrap: anywhere; }
.cd2__stats { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; margin: -8px 16px 0; }
.cd2__stats > div { display: grid; gap: 2px; padding: 12px 14px; border-radius: 18px; min-width: 0; }
.cd2__stats span { font-size: 12px; }
.cd2__stats b { font-size: 20px; font-weight: 600; overflow-wrap: anywhere; }
.cd2__body { padding-top: 14px; }
.cd2__text { color: var(--au-soft); font-size: 14px; line-height: 1.55; overflow-wrap: anywhere; }
.cd2__text :is(a) { color: var(--au-cyan); }
.cd2__media { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.cd2__file { display: grid; gap: 8px; min-width: 0; }
.cd2__thumb { height: 100px; border-radius: 12px; overflow: hidden; background: rgba(255, 255, 255, .06); }
.cd2__thumb img { width: 100%; height: 100%; object-fit: cover; display: block; }
.cd2__fileline { display: flex; align-items: center; gap: 6px; font-size: 13px; font-weight: 500; }
.cd2__fileline span { flex: 1; }
.cd2__dl { width: 40px; height: 40px; border-radius: 12px; }
.cd2__ratenote { display: block; font-size: 12px; }
.cd2__acc summary { display: flex; align-items: center; justify-content: space-between; list-style: none; cursor: pointer; }
.cd2__acc summary::-webkit-details-marker { display: none; }
.cd2__acc summary h2 { margin: 0; }
.cd2__acc[open] summary { margin-bottom: 8px; }
.cd2__acc[open] summary svg { transform: rotate(180deg); }
</style>
<style scoped>
/* Dự án gộp vào trang chiến dịch (owner, 2026-10-27): the manager's tabs. */
.cmp { display: grid; gap: 16px; }
.cmp__back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.cmp__title { margin: 0; font-size: 1.6rem; font-weight: 600; }
.cmp__title code { display: inline-block; margin-left: 6px; padding: 2px 10px; border-radius: 8px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); font-size: .5em; font-weight: 600; vertical-align: middle; }
.cmp__tabs { display: flex; gap: 4px; padding: 4px; border-radius: 999px; background: color-mix(in srgb, currentColor 5%, transparent); justify-self: start; width: max-content; max-width: 100%; overflow-x: auto; scrollbar-width: none; margin-bottom: 4px; }
.cmp__tabs button { flex-shrink: 0; padding: 8px 16px; border: 0; border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .9rem; cursor: pointer; white-space: nowrap; }
.cmp__tabs button[aria-selected="true"] { background: var(--hub-accent, #6d4aff); color: #fff !important; font-weight: 600; }
.cmp__tabs--phone { position: relative; z-index: 2; margin: calc(8px + var(--sat, 0px)) 16px 8px; width: auto; background: rgba(255, 255, 255, .08); }
@media (max-width: 767px) { .cmp { padding: 16px; } .cmp__title { font-size: 1.3rem; } .cmp__tabs { width: auto; justify-self: stretch; } }
</style>
