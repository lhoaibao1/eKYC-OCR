<script setup lang="ts">
import CampaignTags from "~/components/campaign/CampaignTags.vue"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { ArrowDown, ArrowUp, ArrowUpDown, LayoutGrid, Link2, Search, UserRound, Zap } from "lucide-vue-next"
import { byCatalogOrder, cardTags } from "~/lib/affiliate/catalogTags"
import CardEffect from "~/components/campaign/CardEffect.vue"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { industryIcon, sameCategory, type Industry, type OfferRate } from "~/lib/affiliate/offer"
import { shortPay, toneVar, type Tone } from "~/lib/mx"
import { toast } from "~/stores/toast"

// Chiến dịch on a phone, "VIP Aurora" (owner, 2026-10-24, canvas H_Campaigns): search, the categories and "Đã tham
// gia" as chips, one glass card per campaign — its picture (a colour block until one is uploaded) with category and
// name, the full name, what this person earns per order and Lấy link / Đăng ký. Before: approved concept H1, 2026-10-09. Real data only: covers are the campaign's own picture
// (a colour block until one is uploaded), "Đang hot" are the campaigns with the most members, the commission is
// what this person earns (Khoán hoa hồng), the button follows their registration.
type Row = Record<string, unknown> & { id: string; name: string; status?: string; participants?: number; created_at?: string; hot?: boolean; position?: number; offer?: { banner_url?: string; thumb_url?: string; category?: string; badge?: string; commission_rates?: OfferRate[] } }
const client = useQueryClient()
const { can } = useAccess()
const manage = computed(() => can("campaigns.manage"))
const myRates = useMyRates()
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Row[] }>("/api/v1/campaigns") })
const industries = useQuery({ queryKey: ["/api/v1/catalog-industries"], queryFn: () => api<{ data: Industry[] }>("/api/v1/catalog-industries") })
const memberships = useQuery({ queryKey: ["/api/v1/campaigns-membership"], queryFn: () => api<{ data: Record<string, string> }>("/api/v1/campaigns-membership") })
const rows = computed(() => (campaigns.data.value?.data ?? []).filter((r) => r.status !== "archived"))
const tones: Tone[] = ["orange", "blue", "green", "pink", "teal", "red", "violet"]
const cats = computed(() => (industries.data.value?.data ?? []).map((it, i) => ({ ...it, tone: tones[i % tones.length]! })))

const q = ref("")
const category = ref("")
const sort = ref<"order" | "new" | "pay" | "people">("order")
const cover = (r: Row) => String(r.offer?.thumb_url || r.offer?.banner_url || "")
const pay = (r: Row) => {
  const h = myRates.headline(r.id, r.commission, r.offer?.commission_rates)
  return `${h.text}${h.unit}`
}
const payValue = (r: Row) => {
  const n = Number(pay(r).replace(/[^\d]/g, ""))
  return Number.isFinite(n) ? n : 0
}
const filtered = computed(() => {
  const needle = q.value.trim().toLocaleLowerCase("vi")
  return rows.value.filter((r) => (!category.value || sameCategory(String(r.offer?.category || ""), category.value)) && (!needle || String(r.name).toLocaleLowerCase("vi").includes(needle)))
})
// Tags and the effect of each card: chosen by the admin per campaign in "Sửa nội dung" (lib/affiliate/catalogTags.ts).
const tags = (r: Row) => cardTags(r)
// "Đang hot": the campaigns the admin marked HOT / Nổi bật / Hoa hồng cao first, then the most joined.
const hot = computed(() => {
  const rank = (r: Row) => (tags(r).hot ? 4 : tags(r).featured ? 3 : tags(r).topPay ? 2 : 0) + ((Number(r.participants) || 0) > 0 ? 1 : 0)
  return [...rows.value].filter((r) => rank(r) > 0).sort((a, b) => rank(b) - rank(a) || (Number(b.participants) || 0) - (Number(a.participants) || 0)).slice(0, 6)
})
const list = computed(() => {
  const l = [...filtered.value]
  if (sort.value === "people") return l.sort((a, b) => (Number(b.participants) || 0) - (Number(a.participants) || 0))
  if (sort.value === "pay") return l.sort((a, b) => payValue(b) - payValue(a))
  if (sort.value === "order") return l.sort(byCatalogOrder)
  return l.sort((a, b) => String(b.created_at ?? "").localeCompare(String(a.created_at ?? "")))
})
const state = (r: Row) => (manage.value ? "approved" : memberships.data.value?.data?.[r.id] ?? "")
const paused = (r: Row) => r.status && r.status !== "active"

