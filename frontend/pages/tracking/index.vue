<script setup lang="ts">
import { Copy, Share2 } from "lucide-vue-next"
import { artColors, tileColors, tileText } from "~/lib/aurora"
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { h } from "vue"
import { NuxtLink } from "#components"
import { trackingSchema } from "~/schemas/affiliate"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { statusBadge } from "~/lib/affiliate/present"
import { toast } from "~/stores/toast"

// Tạo link (owner, 2026-10-03): pick the campaign, make the link, done (links carry no names, owner 2026-10-11). The link is the maker's own — only Admin
// and Sale Admin may make one for someone else. Up to 4 working links per campaign; sub ID / UTM are optional.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const MAX = 4
const client = useQueryClient()
const { can, tenant } = useAccess()
const names = useNetworkNames()
const forOthers = computed(() => ["admin", "sale_admin"].includes(String((tenant.context as { role_code?: string } | null)?.role_code ?? "")))
const formError = ref("")
const link = ref("")
type LinkRow = { id: string; code: string; name: string; url: string; campaign_id: string; publisher_id: string; status: string; created_at: string; mine?: boolean }
const links = useQuery({ queryKey: ["/api/v1/tracking-links"], queryFn: () => api<{ data: LinkRow[] }>("/api/v1/tracking-links") })
const campaigns = useQuery({
  queryKey: ["/api/v1/campaigns"],
  queryFn: () => api<{ data: { id: string; name: string; destination_url?: string }[] }>("/api/v1/campaigns"),
})
const publishers = useQuery({
  queryKey: ["/api/v1/publishers"],
  enabled: forOthers,
  queryFn: () => api<{ data: { id: string; name: string; status?: string }[] }>("/api/v1/publishers"),
})
const clicks = useQuery({ queryKey: ["/api/v1/clicks"], queryFn: () => api<{ data: { link_id?: string }[] }>("/api/v1/clicks") })
const { handleSubmit, errors, defineField, isSubmitting, resetForm } = useForm({ validationSchema: toTypedSchema(trackingSchema) })
const [campaignId] = defineField("campaign_id")
const route = useRoute()
// "Tạo link ngay" on an offer page lands here with the campaign already chosen.
if (typeof route.query.campaign === "string" && route.query.campaign) campaignId.value = route.query.campaign
const [publisherId] = defineField("publisher_id")
const [sub1, sub1Attrs] = defineField("sub1")
const [sub2, sub2Attrs] = defineField("sub2")
const [sub3, sub3Attrs] = defineField("sub3")
const [utmSource, utmSourceAttrs] = defineField("utm_source")
const [utmMedium, utmMediumAttrs] = defineField("utm_medium")
const [utmCampaign, utmCampaignAttrs] = defineField("utm_campaign")
const [utmContent, utmContentAttrs] = defineField("utm_content")
const [utmTerm, utmTermAttrs] = defineField("utm_term")
const advanced = ref(false)
// Only campaigns the person has joined and been accepted on (people who make links for others see all).
const joined = useQuery({
  queryKey: ["/api/v1/campaigns-joined"],
  queryFn: () => api<{ data: string[] }>("/api/v1/campaigns-joined"),
  enabled: computed(() => !can("campaigns.manage")),
})
const campaignOptions = computed(() => {
  const all = campaigns.data.value?.data ?? []
  const mine = can("campaigns.manage") ? all : all.filter((row) => (joined.data.value?.data ?? []).includes(row.id))
  return mine.map((row) => ({ value: row.id, label: row.name }))
})
const publisherOptions = computed(() => [{ value: "", label: "Chính tôi" }, ...(publishers.data.value?.data ?? []).filter((p) => p.status !== "disabled").map((row) => ({ value: row.id, label: row.name }))])
// How many working links the chosen person already has on the chosen campaign (shown as x/4).
const used = computed(() => (links.data.value?.data ?? []).filter((l) => l.campaign_id === campaignId.value && l.status === "active" && (publisherId.value ? l.publisher_id === publisherId.value : l.mine)).length)
const full = computed(() => Boolean(campaignId.value) && used.value >= MAX)

