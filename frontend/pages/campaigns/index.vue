<script setup lang="ts">
import CampaignSetupDialog from "~/components/campaign/CampaignSetupDialog.vue"
import "~/assets/offer-catalog.css"
import { normalizeImage } from "~/lib/image/normalize"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowDown, ArrowUp, ArrowUpDown, ChevronLeft, ChevronRight, ImageOff, ImagePlus, LayoutGrid, Plus, Settings2, Star, Trash2, UserRound, X, Zap } from "lucide-vue-next"
import { byCatalogOrder, cardTags } from "~/lib/affiliate/catalogTags"
import CardEffect from "~/components/campaign/CardEffect.vue"
import CampaignTags from "~/components/campaign/CampaignTags.vue"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"
import { errorMessage } from "~/lib/feedback"
import { formatCount, industryIcon, industryIcons, type OfferRate, sameCategory, type Industry } from "~/lib/affiliate/offer"
import { toast } from "~/stores/toast"
import BannerCropper from "~/components/campaign/BannerCropper.vue"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const phone = usePhone()
type Row = Record<string, unknown> & { id: string; rating?: { avg: number; count: number }; offer?: { banner_url?: string; thumb_url?: string; category?: string; badge?: string; commission_rates?: OfferRate[] } }
type Banner = { id: string; image_url: string; link_url: string }

const client = useQueryClient()
const { can } = useAccess()
const manage = computed(() => can("campaigns.manage"))
const { locked } = useAdminCatalog()
const myRates = useMyRates()
const createOpen = ref(false)
const campaigns = useQuery({
  queryKey: ["/api/v1/campaigns"],
  queryFn: () => api<{ data: Row[] }>("/api/v1/campaigns"),
})
const banners = useQuery({
  queryKey: ["/api/v1/catalog-banners"],
  queryFn: () => api<{ data: Banner[] }>("/api/v1/catalog-banners"),
})
const rows = computed(() => campaigns.data.value?.data ?? [])
const error = computed(() => (campaigns.error.value instanceof ApiError ? localizeMessage(campaigns.error.value.message) : campaigns.isError.value ? "Không tải được danh sách chiến dịch." : ""))

// The rail is exactly the industry list the admin manages.
const industries = useQuery({
  queryKey: ["/api/v1/catalog-industries"],
  queryFn: () => api<{ data: Industry[] }>("/api/v1/catalog-industries"),
})
const categories = computed(() => industries.data.value?.data ?? [])
const category = ref("")
function pickCategory(name: string) {
  category.value = category.value === name ? "" : name
}

type SortMode = "order" | "new" | "people" | "rating"
const sortMode = ref<SortMode>("order")
const sorts: { id: SortMode; label: string }[] = [
  { id: "order", label: "Mặc định" },
  { id: "new", label: "Mới nhất" },
  { id: "people", label: "Nhiều người tham gia nhất" },
  { id: "rating", label: "Đánh giá cao nhất" },
]
const visible = computed(() => {
  const list = rows.value.filter((row) => !category.value || sameCategory(String(row.offer?.category || ""), category.value))
  if (sortMode.value === "people") return [...list].sort((a, b) => (Number(b.participants) || 0) - (Number(a.participants) || 0))
  const newest = (a: Row, b: Row) => String(b.created_at ?? "").localeCompare(String(a.created_at ?? ""))
  // Real stars from members who joined; campaigns without any keep the newest-first order after the rated ones.
  if (sortMode.value === "rating") return [...list].sort((a, b) => (b.rating?.avg ?? 0) - (a.rating?.avg ?? 0) || (b.rating?.count ?? 0) - (a.rating?.count ?? 0) || newest(a, b))
  if (sortMode.value === "order") return [...list].sort(byCatalogOrder)
  return [...list].sort(newest)
})

// Tags and the effect of each card: chosen by the admin per campaign in "Sửa nội dung" (lib/affiliate/catalogTags.ts).
const tags = (row: Row) => cardTags(row)

