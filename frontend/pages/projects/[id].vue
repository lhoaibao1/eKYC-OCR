<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { ExternalLink, Pause, Pencil, Play, Plus, Trash2 } from "lucide-vue-next"
import { useQueryClient } from "@tanstack/vue-query"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"
import { api, ApiError } from "~/lib/api/client"
import { localizeMessage } from "~/lib/copy"
import { statusLabel } from "~/lib/affiliate/present"
import { offerPayout } from "~/lib/affiliate/offer"
import { parseLink, sampleLink } from "~/lib/affiliate/partnerLink"
import CampaignSetupDialog from "~/components/campaign/CampaignSetupDialog.vue"
import PostbackSetupCard from "~/components/campaign/PostbackSetupCard.vue"
import ProjectConfigCard from "~/components/campaign/ProjectConfigCard.vue"
import BillingCard from "~/components/campaign/BillingCard.vue"
import StatusMapCard from "~/components/campaign/StatusMapCard.vue"

// The project page is where its campaign is configured (owner, 2026-10-01): settings and partner link, postback
// (macros, link, statuses, what arrived) and partner lead macros → report fields. Usually one campaign per project;
// when there are several, a picker chooses which one is being set up.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const route = useRoute()
const { can } = useAccess()
const param = computed(() => String(route.params.id))
// Opened by the campaign's code (/partner/projects/TINVAY) or, from old links, by the project's system id.
const code = useCampaignCode(param)
const id = computed(() => (code.byCode.value ? String(code.found.value?.project_id ?? "") : param.value))
const project = useQuery({
  queryKey: computed(() => ["/api/v1/projects", id.value]),
  enabled: computed(() => Boolean(id.value)),
  queryFn: () => api<{ data: Record<string, unknown> }>(`/api/v1/projects/${id.value}`),
})
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/campaigns") })
const advertisers = useQuery({ queryKey: ["/api/v1/advertisers"], queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/advertisers") })
const row = computed(() => project.data.value?.data)
const advertiser = computed(() => advertisers.data.value?.data.find((item) => item.id === row.value?.advertiser_id))
const own = computed(() => (campaigns.data.value?.data ?? []).filter((item) => item.project_id === id.value))
const picked = ref("")
watch(own, (list) => {
  if (list.some((c) => c.id === picked.value)) return
  const want = code.found.value?.id
  picked.value = String((want && list.find((c) => c.id === want)?.id) || list[0]?.id || "")
}, { immediate: true })
// An old address with the system id becomes the code address.
watch(own, (list) => {
  if (!code.byCode.value && list.length === 1 && list[0]?.slug) navigateTo({ path: `/partner/projects/${encodeURIComponent(String(list[0].slug))}`, query: route.query }, { replace: true })
})
const campaign = useQuery({
  queryKey: computed(() => ["/api/v1/campaigns", picked.value]),
  enabled: computed(() => Boolean(picked.value)),
  queryFn: () => api<{ data: Record<string, unknown> }>(`/api/v1/campaigns/${picked.value}`),
})
const c = computed(() => campaign.data.value?.data)
const link = computed(() => parseLink(String(c.value?.destination_url ?? "")))
const tabs = [
  { key: "settings", label: "Cài đặt & link" },
  { key: "postback", label: "Postback" },
  { key: "statuses", label: "Trạng thái" },
  { key: "billing", label: "Doanh thu & đối soát" },
  // Partner fields, API sync and report columns come from the project's config file (owner, 2026-10-02): shown,
  // not mapped by hand.
  { key: "config", label: "Cấu hình" },
]
const wanted = route.query.tab === "sync" || route.query.tab === "macros" ? "config" : route.query.tab
const tab = ref(typeof wanted === "string" && tabs.some((t) => t.key === wanted) ? wanted : "settings")
watch(tab, (t) => navigateTo({ query: { ...route.query, tab: t } }, { replace: true }))
const editOpen = ref(false)
const addOpen = ref(false)
const manage = computed(() => can("campaigns.manage"))
const error = computed(() => (code.query.isError.value ? `Không có chiến dịch mã “${param.value}”.` : project.error.value instanceof ApiError ? localizeMessage(project.error.value.message) : project.isError.value ? "Không mở được dự án." : ""))
const client = useQueryClient()
const busy = ref(false)
// Off = paused: links stop sending traffic and postbacks are refused; everything recorded stays.
async function toggle() {
  if (!c.value) return
  const next = c.value.status === "active" ? "paused" : "active"
  if (next === "paused" && !window.confirm("Tắt chiến dịch? Link của Publisher ngừng chạy và đơn mới đối tác báo về bị từ chối cho tới khi bật lại. Đơn đã có vẫn được cập nhật trạng thái.")) return
  busy.value = true
  try {
    await api(`/api/v1/campaigns/${c.value.id}/status`, { method: "POST", body: { status: next } })
    await campaign.refetch()
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    toast({ tone: "success", title: next === "paused" ? "Đã tắt chiến dịch" : "Đã bật lại chiến dịch" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không đổi được trạng thái") })
  } finally {
    busy.value = false
  }
}
async function remove() {
  if (!window.confirm(`Xóa dự án “${row.value?.name}” và chiến dịch của nó? Không hoàn tác được. Dự án đã có click hoặc đơn thì không xóa được — hãy tắt.`)) return
  busy.value = true
  try {
    await api(`/api/v1/projects/${id.value}`, { method: "DELETE" })
    await client.invalidateQueries({ queryKey: ["/api/v1/projects"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    toast({ tone: "success", title: "Đã xóa dự án" })
    await navigateTo("/partner/projects")
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  } finally {
    busy.value = false
  }
}
// Which report this project's leads feed (owner, 2026-10-02): the orders report, or Lead & Deeplink (FE Credit).
const reportQuery = useQuery({
  queryKey: computed(() => ["/api/v1/projects", id.value, "report"]),
  enabled: computed(() => Boolean(id.value)),
  queryFn: () => api<{ data: { report: string; file?: string } }>(`/api/v1/projects/${id.value}/report`),
})
const reportOptions = [{ value: "orders", label: "Báo cáo Đơn hàng / Lead" }, { value: "deeplink", label: "Báo cáo Lead & Deeplink (tách riêng)" }]
async function setReport(v: string) {
  try {
    await api(`/api/v1/projects/${id.value}/report`, { method: "PUT", body: { report: v } })
    await reportQuery.refetch()
    await client.invalidateQueries({ queryKey: ["/api/v1/conversions"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/leads"] })
    await client.invalidateQueries({ queryKey: ["/api/v1/deeplink-leads"] })
    toast({ tone: "success", title: v === "deeplink" ? "Lead dự án này giờ ở Báo cáo → Lead & Deeplink" : "Lead dự án này giờ ở Báo cáo Đơn hàng / Lead" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được") })
  }
}
const eligibility = (v: unknown) => (v === "open" ? "Tự do — đăng ký là chạy" : "Cần duyệt từng Publisher")
</script>
<template>
  <div class="prj">
    <ErrorState v-if="error" :title="error" body="Không hiển thị dự án thay thế." />
    <LoadingState v-else-if="!id || project.isPending.value" />
    <template v-else-if="row">
      <header class="prj__top">
        <div>
          <NuxtLink to="/partner/projects" class="prj__back">← Dự án</NuxtLink>
          <h1>{{ row.name }} <span v-if="c?.slug" class="prj__code">{{ c.slug }}</span></h1>
          <p class="prj__meta">
            <span v-if="advertiser">Advertiser: <NuxtLink :to="`/partner/advertisers/${advertiser.id}`">{{ advertiser.name }}</NuxtLink></span>
            <span v-if="c">Trạng thái: <b>{{ statusLabel(c.status) }}</b></span>
            <span v-if="c">Publisher nhận: <b>{{ offerPayout(c.commission) }}</b></span>
          </p>
        </div>
        <div class="prj__acts">
          <Select v-if="own.length > 1" v-model="picked" :options="own.map((x) => ({ value: String(x.id), label: String(x.name) }))" placeholder="" />
          <button v-if="c && manage" type="button" class="prj__ghost" :class="c.status === 'active' ? 'prj__ghost--warn' : 'prj__ghost--ok'" :disabled="busy" @click="toggle">
            <Pause v-if="c.status === 'active'" :size="14" /><Play v-else :size="14" /> {{ c.status === "active" ? "Tắt chiến dịch" : "Bật lại" }}
          </button>
          <button v-if="manage && can('projects.manage')" type="button" class="prj__ghost prj__ghost--danger" :disabled="busy" @click="remove"><Trash2 :size="14" /> Xóa</button>
          <NuxtLink v-if="c" :to="campaignPath(c)" class="prj__ghost"><ExternalLink :size="14" /> Trang offer</NuxtLink>
          <CampaignSetupDialog v-if="manage" v-model:open="addOpen" :project-id="id" @saved="(nid) => (picked = nid)">
            <template #trigger><button type="button" class="prj__ghost"><Plus :size="14" /> {{ own.length ? "Thêm chiến dịch" : "Thiết lập chiến dịch" }}</button></template>
          </CampaignSetupDialog>
        </div>
      </header>

      <section v-if="campaigns.isSuccess.value && !own.length" class="nova-card prj__empty">
        <h2>Dự án chưa có cấu hình chiến dịch</h2>
        <p>Bấm “Thiết lập chiến dịch” để nhập link đối tác và hoa hồng, sau đó cấu hình postback ở đây.</p>
      </section>

      <template v-else-if="c">
        <nav class="prj__tabs" role="tablist">
          <button v-for="t in tabs" :key="t.key" type="button" role="tab" :aria-selected="tab === t.key" @click="tab = t.key">{{ t.label }}</button>
        </nav>

        <section v-if="tab === 'settings'" class="nova-card prj__card">
          <header class="prj__card-head">
            <h2>Cài đặt chiến dịch</h2>
            <CampaignSetupDialog v-if="manage" v-model:open="editOpen" :campaign="c" @saved="campaign.refetch()">
              <template #trigger><button type="button" class="prj__btn"><Pencil :size="14" /> Sửa</button></template>
            </CampaignSetupDialog>
          </header>
          <div class="prj__report">
            <span>Lead của dự án hiện ở</span>
            <b v-if="reportQuery.data.value?.data.file">{{ reportOptions.find((o) => o.value === reportQuery.data.value?.data.report)?.label }}</b>
            <Select v-else :model-value="reportQuery.data.value?.data.report ?? 'orders'" :options="reportOptions" placeholder="" :disabled="!manage" @update:model-value="setReport(String($event))" />
            <small v-if="reportQuery.data.value?.data.file" class="prj__muted">theo file cấu hình</small>
          </div>
          <dl class="prj__dl">
            <div><dt>Tên chiến dịch</dt><dd>{{ c.name }}</dd></div>
            <div><dt>Mã chiến dịch</dt><dd><code class="prj__code">{{ c.slug }}</code></dd></div>
            <div><dt>Publisher tham gia</dt><dd>{{ eligibility(c.eligibility) }}</dd></div>
            <div><dt>Mình trả Publisher</dt><dd>{{ offerPayout(c.commission) }}</dd></div>
            <div><dt>Đối tác trả mình</dt><dd>{{ offerPayout({ publisher: (c.commission as { advertiser?: unknown })?.advertiser }) }}</dd></div>
            <div class="prj__wide"><dt>Link đối tác</dt><dd><code>{{ link.partner || "—" }}</code></dd></div>
            <div class="prj__wide"><dt>Tham số gắn thêm</dt><dd>
              <span v-for="p in link.params" :key="p.name" class="prj__chip"><code>{{ p.name }}</code> = {{ p.value }}</span>
              <span v-if="link.utm" class="prj__chip">UTM của từng link</span>
              <span v-if="!link.params.length && !link.utm">—</span>
            </dd></div>
            <div class="prj__wide"><dt>Ví dụ link đối tác nhận</dt><dd><code>{{ c.destination_url ? sampleLink(String(c.destination_url)) : "—" }}</code></dd></div>
          </dl>
        </section>

        <PostbackSetupCard v-else-if="tab === 'postback'" :project-id="id" :campaign="c" />
        <BillingCard v-else-if="tab === 'billing'" :project-id="id" />
        <StatusMapCard v-else-if="tab === 'statuses'" :project-id="id" />
        <ProjectConfigCard v-else :key="id" :project-id="id" />
      </template>
    </template>
  </div>
</template>
<style scoped>
.prj { display: grid; gap: 16px; }
.prj :deep(svg) { display: inline-block !important; vertical-align: -2px; }
.prj__top { display: flex; justify-content: space-between; align-items: flex-end; gap: 16px; flex-wrap: wrap; }
.prj__top h1 { margin: 4px 0 0; font-size: 1.6rem; font-weight: 600; }
.prj__back { color: var(--hub-muted, var(--color-body-subtle)); font-size: .88rem; text-decoration: none; }
.prj__meta { display: flex; flex-wrap: wrap; gap: 6px 18px; margin: 6px 0 0; font-size: .9rem; color: var(--hub-muted, var(--color-body-subtle)); }
.prj__meta a { color: var(--hub-accent, #6d4aff); }
.prj__meta b { color: var(--color-heading, inherit); font-weight: 600; }
.prj__acts { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.prj__ghost, .prj__btn { display: inline-flex; align-items: center; gap: 6px; padding: 7px 14px; border: 1px solid var(--color-border-default); border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .86rem; cursor: pointer; text-decoration: none; }
.prj__ghost:disabled { opacity: .5; cursor: default; }
.prj__ghost--warn { color: #b45309; border-color: rgba(180, 83, 9, .35); }
.prj__ghost--ok { color: #15803d; border-color: rgba(21, 128, 61, .35); }
.prj__ghost--danger { color: #dc2626; border-color: rgba(220, 38, 38, .35); }
.prj__tabs { display: flex; gap: 4px; padding: 4px; border-radius: 999px; background: color-mix(in srgb, currentColor 5%, transparent); justify-self: start; }
.prj__tabs button { padding: 8px 16px; border: 0; border-radius: 999px; background: transparent; color: inherit; font: inherit; font-size: .9rem; cursor: pointer; }
.prj__tabs button[aria-selected="true"] { background: var(--hub-accent, #6d4aff); color: #fff !important; font-weight: 600; }
.prj__card { display: grid; gap: 14px; }
.prj__card-head { display: flex; justify-content: space-between; align-items: center; }
.prj__card-head h2, .prj__empty h2 { margin: 0; font-size: 1.08rem; font-weight: 600; color: inherit; }
.prj__empty p { margin: 6px 0 0; color: var(--hub-muted, var(--color-body-subtle)); }
.prj__report { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; padding: 10px 14px; border-radius: 12px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 6%, transparent); font-size: .9rem; }
.prj__report > :last-child { min-width: 300px; }
.prj__dl { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px 24px; margin: 0; }
.prj__dl dt { font-size: .78rem; text-transform: uppercase; letter-spacing: .03em; color: var(--hub-muted, var(--color-body-subtle)); }
.prj__dl dd { margin: 4px 0 0; font-size: .95rem; }
.prj__dl code { font-size: .82rem; word-break: break-all; }
.prj__wide { grid-column: 1 / -1; }
.prj__muted { color: var(--hub-muted, var(--color-body-subtle)); font-size: .82rem; }
.prj__code { display: inline-block; padding: 2px 10px; border-radius: 8px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: .8em; font-weight: 600; vertical-align: middle; }
.prj__chip { display: inline-flex; gap: 4px; align-items: center; margin: 0 6px 4px 0; padding: 3px 10px; border-radius: 999px; background: color-mix(in srgb, var(--hub-accent, #6d4aff) 10%, transparent); font-size: .84rem; }
@media (max-width: 720px) { .prj__dl { grid-template-columns: minmax(0, 1fr); } }
</style>