const clicksBy = computed(() => {
  const m = new Map<string, number>()
  for (const c of clicks.data.value?.data ?? []) if (c.link_id) m.set(c.link_id, (m.get(c.link_id) ?? 0) + 1)
  return m
})
const showOwner = computed(() => forOthers.value || can("publishers.read"))
const columns = computed(() => {
  // Read here so the table is rebuilt when the clicks arrive.
  const counts = clicksBy.value
  return [
  { id: "url", header: "Link affiliate", accessorFn: (row: Record<string, unknown>) => row.url, cell: (info: { row: { original: Record<string, unknown> } }) => h("code", { class: "text-xs break-all" }, String(info.row.original.url ?? "")) },
  { id: "campaign", header: "Chiến dịch", accessorFn: (row: Record<string, unknown>) => names.campaign(row.campaign_id) },
  ...(showOwner.value ? [{ id: "publisher", header: "Của", accessorFn: (row: Record<string, unknown>) => names.publisher(row.publisher_id) }] : []),
  { id: "clicks", header: "Lượt click", accessorFn: (row: Record<string, unknown>) => counts.get(String(row.id)) ?? 0, cell: (info: { row: { original: Record<string, unknown> } }) => (clicks.isPending.value ? "…" : String(clicksBy.value.get(String(info.row.original.id)) ?? 0)) },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  {
    id: "actions",
    header: "",
    cell: (info: { row: { original: Record<string, unknown> } }) => {
      const row = info.row.original as unknown as LinkRow
      return h("div", { class: "flex flex-wrap gap-2" }, [
        h("button", { type: "button", class: "text-accent", onClick: () => copy(row.url) }, "Sao chép"),
        h("button", { type: "button", class: "text-accent", onClick: () => toggle(row) }, row.status === "active" ? "Tắt" : "Bật"),
        h(NuxtLink, { to: `/deeplink?code=${encodeURIComponent(row.code)}`, class: "text-accent" }, () => "Deeplink"),
      ])
    },
  },
  ]
})
const submit = handleSubmit(async (values) => {
  formError.value = ""
  link.value = ""
  try {
    const body = { ...values, publisher_id: forOthers.value ? values.publisher_id || "" : "" }
    const res = await api<{ data: { url: string } }>("/api/v1/tracking-links", { method: "POST", body })
    link.value = res.data.url
    await client.invalidateQueries({ queryKey: ["/api/v1/tracking-links"] })
    toast({ tone: "success", title: "Đã tạo link" })
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được link")
    toast({ tone: "error", title: formError.value })
  }
})
async function copy(url: string) {
  try {
    await navigator.clipboard.writeText(url)
    toast({ tone: "success", title: "Đã sao chép link" })
  } catch {
    toast({ tone: "error", title: "Không sao chép được link" })
  }
}
async function toggle(row: LinkRow) {
  try {
    await api(`/api/v1/tracking-links/${row.id}`, { method: "PUT", body: { status: row.status === "active" ? "inactive" : "active" } })
    await client.invalidateQueries({ queryKey: ["/api/v1/tracking-links"] })
    toast({ tone: "success", title: row.status === "active" ? "Đã tắt link" : "Đã bật link" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không cập nhật được link") })
  }
}
// Phone screen (owner, 2026-10-09): one card to make a link, then copy / share it with one tap; my links below.
const phone = usePhone()
// Giao diện điện thoại (Aurora): the chosen campaign's picture and what it pays this person, the RD code.
const myRates = useMyRates()
const campRow = computed(() => (campaigns.data.value?.data ?? []).find((c) => c.id === campaignId.value) as (Record<string, unknown> & { id: string; offer?: { thumb_url?: string; banner_url?: string; commission_rates?: never } }) | undefined)
const campCover = computed(() => String(campRow.value?.offer?.thumb_url || campRow.value?.offer?.banner_url || ""))
const campPay = computed(() => { const h = myRates.headline(campaignId.value, campRow.value?.commission, campRow.value?.offer?.commission_rates); return `${h.text}${h.unit}` })
const myRd = computed(() => (tenant.context as { me?: { rd_code?: string } } | null)?.me?.rd_code || "")
const linkList = computed(() => [...(links.data.value?.data ?? [])].sort((a, b) => String(b.created_at).localeCompare(String(a.created_at))))
const linkPager = usePager(linkList, 10)
const canShare = import.meta.client && typeof navigator.share === "function"
async function share(url: string, title?: string) {
  try {
    await navigator.share({ title: title || "Link", url })
  } catch {}
}
function again() {
  link.value = ""
  const keep = campaignId.value
  resetForm()
  campaignId.value = keep
}
</script>
<template>
  <div v-if="phone" class="au tk2" :class="{ 'au--bar': link }">
    <!-- Tạo link giới thiệu, "VIP Aurora" (owner, 2026-10-24, canvas H_Link): the chosen campaign as a picture card,
         what an order pays and how many links run, the link in a box with copy, Chia sẻ / Sao chép docked at the
         bottom, then my links. -->
    <div class="au-glow" style="height: 300px" />
    <AuHead title="Tạo link giới thiệu" back fallback="/campaigns" />
    <div class="au-body">
      <form v-if="can('tracking.manage')" class="tk2__form" @submit="submit">
        <div class="au-art tk2__camp" :style="artColors(names.campaign(campaignId) || 'Chiến dịch')">
          <img v-if="campCover" :src="campCover" alt="" />
          <div class="tk2__campin">
            <span class="au-ini" :style="tileColors(names.campaign(campaignId) || '')">{{ tileText(names.campaign(campaignId) || "?") }}</span>
            <div><span>Chiến dịch</span><b>{{ names.campaign(campaignId) || "Chọn chiến dịch" }}</b></div>
          </div>
        </div>
        <label class="au-field tk2__pick">Chọn chiến dịch
          <Combobox v-model="campaignId" :options="campaignOptions" placeholder="Chọn chiến dịch đã tham gia" />
          <small v-if="errors.campaign_id" class="tk2__err">{{ errors.campaign_id }}</small>
          <small v-else-if="!campaignOptions.length && campaigns.data.value" class="au-muted">Bạn chưa được duyệt chiến dịch nào. Vào <NuxtLink to="/campaigns" class="tk2__a">Chiến dịch</NuxtLink> để đăng ký tham gia.</small>
        </label>
        <label v-if="forOthers" class="au-field">Tạo hộ cho
          <Combobox v-model="publisherId" :options="publisherOptions" placeholder="Chính tôi" />
        </label>
        <div v-if="campaignId" class="au-glass tk2__stats">
          <div><span class="au-muted">Hoa hồng / đơn</span><b class="au-plus">{{ campPay }}</b></div>
          <div><span class="au-muted">Link đang chạy</span><b :class="{ 'tk2__full': full }">{{ used }}/{{ MAX }}</b></div>
        </div>
        <p v-if="full" class="tk2__err">Đã đủ {{ MAX }} link đang chạy — tắt bớt một link để tạo mới.</p>
        <details class="au-card tk2__more" :open="advanced" @toggle="advanced = ($event.target as HTMLDetailsElement).open">
          <summary>Sub ID, UTM <span class="au-muted">(không bắt buộc)</span></summary>
          <div class="tk2__grid">
            <Input v-model="sub1" v-bind="sub1Attrs" placeholder="Sub ID 1" />
            <Input v-model="sub2" v-bind="sub2Attrs" placeholder="Sub ID 2" />
            <Input v-model="sub3" v-bind="sub3Attrs" placeholder="Sub ID 3" />
            <Input v-model="utmSource" v-bind="utmSourceAttrs" placeholder="utm_source" />
            <Input v-model="utmMedium" v-bind="utmMediumAttrs" placeholder="utm_medium" />
            <Input v-model="utmCampaign" v-bind="utmCampaignAttrs" placeholder="utm_campaign" />
            <Input v-model="utmContent" v-bind="utmContentAttrs" placeholder="utm_content" />
            <Input v-model="utmTerm" v-bind="utmTermAttrs" placeholder="utm_term" />
          </div>
        </details>
        <p v-if="formError" class="tk2__err">{{ formError }}</p>
        <section v-if="link" class="au-card">
          <span class="au-muted" style="font-size: 13px; font-weight: 500">Link của bạn</span>
          <div class="tk2__box"><span>{{ link.replace(/^https?:\/\//, "") }}</span><button type="button" class="tk2__copy" aria-label="Sao chép link" @click="copy(link)"><Copy :size="20" /></button></div>
          <span v-if="myRd" class="au-muted tk2__rd">Mã giới thiệu: <b>{{ myRd }}</b></span>
          <button type="button" class="tk2__again" @click="again">Tạo link khác</button>
        </section>
        <button v-if="!link" type="submit" class="au-btn tk2__go" :disabled="isSubmitting || full || !campaignId">Tạo link</button>
      </form>
      <p v-else class="au-empty">Bạn chưa có quyền tạo link.</p>

      <div class="au-h2"><h2>Link của tôi</h2><span class="au-muted">{{ linkList.length }}</span></div>
      <article v-for="l in linkPager.rows" :key="l.id" class="au-card tk2__link" :class="{ 'tk2__link--off': l.status !== 'active' }">
        <div class="tk2__lhead"><b>{{ names.campaign(l.campaign_id) }}</b><span class="au-st" style="--tone: #4ade9b">{{ clicksBy.get(l.id) ?? 0 }} click</span></div>
        <span v-if="showOwner && !l.mine" class="au-muted tk2__owner">{{ names.publisher(l.publisher_id) }}</span>
        <code class="tk2__url">{{ l.url }}</code>
        <div class="tk2__acts">
          <button type="button" class="au-btn au-btn--glass au-btn--sm" @click="copy(l.url)">Sao chép</button>
          <button v-if="canShare" type="button" class="au-btn au-btn--glass au-btn--sm" @click="share(l.url, names.campaign(l.campaign_id))">Chia sẻ</button>
          <NuxtLink :to="`/deeplink?code=${encodeURIComponent(l.code)}`" class="au-btn au-btn--glass au-btn--sm">Deeplink</NuxtLink>
          <button type="button" class="au-btn au-btn--line au-btn--sm" @click="toggle(l)">{{ l.status === "active" ? "Tắt" : "Bật" }}</button>
        </div>
      </article>
      <AuPager :pager="linkPager" />
      <p v-if="links.data.value && !linkList.length" class="au-empty">Chưa có link nào. Tạo link ở trên rồi chia sẻ cho khách.</p>
    </div>
    <Teleport to="body">
    <div v-if="link" class="au-dock">
      <div class="au-dock__two">
        <button v-if="canShare" type="button" class="au-btn au-btn--glass" @click="share(link, names.campaign(campaignId))"><Share2 :size="18" />Chia sẻ</button>
        <button type="button" class="au-btn" :style="canShare ? '' : 'grid-column: 1 / -1'" @click="copy(link)"><Copy :size="18" />Sao chép link</button>
      </div>
    </div>
    </Teleport>
  </div>
  <RecordPage v-else title="Tạo link" module="tracking" path="/api/v1/tracking-links" :columns="columns" description="Chọn chiến dịch rồi tạo link. Mỗi chiến dịch tối đa 4 link đang chạy." search campaigns>
    <template #before>
      <Card class="tl">
        <form v-if="can('tracking.manage')" class="tl__form" @submit="submit">
          <Field label="Chiến dịch" :error="errors.campaign_id">
            <Combobox v-model="campaignId" :options="campaignOptions" placeholder="Chọn chiến dịch đã tham gia" />
          </Field>
          <Field v-if="forOthers" label="Tạo hộ cho">
            <Combobox v-model="publisherId" :options="publisherOptions" placeholder="Chính tôi" />
          </Field>
          <div class="tl__actions">
            <Button v-if="!link" type="submit" :disabled="isSubmitting || full">Tạo link</Button>
            <Button v-else type="button" variant="outline" @click="again">Tạo link khác</Button>
            <span v-if="campaignId" class="tl__count" :class="{ 'tl__count--full': full }">{{ used }}/{{ MAX }} link đang chạy{{ full ? " — tắt bớt một link để tạo mới" : "" }}</span>
          </div>
          <details class="tl__more" :open="advanced" @toggle="advanced = ($event.target as HTMLDetailsElement).open">
            <summary>Tùy chọn thêm: Sub ID, UTM (không bắt buộc)</summary>
            <div class="tl__grid">
              <Field label="Sub ID 1" :error="errors.sub1"><Input v-model="sub1" v-bind="sub1Attrs" /></Field>
              <Field label="Sub ID 2" :error="errors.sub2"><Input v-model="sub2" v-bind="sub2Attrs" /></Field>
              <Field label="Sub ID 3" :error="errors.sub3"><Input v-model="sub3" v-bind="sub3Attrs" /></Field>
              <Field label="utm_source" :error="errors.utm_source"><Input v-model="utmSource" v-bind="utmSourceAttrs" /></Field>
              <Field label="utm_medium" :error="errors.utm_medium"><Input v-model="utmMedium" v-bind="utmMediumAttrs" /></Field>
              <Field label="utm_campaign" :error="errors.utm_campaign"><Input v-model="utmCampaign" v-bind="utmCampaignAttrs" /></Field>
              <Field label="utm_content" :error="errors.utm_content"><Input v-model="utmContent" v-bind="utmContentAttrs" /></Field>
              <Field label="utm_term" :error="errors.utm_term"><Input v-model="utmTerm" v-bind="utmTermAttrs" /></Field>
            </div>
          </details>
          <Alert v-if="formError" tone="danger" :title="formError" />
        </form>
        <p v-else class="text-sm text-muted">Bạn chưa có quyền tạo link.</p>
        <div v-if="link" class="tl__done">
          <span class="font-medium">Link của bạn</span>
          <code>{{ link }}</code>
          <Button size="sm" type="button" @click="copy(link)">Sao chép</Button>
        </div>
      </Card>
    </template>
  </RecordPage>
</template>
<style scoped>
.tl { display: grid; gap: 12px; padding: 16px; }
.tl__form { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; align-items: end; }
.tl__actions { grid-column: 1 / -1; display: flex; flex-wrap: wrap; align-items: center; gap: 12px; }
.tl__count { font-size: .86rem; color: var(--hub-muted, var(--color-body-subtle)); }
.tl__count--full { color: #b45309; font-weight: 600; }
.tl__more { grid-column: 1 / -1; padding: 10px 14px; border: 1px dashed var(--color-border-default); border-radius: 12px; }
.tl__more summary { cursor: pointer; font-size: .88rem; font-weight: 600; }
.tl__grid { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; margin-top: 12px; }
.tl__done { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding: 10px 14px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 8%, transparent); font-size: .9rem; }
.tl__done code { min-width: 0; word-break: break-all; }
.mt { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; }
.mt > * { min-width: 0; }
.mt__title { margin: 0; font-size: 1.35rem; font-weight: 700; color: var(--hub-text, var(--color-heading)); }
.mt--x { padding-top: 0 !important; }
.mt__card { display: grid; gap: 14px; padding: 18px; border-radius: 24px; margin-top: -50px; position: relative; z-index: 2; }
.mt__field { display: grid; gap: 6px; font-size: 13.5px; font-weight: 600; color: var(--hub-text, var(--color-heading)); }
.mt__field em { font-style: normal; font-weight: 400; color: var(--hub-muted, var(--color-body-subtle)); }
.mt__field :deep(input), .mt__field :deep(button) { min-height: 46px; font-size: 16px; }
.mt__hint { margin: 0; font-size: 12.5px; font-weight: 400; color: var(--hub-muted, var(--color-body-subtle)); }
.mt__err { margin: 0; font-size: 13px; color: #dc2626; }
.mt__more summary { font-size: 13.5px; font-weight: 600; color: var(--hub-accent, #1557d4); cursor: pointer; }
.mt__grid { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; margin-top: 10px; }
.mt__count { margin: 0; font-size: 13px; color: var(--hub-muted, var(--color-body-subtle)); }
.mt__count--full { color: #b45309; font-weight: 600; }
.mt__go { width: 100%; min-height: 52px; border: 0; border-radius: 16px; background: var(--mx-grad); box-shadow: 0 10px 22px rgba(162, 75, 255, .3); color: #fff; font: inherit; font-size: 16px; font-weight: 700; cursor: pointer; }
.mt__go:disabled { opacity: .5; }
.mt__go--ghost { background: color-mix(in srgb, var(--hub-accent, #1557d4) 12%, transparent); color: var(--hub-accent, #1557d4); }
.mt__done { display: grid; gap: 8px; padding: 12px; border-radius: 14px; background: color-mix(in srgb, var(--hub-accent, #1557d4) 8%, transparent); }
.mt__done small { font-size: 12px; color: var(--hub-muted, var(--color-body-subtle)); }
.mt__done code { font-size: 13px; word-break: break-all; color: var(--hub-text, var(--color-heading)); }
.mt__done-actions { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.mt__done-actions .mt__go { min-height: 46px; font-size: 15px; }
.mt__again { justify-self: center; border: 0; background: transparent; color: var(--hub-accent, #1557d4); font: inherit; font-weight: 600; padding: 6px 10px; }
.mt__h2 { display: flex; align-items: center; gap: 8px; margin: 8px 0 0; font-size: 1rem; font-weight: 700; color: var(--hub-text, var(--color-heading)); }
.mt__h2 span { font-size: 12px; padding: 2px 8px; border-radius: 999px; background: color-mix(in srgb, var(--hub-accent, #1557d4) 12%, transparent); color: var(--hub-accent, #1557d4); }
.mt__link { display: grid; gap: 6px; padding: 16px; border-radius: 24px; background: var(--mx-card); box-shadow: var(--mx-shadow); }
.mt__link--off { opacity: .55; }
.mt__link header { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.mt__link-name { font-size: 15px; font-weight: 700; color: var(--hub-text, var(--color-heading)); }
.mt__clicks { flex-shrink: 0; font-size: 12px; font-weight: 600; padding: 2px 8px; border-radius: 999px; background: color-mix(in srgb, #16a34a 12%, transparent); color: #16a34a; }
.mt__link-camp { font-size: 12.5px; color: var(--hub-muted, var(--color-body-subtle)); }
.mt__url { font-size: 12px; word-break: break-all; color: var(--hub-text, var(--color-heading)); opacity: .8; }
.mt__link-actions { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 4px; }
.mt__link-actions > * { min-height: 38px; padding: 0 14px; display: inline-flex; align-items: center; border-radius: 999px; border: 1px solid var(--hub-line, var(--color-border-default)); background: transparent; color: var(--hub-accent, #1557d4); font: inherit; font-size: 13.5px; font-weight: 600; text-decoration: none; cursor: pointer; }
.mt__link-actions .mt__toggle { margin-left: auto; color: var(--hub-muted, var(--color-body-subtle)); }
.mt__empty { margin: 0; padding: 24px 16px; text-align: center; font-size: 14px; color: var(--hub-muted, var(--color-body-subtle)); border-radius: 16px; border: 1px dashed var(--hub-line, var(--color-border-default)); }
@media (max-width: 900px) { .tl__form { grid-template-columns: minmax(0, 1fr); } .tl__grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>

<style>
.tk2__form { display: grid; gap: 14px; }
.tk2__camp { height: 108px; border-radius: 20px; display: flex; align-items: flex-end; }
.tk2__campin { position: relative; z-index: 1; display: flex; align-items: center; gap: 12px; width: 100%; padding: 14px; background: linear-gradient(180deg, rgba(7, 6, 15, 0), rgba(7, 6, 15, .55)); }
.tk2__campin > div { display: grid; flex: 1; min-width: 0; }
.tk2__campin span:not(.au-ini) { font-size: 12px; opacity: .9; }
.tk2__campin b { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tk2__pick { margin-top: -4px; }
.tk2__stats { display: grid; grid-template-columns: 1fr 1fr; border-radius: 18px; }
.tk2__stats > div { display: grid; gap: 2px; padding: 12px 14px; }
.tk2__stats > div + div { border-left: 1px solid var(--au-sep); }
.tk2__stats span { font-size: 12px; }
.tk2__stats b { font-size: 20px; font-weight: 600; }
.tk2__full { color: var(--au-red); }
.tk2__err { margin: 0; font-size: 13px; color: var(--au-red); }
.tk2__a { color: var(--au-cyan) !important; font-weight: 600; }
.tk2__more summary { cursor: pointer; font-size: 14px; font-weight: 500; }
.tk2__grid { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; margin-top: 12px; }
.tk2__box { display: flex; align-items: center; gap: 8px; height: 54px; margin-top: 10px; padding: 0 4px 0 14px; border-radius: 14px; background: rgba(124, 92, 255, .16); border: 1px solid rgba(124, 92, 255, .4); }
.tk2__box span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 14px; font-weight: 500; }
.tk2__copy { display: grid; place-items: center; width: 46px; height: 46px; border: 0; background: transparent; color: var(--au-text); cursor: pointer; }
.tk2__rd { display: block; margin-top: 10px; font-size: 12px; }
.tk2__rd b { color: var(--au-text); }
.tk2__again { margin-top: 10px; padding: 0; border: 0; background: none; color: var(--au-cyan); font: inherit; font-size: 13px; font-weight: 600; cursor: pointer; }
.tk2__go { width: 100%; }
.tk2__link { display: grid; gap: 8px; }
.tk2__link--off { opacity: .55; }
.tk2__lhead { display: flex; align-items: center; gap: 8px; }
.tk2__lhead b { flex: 1; min-width: 0; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tk2__owner { font-size: 12px; }
.tk2__url { padding: 10px 12px; border-radius: 12px; background: rgba(255, 255, 255, .05); font-size: 12.5px; color: var(--au-soft); overflow-wrap: anywhere; }
.tk2__acts { display: flex; flex-wrap: wrap; gap: 8px; }
</style>