// Sắp xếp (owner, 2026-10-10): on a phone the admin moves a campaign up or down.
const arranging = ref(false)
const orderIds = ref<string[]>([])
const savingOrder = ref(false)
const arranged = computed(() => orderIds.value.map((id) => rows.value.find((r) => r.id === id)).filter((r): r is Row => Boolean(r)))
const shown = computed(() => (arranging.value ? arranged.value : list.value))
function startArrange() {
  orderIds.value = [...rows.value].sort(byCatalogOrder).map((r) => r.id)
  arranging.value = true
}
function move(r: Row, step: number) {
  const list = [...orderIds.value]
  const i = list.indexOf(r.id)
  const j = i + step
  if (i < 0 || j < 0 || j >= list.length) return
  list.splice(i, 1)
  list.splice(j, 0, r.id)
  orderIds.value = list
}
async function saveArrange() {
  savingOrder.value = true
  try {
    await api("/api/v1/campaign-order", { method: "PUT", body: { ids: orderIds.value } })
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    arranging.value = false
    sort.value = "order"
    toast({ tone: "success", title: "Đã lưu thứ tự chiến dịch" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được thứ tự") })
  } finally {
    savingOrder.value = false
  }
}

const joining = ref("")
async function join(r: Row) {
  joining.value = r.id
  try {
    const res = await api<{ data: { status: string } }>(`/api/v1/campaigns/${r.id}/join`, { method: "POST", body: {} })
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns-membership"] })
    toast({ tone: "success", title: res.data.status === "approved" ? "Đã tham gia — tạo link được rồi" : "Đã đăng ký, chờ duyệt" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đăng ký được") })
  } finally {
    joining.value = ""
  }
}
import { artColors } from "~/lib/aurora"
const joinedOnly = ref(false)
const allCards = computed(() => (arranging.value ? arranged.value : list.value.filter((r) => !joinedOnly.value || state(r) === "approved")))
const cardPager = usePager(allCards, 10)
watch([q, category, joinedOnly], () => cardPager.reset())
const shownCards = computed(() => (arranging.value ? allCards.value : cardPager.rows))
const cards = allCards
</script>

<template>
  <div class="au mc2">
    <div class="au-glow" style="height: 300px" />
    <AuHead title="Chiến dịch">
      <button v-if="manage && !arranging" type="button" class="au-round" aria-label="Sắp xếp chiến dịch" @click="startArrange"><ArrowUpDown :size="18" /></button>
    </AuHead>
    <div class="au-bar">
    <div class="au-tools"><label class="au-search"><Search :size="18" /><input v-model="q" type="text" inputmode="search" enterkeyhint="search" autocomplete="off" autocorrect="off" spellcheck="false" placeholder="Tìm chiến dịch" aria-label="Tìm chiến dịch" /></label></div>
    <div v-if="arranging" class="au-tools mc2__arr">
      <span class="au-muted">Bấm ↑ ↓ để đổi thứ tự</span>
      <button type="button" class="au-btn au-btn--glass au-btn--sm" @click="arranging = false">Hủy</button>
      <button type="button" class="au-btn au-btn--sm" :disabled="savingOrder" @click="saveArrange">Lưu</button>
    </div>
    <div v-else class="au-chips" role="group" aria-label="Lọc chiến dịch">
      <button type="button" class="au-chip" :aria-pressed="!category && !joinedOnly" @click="category = ''; joinedOnly = false">Tất cả</button>
      <button v-for="c in cats" :key="c.id" type="button" class="au-chip" :aria-pressed="category === c.name" @click="category = category === c.name ? '' : c.name; joinedOnly = false">{{ c.name }}</button>
      <button v-if="!manage" type="button" class="au-chip" :aria-pressed="joinedOnly" @click="joinedOnly = !joinedOnly; category = ''">Đã tham gia</button>
    </div>
    </div>
    <div class="au-body mc2__list">
      <article v-for="(r, i) in shownCards" :key="r.id" class="au-glass mc2__card">
        <NuxtLink :to="campaignPath(r)" class="au-art mc2__art" :style="artColors(r.name)" :aria-label="r.name">
          <img v-if="cover(r)" :src="cover(r)" alt="" loading="lazy" />
          <span v-if="cover(r)" class="au-art__shade" />
          <span class="au-art__text"><small>{{ r.offer?.category || "Chiến dịch" }}</small><b>{{ r.name }}</b></span>
          <span class="mc2__flags">
            <span v-if="arranging" class="mc2__flag">{{ i + 1 }}</span>
            <template v-else>
              <span v-if="tags(r).hot" class="mc2__flag mc2__flag--hot">HOT</span>
              <span v-if="tags(r).fresh" class="mc2__flag">MỚI</span>
              <span v-if="paused(r)" class="mc2__flag">Tạm dừng</span>
            </template>
          </span>
        </NuxtLink>
        <div class="mc2__foot">
          <div class="mc2__info"><b>{{ r.name }}</b><span class="au-muted">Hoa hồng <b class="au-plus">{{ pay(r) }}</b> / đơn</span></div>
          <span v-if="arranging" class="mc2__moves">
            <button type="button" class="au-round" aria-label="Lên" :disabled="i === 0" @click="move(r, -1)"><ArrowUp :size="18" /></button>
            <button type="button" class="au-round" aria-label="Xuống" :disabled="i === cards.length - 1" @click="move(r, 1)"><ArrowDown :size="18" /></button>
          </span>
          <template v-else>
            <NuxtLink v-if="state(r) === 'approved' && !paused(r)" :to="`/tracking?campaign=${r.id}`" class="au-btn au-btn--sm">Lấy link</NuxtLink>
            <span v-else-if="state(r) === 'pending'" class="au-st" style="--tone: #ffc857">Chờ duyệt</span>
            <span v-else-if="state(r) === 'rejected'" class="au-st" style="--tone: #ff7a8a">Không được duyệt</span>
            <button v-else-if="!paused(r)" type="button" class="au-btn au-btn--sm" :disabled="joining === r.id" @click="join(r)">Đăng ký</button>
          </template>
        </div>
      </article>
      <AuPager v-if="!arranging" :pager="cardPager" />
      <p v-if="campaigns.data.value && !allCards.length" class="au-empty">Không có chiến dịch nào{{ q ? ` khớp “${q}”` : "" }}.</p>
    </div>
  </div>
</template>

<style scoped>
.mc2__arr { align-items: center; }
.mc2__arr > span { flex: 1; font-size: 13px; }
.mc2__list { gap: 14px; padding-top: 4px; }
.mc2__card { display: block; overflow: hidden; border-radius: 22px; }
.mc2__art { display: block; height: 136px; text-decoration: none; }
.mc2__art .au-art__text small { font-size: 12px; opacity: .9; }
.mc2__art .au-art__text b { font-size: 24px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mc2__flags { position: absolute; right: 12px; top: 12px; z-index: 1; display: flex; gap: 6px; }
.mc2__flag { padding: 3px 9px; border-radius: 99px; background: rgba(7, 6, 15, .55); border: 1px solid rgba(255, 255, 255, .25); font-size: 11px; font-weight: 600; }
.mc2__flag--hot { background: linear-gradient(135deg, #ff7a2f, #ff3d57); border-color: transparent; }
.mc2__foot { display: flex; align-items: center; gap: 10px; padding: 12px 14px; }
.mc2__info { display: grid; flex: 1; min-width: 0; }
.mc2__info > b { font-size: 14px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.mc2__info > span { font-size: 13px; }
.mc2__info > span b { font-weight: 600; }
.mc2__moves { display: flex; gap: 8px; }
</style>