// Sắp xếp (owner, 2026-10-10: "kéo thả dự án theo số thứ tự"): the admin drags cards into the default order.
const arranging = ref(false)
const orderIds = ref<string[]>([])
const dragId = ref("")
const savingOrder = ref(false)
const arranged = computed(() => orderIds.value.map((id) => rows.value.find((r) => r.id === id)).filter((r): r is Row => Boolean(r)))
const shown = computed(() => (arranging.value ? arranged.value : visible.value))
function startArrange() {
  orderIds.value = [...rows.value].sort(byCatalogOrder).map((r) => r.id)
  arranging.value = true
}
function dragOver(row: Row) {
  if (!dragId.value || dragId.value === row.id) return
  const list = orderIds.value.filter((id) => id !== dragId.value)
  list.splice(list.indexOf(row.id) + (orderIds.value.indexOf(dragId.value) < orderIds.value.indexOf(row.id) ? 1 : 0), 0, dragId.value)
  orderIds.value = list
}
async function saveArrange() {
  savingOrder.value = true
  try {
    await api("/api/v1/campaign-order", { method: "PUT", body: { ids: orderIds.value } })
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    arranging.value = false
    sortMode.value = "order"
    toast({ tone: "success", title: "Đã lưu thứ tự chiến dịch" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được thứ tự") })
  } finally {
    savingOrder.value = false
  }
}

// Category rail scrolling
const rail = ref<HTMLElement | null>(null)
const canLeft = ref(false)
const canRight = ref(false)
function measureRail() {
  const el = rail.value
  if (!el) return
  canLeft.value = el.scrollLeft > 2
  canRight.value = el.scrollLeft + el.clientWidth < el.scrollWidth - 2
}
function scrollRail(dir: number) {
  rail.value?.scrollBy({ left: dir * Math.max(240, (rail.value?.clientWidth ?? 600) * 0.7), behavior: "smooth" })
}
watch(categories, () => nextTick(measureRail))
onMounted(() => {
  window.addEventListener("resize", measureRail)
  nextTick(measureRail)
})
onBeforeUnmount(() => window.removeEventListener("resize", measureRail))

// Promo slider
const slides = computed(() => banners.data.value?.data ?? [])
// Frame shape and slide timing, set by an admin in the banner dialog.
type BannerStyle = { ratio_w: number; ratio_h: number; max_height: number; interval: number }
const styleQuery = useQuery({ queryKey: ["/api/v1/catalog-banner-style"], queryFn: () => api<{ data: BannerStyle }>("/api/v1/catalog-banner-style") })
const bannerStyle = computed<BannerStyle>(() => styleQuery.data.value?.data ?? { ratio_w: 4, ratio_h: 1, max_height: 0, interval: 6 })
const promoRatio = computed(() => bannerStyle.value.ratio_w / bannerStyle.value.ratio_h)
const promoStyle = computed(() => ({ "--promo-ratio": String(promoRatio.value), "--promo-max": bannerStyle.value.max_height ? `${bannerStyle.value.max_height}px` : "none" }))
const slide = ref(0)
let timer = 0
function go(step: number) {
  const n = slides.value.length
  if (n) slide.value = (slide.value + step + n) % n
}
function pause() {
  window.clearInterval(timer)
}
function restart() {
  window.clearInterval(timer)
  const every = bannerStyle.value.interval
  if (slides.value.length > 1 && every > 0) timer = window.setInterval(() => go(1), every * 1000)
}
watch(slides, () => {
  if (slide.value >= slides.value.length) slide.value = 0
  restart()
})
watch(() => bannerStyle.value.interval, restart)
onMounted(restart)
onBeforeUnmount(() => window.clearInterval(timer))
function isExternal(link: string) {
  return /^https?:\/\//.test(link)
}

// Banner management (admin)
const bannerOpen = ref(false)
const bannerLink = ref("")
const bannerBusy = ref(false)
// Adding or re-fitting a banner: pick a picture, fit it in the frame (BannerCropper), then upload exactly that part.
const crop = ref<{ src: string; replace?: string } | null>(null)
async function pickBanner(event: Event) {
  const input = event.target as HTMLInputElement
  const picked = input.files?.[0]
  input.value = ""
  if (!picked) return
  let file: File
  try {
    file = await normalizeImage(picked)
  } catch (err) {
    return toast({ tone: "error", title: errorMessage(err, "Không đọc được ảnh") })
  }
  crop.value = { src: URL.createObjectURL(file) }
  if (file.type === "image/gif") { // an animated GIF goes up as it is (cutting it would freeze it); it fills the frame
    toast({ tone: "info", title: "GIF được giữ nguyên chuyển động", description: "Ảnh tự phủ kín khung; nên làm đúng tỉ lệ khung." })
    await uploadCropped(file)
  }
}
function refit(b: Banner) {
  crop.value = { src: b.image_url, replace: b.id }
}
function closeCrop() {
  if (crop.value?.src.startsWith("blob:")) URL.revokeObjectURL(crop.value.src)
  crop.value = null
}
async function uploadCropped(blob: Blob) {
  if (!crop.value) return
  bannerBusy.value = true
  try {
    const body = new FormData()
    const gif = blob.type === "image/gif"
    body.set("file", new File([blob], gif ? "banner.gif" : "banner.jpg", { type: gif ? "image/gif" : "image/jpeg" }))
    const replace = crop.value.replace
    if (!replace) body.set("link_url", bannerLink.value.trim())
    const res = await fetch(replace ? `/api/v1/catalog-banners/${replace}/image` : "/api/v1/catalog-banners", { method: replace ? "PUT" : "POST", credentials: "include", body })
    const payload = await res.json().catch(() => ({}))
    if (!res.ok) throw new ApiError(res.status, payload?.error?.code ?? "error", payload?.error?.message ?? "Không tải được banner")
    client.setQueryData(["/api/v1/catalog-banners"], payload)
    if (!replace) bannerLink.value = ""
    toast({ tone: "success", title: replace ? "Đã căn lại banner" : "Đã thêm banner" })
    closeCrop()
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không tải được banner") })
  } finally {
    bannerBusy.value = false
  }
}

// Frame settings form
const ratioPresets = [
  { w: 3, h: 1, label: "3:1" }, { w: 4, h: 1, label: "4:1" }, { w: 5, h: 1, label: "5:1" },
  { w: 6, h: 1, label: "6:1" }, { w: 15, h: 2, label: "7,5:1 (mỏng)" }, { w: 16, h: 9, label: "16:9" },
]
const styleForm = reactive({ ratio_w: 4, ratio_h: 1, max_height: 0, interval: 6 })
watch(() => styleQuery.data.value?.data, (v) => { if (v) Object.assign(styleForm, v) }, { immediate: true })
const styleBusy = ref(false)
async function saveStyle() {
  styleBusy.value = true
  try {
    const res = await api<{ data: BannerStyle }>("/api/v1/catalog-banner-style", { method: "PUT", body: { ratio_w: Number(styleForm.ratio_w), ratio_h: Number(styleForm.ratio_h), max_height: Number(styleForm.max_height) || 0, interval: Number(styleForm.interval) || 0 } })
    client.setQueryData(["/api/v1/catalog-banner-style"], res)
    toast({ tone: "success", title: "Đã lưu khung banner" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  } finally {
    styleBusy.value = false
  }
}
const formRatio = computed(() => (Number(styleForm.ratio_w) || 1) / (Number(styleForm.ratio_h) || 1))
async function removeBanner(id: string) {
  bannerBusy.value = true
  try {
    const res = await api<{ data: Banner[] }>(`/api/v1/catalog-banners/${id}`, { method: "DELETE" })
    client.setQueryData(["/api/v1/catalog-banners"], res)
    toast({ tone: "success", title: "Đã gỡ banner" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không gỡ được banner") })
  } finally {
    bannerBusy.value = false
  }
}
// Industry management (admin)
const industryOpen = ref(false)
const industryBusy = ref(false)
const iconFor = ref("")
const newIndustry = ref({ name: "", icon: "tag" })
const names = ref<Record<string, string>>({})
watch(industryOpen, (open) => {
  if (open) names.value = Object.fromEntries(categories.value.map((it) => [it.id, it.name]))
})
async function industryCall(path: string, method: string, body?: unknown, done?: string) {
  industryBusy.value = true
  try {
    const res = await api<{ data: Industry[] }>(path, { method, body })
    client.setQueryData(["/api/v1/catalog-industries"], res)
    names.value = Object.fromEntries(res.data.map((it) => [it.id, it.name]))
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    if (done) toast({ tone: "success", title: done })
    return true
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được ngành hàng") })
    return false
  } finally {
    industryBusy.value = false
  }
}
async function addIndustry() {
  const name = newIndustry.value.name.trim()
  if (!name) return
  if (await industryCall("/api/v1/catalog-industries", "POST", { name, icon: newIndustry.value.icon }, "Đã thêm ngành hàng")) newIndustry.value = { name: "", icon: "tag" }
}
function renameIndustry(it: Industry) {
  const name = (names.value[it.id] ?? "").trim()
  if (!name || name === it.name) {
    names.value[it.id] = it.name
    return
  }
  if (category.value === it.name) category.value = name
  industryCall(`/api/v1/catalog-industries/${it.id}`, "PUT", { name, icon: it.icon }, "Đã đổi tên")
}
function setIcon(it: Industry, icon: string) {
  iconFor.value = ""
  industryCall(`/api/v1/catalog-industries/${it.id}`, "PUT", { name: it.name, icon })
}
function moveIndustry(index: number, step: number) {
  const ids = categories.value.map((it) => it.id)
  const to = index + step
  if (to < 0 || to >= ids.length) return
  ;[ids[index], ids[to]] = [ids[to], ids[index]]
  industryCall("/api/v1/catalog-industries/order", "PUT", { ids })
}
const confirmDelete = ref("")
function deleteIndustry(it: Industry) {
  if (confirmDelete.value !== it.id) {
    confirmDelete.value = it.id
    return
  }
  confirmDelete.value = ""
  if (category.value === it.name) category.value = ""
  industryCall(`/api/v1/catalog-industries/${it.id}`, "DELETE", undefined, "Đã xóa ngành hàng")
}

function banner(row: Row) {
  return String(row.offer?.thumb_url || row.offer?.banner_url || "")
}
</script>
<template>
  <MobileCampaigns v-if="phone" />
  <div v-else class="offer-catalog">
    <section v-if="slides.length" class="offer-promo" :style="promoStyle" @mouseenter="pause" @mouseleave="restart">
      <div class="offer-promo__track" :style="{ transform: `translateX(-${slide * 100}%)` }">
        <template v-for="(b, i) in slides" :key="b.id">
          <NuxtLink v-if="b.link_url" :to="b.link_url" :external="isExternal(b.link_url)" :target="isExternal(b.link_url) ? '_blank' : undefined" class="offer-promo__slide">
            <img :src="b.image_url" alt="" loading="eager" decoding="async" />
          </NuxtLink>
          <div v-else class="offer-promo__slide"><img :src="b.image_url" alt="" loading="eager" decoding="async" /></div>
        </template>
      </div>
      <template v-if="slides.length > 1">
        <button type="button" class="offer-promo__nav offer-promo__nav--prev" aria-label="Banner trước" @click="go(-1); restart()"><ChevronLeft :size="18" /></button>
        <button type="button" class="offer-promo__nav offer-promo__nav--next" aria-label="Banner sau" @click="go(1); restart()"><ChevronRight :size="18" /></button>
        <div class="offer-promo__dots">
          <button v-for="(b, i) in slides" :key="b.id" type="button" :aria-label="`Banner ${i + 1}`" :aria-current="i === slide" @click="slide = i; restart()" />
        </div>
      </template>
      <button v-if="manage" type="button" class="offer-tool offer-promo__manage" @click="bannerOpen = true"><Settings2 :size="15" /> Banner</button>
    </section>
    <button v-else-if="manage && banners.isSuccess.value" type="button" class="offer-promo-empty" @click="bannerOpen = true">
      <ImagePlus :size="22" /> Chưa có banner quảng bá · bấm để thêm
    </button>

    <section v-if="categories.length" class="offer-cats">
      <button v-if="canLeft" type="button" class="offer-cats__arrow offer-cats__arrow--prev" aria-label="Cuộn trái" @click="scrollRail(-1)"><ChevronLeft :size="18" /></button>
      <div ref="rail" class="offer-cats__rail" @scroll.passive="measureRail">
        <button v-for="it in categories" :key="it.id" type="button" class="offer-cats__item" :aria-pressed="category === it.name" @click="pickCategory(it.name)">
          <component :is="industryIcon(it.icon)" :size="30" :stroke-width="1.5" />
          <span>{{ it.name }}</span>
        </button>
      </div>
      <button v-if="canRight" type="button" class="offer-cats__arrow offer-cats__arrow--next" aria-label="Cuộn phải" @click="scrollRail(1)"><ChevronRight :size="18" /></button>
      <button v-if="manage" type="button" class="offer-tool offer-cats__manage" @click="industryOpen = true"><Settings2 :size="14" /> Ngành hàng</button>
    </section>
    <button v-else-if="manage && industries.isSuccess.value" type="button" class="offer-promo-empty offer-promo-empty--cats" @click="industryOpen = true">
      <LayoutGrid :size="22" /> Chưa có ngành hàng · bấm để thêm
    </button>
    <hr class="offer-catalog__rule" />

    <div class="offer-catalog__head">
      <h1>Chiến dịch</h1>
      <button v-if="category" type="button" class="offer-chip" @click="category = ''">{{ category }} <X :size="14" /></button>
      <span class="offer-catalog__grow" />
      <template v-if="manage">
        <button v-if="!arranging" type="button" class="offer-arrange" @click="startArrange"><ArrowUpDown :size="16" /> Sắp xếp</button>
        <template v-else>
          <span class="offer-arrange__hint">Kéo thả thẻ để đổi thứ tự</span>
          <button type="button" class="offer-arrange" @click="arranging = false">Hủy</button>
          <button type="button" class="offer-create" :disabled="savingOrder" @click="saveArrange">Lưu thứ tự</button>
        </template>
      </template>
      <NuxtLink v-if="manage && !arranging && can('projects.manage')" to="/partner/projects/tools" class="offer-arrange">Kiểm tra nguồn đơn</NuxtLink>
      <CampaignSetupDialog v-if="manage && !arranging && !locked" v-model:open="createOpen">
        <template #trigger><button type="button" class="offer-create"><Plus :size="16" /> Tạo chiến dịch</button></template>
      </CampaignSetupDialog>
    </div>
    <div v-if="!arranging" class="offer-sort" role="group" aria-label="Sắp xếp chiến dịch">
      <button
        v-for="item in sorts"
        :key="item.id"
        type="button"
        :aria-pressed="sortMode === item.id"
        @click="sortMode = item.id"
      >
        {{ item.label }}
      </button>
    </div>

    <p v-if="sortMode === 'rating' && !rows.some((r) => r.rating?.count)" class="offer-note-line">Chưa có chiến dịch nào được đánh giá, danh sách đang xếp theo mới nhất.</p>

    <LoadingState v-if="campaigns.isPending.value" />
    <ErrorState v-else-if="error" :title="error" body="Thử tải lại trang." />
    <section v-else-if="shown.length" class="offer-grid" :class="{ 'offer-grid--arrange': arranging }">
      <NuxtLink
        v-for="(row, i) in shown"
        :key="String(row.id)"
        class="offer-card"
        :class="{ 'offer-card--feat': !arranging && tags(row).glow, 'offer-card--drag': dragId === row.id }"
        :to="campaignPath(row)"
        :draggable="arranging ? 'true' : undefined"
        @click="arranging && $event.preventDefault()"
        @dragstart="dragId = row.id"
        @dragover.prevent="dragOver(row)"
        @dragend="dragId = ''"
      >
        <div class="offer-card__art">
          <img v-if="banner(row)" :src="banner(row)" :alt="String(row.name)" loading="lazy" draggable="false" />
          <span v-else class="offer-card__empty"><ImageOff :size="26" />Chưa có ảnh</span>
          <span v-if="arranging" class="offer-card__num">{{ i + 1 }}</span>
          <template v-else>
            <CardEffect v-if="tags(row).effect" :kind="tags(row).effect" />
            <span v-if="tags(row).fresh" class="offer-flag offer-flag--new"><i />MỚI</span>
            <span v-if="tags(row).hot" class="offer-flag offer-flag--hot"><span class="offer-flame">🔥</span>HOT</span>
            <span v-else-if="tags(row).featured" class="offer-flag offer-flag--star">⭐ NỔI BẬT</span>
          </template>
          <span v-if="row.status && row.status !== 'active'" class="offer-card__paused">Tạm dừng</span>
        </div>
        <p v-if="tags(row).chips.some((c) => !['hot', 'new'].includes(c.key) && !(c.key === 'featured' && !tags(row).hot)) || row.offer?.badge" class="offer-card__tags">
          <CampaignTags :chips="tags(row).chips" :skip="tags(row).hot ? ['hot', 'new'] : ['hot', 'new', 'featured']" small />
          <span v-if="row.offer?.badge" class="offer-speed"><Zap :size="13" /> {{ row.offer.badge }}</span>
        </p>
        <h2 class="offer-card__name">{{ row.name }}</h2>
        <p class="offer-card__meta">
          <span v-if="row.rating?.count" class="offer-card__rated"><Star :size="14" /> {{ new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 1 }).format(row.rating.avg) }} ({{ row.rating.count }})</span>
          <span v-else><Star :size="14" /> Chưa có đánh giá</span>
          <span><UserRound :size="14" /> {{ formatCount(row.participants) }}</span>
        </p>
        <p class="offer-card__pay" :class="{ 'offer-card__pay--gold': !arranging && tags(row).topPay }">Hoa hồng <strong>{{ myRates.headline(row.id, row.commission, row.offer?.commission_rates).text }}</strong></p>
      </NuxtLink>
    </section>
    <EmptyState v-else :title="category ? 'Không có chiến dịch trong danh mục này' : 'Chưa có chiến dịch'" :body="category ? 'Chọn danh mục khác hoặc bỏ lọc.' : 'Chiến dịch được thêm qua API sẽ hiện ở đây.'" />

    <Dialog v-if="manage" :open="industryOpen" @update:open="industryOpen = $event">
      <DialogContent title="Ngành hàng" description="Thanh ngành hàng trên trang Chiến dịch. Đổi tên thì chiến dịch đang gắn ngành đó đổi theo. Xóa thì các chiến dịch đó được gỡ ngành.">
        <div class="offer-inds">
          <p v-if="!categories.length" class="offer-muted">Chưa có ngành hàng nào.</p>
          <div v-for="(it, i) in categories" :key="it.id" class="offer-inds__row">
            <div class="offer-inds__icon">
              <button type="button" class="offer-inds__pick" :aria-label="'Đổi icon ' + it.name" :aria-expanded="iconFor === it.id" @click="iconFor = iconFor === it.id ? '' : it.id">
                <component :is="industryIcon(it.icon)" :size="20" />
              </button>
              <div v-if="iconFor === it.id" class="offer-inds__grid">
                <button v-for="ic in industryIcons" :key="ic.key" type="button" :title="ic.label" :aria-pressed="ic.key === it.icon" @click="setIcon(it, ic.key)"><component :is="ic.icon" :size="18" /></button>
              </div>
            </div>
            <Input v-model="names[it.id]" maxlength="80" :disabled="industryBusy" @blur="renameIndustry(it)" @keydown.enter.prevent="($event.target as HTMLInputElement).blur()" />
            <button type="button" class="offer-icon offer-icon--plain" aria-label="Lên" :disabled="industryBusy || i === 0" @click="moveIndustry(i, -1)"><ArrowUp :size="15" /></button>
            <button type="button" class="offer-icon offer-icon--plain" aria-label="Xuống" :disabled="industryBusy || i === categories.length - 1" @click="moveIndustry(i, 1)"><ArrowDown :size="15" /></button>
            <button type="button" class="offer-icon" :class="{ 'offer-icon--confirm': confirmDelete === it.id }" :aria-label="confirmDelete === it.id ? 'Bấm lần nữa để xóa' : 'Xóa'" :title="confirmDelete === it.id ? 'Bấm lần nữa để xóa' : 'Xóa'" :disabled="industryBusy" @click="deleteIndustry(it)">
              <Trash2 :size="15" /><span v-if="confirmDelete === it.id">Xóa?</span>
            </button>
          </div>
          <form class="offer-inds__row offer-inds__new" @submit.prevent="addIndustry">
            <div class="offer-inds__icon">
              <button type="button" class="offer-inds__pick" aria-label="Chọn icon" :aria-expanded="iconFor === 'new'" @click="iconFor = iconFor === 'new' ? '' : 'new'">
                <component :is="industryIcon(newIndustry.icon)" :size="20" />
              </button>
              <div v-if="iconFor === 'new'" class="offer-inds__grid">
                <button v-for="ic in industryIcons" :key="ic.key" type="button" :title="ic.label" :aria-pressed="ic.key === newIndustry.icon" @click="newIndustry.icon = ic.key; iconFor = ''"><component :is="ic.icon" :size="18" /></button>
              </div>
            </div>
            <Input v-model="newIndustry.name" placeholder="Tên ngành hàng mới" maxlength="80" />
            <Button type="submit" :disabled="industryBusy || !newIndustry.name.trim()"><Plus :size="15" /> Thêm</Button>
          </form>
        </div>
      </DialogContent>
    </Dialog>

    <Dialog v-if="manage" :open="bannerOpen" @update:open="bannerOpen = $event">
      <DialogContent title="Banner quảng bá" description="Khung, thời gian chuyển và danh sách banner trên cùng trang Chiến dịch. Tối đa 8 banner." size="lg">
        <BannerCropper v-if="crop" :src="crop.src" :ratio="promoRatio" :busy="bannerBusy" @done="uploadCropped" @cancel="closeCrop" />
        <div v-else class="offer-banners">
          <fieldset class="offer-bstyle">
            <legend>Khung &amp; thời gian</legend>
            <div class="offer-bstyle__presets" role="group" aria-label="Tỉ lệ khung">
              <button v-for="p in ratioPresets" :key="p.label" type="button" :aria-pressed="styleForm.ratio_w * p.h === styleForm.ratio_h * p.w" @click="styleForm.ratio_w = p.w; styleForm.ratio_h = p.h">{{ p.label }}</button>
            </div>
            <div class="offer-bstyle__grid">
              <Field label="Rộng (tỉ lệ hoặc px)"><Input v-model.number="styleForm.ratio_w" type="number" min="1" /></Field>
              <Field label="Cao (tỉ lệ hoặc px)"><Input v-model.number="styleForm.ratio_h" type="number" min="1" /></Field>
              <Field label="Cao tối đa (px, 0 = không giới hạn)"><Input v-model.number="styleForm.max_height" type="number" min="0" max="1200" /></Field>
              <Field label="Mỗi banner hiện (giây, 0 = không tự chuyển)"><Input v-model.number="styleForm.interval" type="number" min="0" max="60" /></Field>
            </div>
            <div class="offer-bstyle__preview" :style="{ aspectRatio: String(formRatio) }"><span>Khung {{ styleForm.ratio_w }}:{{ styleForm.ratio_h }} · ảnh nên làm 3840 × {{ Math.round(3840 / formRatio) }} px (tối thiểu 2400 px ngang để nét trên màn Retina)</span></div>
            <div><Button type="button" :disabled="styleBusy" @click="saveStyle">{{ "Lưu khung" }}</Button></div>
          </fieldset>
          <div v-for="b in slides" :key="b.id" class="offer-banners__item">
            <img :src="b.image_url" alt="" :style="{ aspectRatio: String(promoRatio) }" />
            <span>{{ b.link_url || "Không gắn link" }}</span>
            <div class="offer-banners__acts">
              <button type="button" class="offer-ghost" :disabled="bannerBusy" @click="refit(b)">Căn lại</button>
              <button type="button" class="offer-icon" aria-label="Gỡ banner" :disabled="bannerBusy" @click="removeBanner(b.id)"><Trash2 :size="15" /></button>
            </div>
          </div>
          <p v-if="!slides.length" class="offer-muted">Chưa có banner nào.</p>
          <Field label="Link khi bấm (tùy chọn)"><Input v-model="bannerLink" placeholder="/campaigns/… hoặc https://…" /></Field>
          <label class="offer-ghost offer-banners__add" :class="{ 'is-busy': bannerBusy }">
            <ImagePlus :size="15" /> Chọn ảnh, căn vào khung rồi thêm
            <input type="file" accept="image/*,.heic,.heif" hidden :disabled="bannerBusy || slides.length >= 8" @change="pickBanner" />
          </label>
        </div>
      </DialogContent>
    </Dialog>
  </div>
</template>
