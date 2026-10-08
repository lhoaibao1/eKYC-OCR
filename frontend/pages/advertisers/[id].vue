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
import { toast } from "~/stores/toast"

// Advertiser page: a compact header (logo, name, company, AM) and read-only details. Editing happens in a dialog
// opened with "Sửa", so nothing changes by accident.
const orderStatuses = useOrderStatuses()
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Profile = {
  company_name: string; tax_code: string; address: string; website: string
  am_name: string; am_phone: string; am_email: string; am_zalo: string
  logo_url: string; api_url: string; api_pub_id: string; api_auth: string; has_api_key: boolean; api_key_tail: string; note: string
}
const id = computed(() => String(useRoute().params.id))
const { can } = useAccess()
const manage = computed(() => can("advertisers.manage"))
const client = useQueryClient()
const tab = ref("info")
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
const orderCount = computed(() => Number(row.value?.orders) || 0)
const revenue = computed(() => Number(row.value?.sale_amount) || 0)
const payout = computed(() => Number(row.value?.advertiser_payout) || 0)
const error = computed(() => (advertiser.error.value instanceof ApiError ? localizeMessage(advertiser.error.value.message) : advertiser.isError.value ? "Không mở được Advertiser." : ""))
const authLabel: Record<string, string> = { "": "Chưa chọn", "query:token": "Trên đường dẫn (?token=)", "query:api-key": "Trên đường dẫn (?api-key=)", "header:x-api-key": "Header x-api-key", "header:authorization-token": "Authorization: Token", "header:authorization-bearer": "Authorization: Bearer", unknown: "Chưa rõ" }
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
  if (!window.confirm(`Xóa Advertiser “${row.value?.name}”? Không hoàn tác được.`)) return
  try {
    await api(`/api/v1/advertisers/${id.value}`, { method: "DELETE" })
    await client.invalidateQueries({ queryKey: ["/api/v1/advertisers"] })
    toast({ tone: "success", title: "Đã xóa Advertiser" })
    await navigateTo("/partner/advertisers")
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xóa được") })
  }
}
</script>
<template>
  <div class="advp">
    <NuxtLink to="/partner/advertisers" class="advp__back">← Advertiser</NuxtLink>
    <ErrorState v-if="error" :title="error" body="Không hiển thị Advertiser thay thế." />
    <LoadingState v-else-if="advertiser.isPending.value" />
    <template v-else-if="row">
      <section class="advp__hero">
        <div class="advp__band">
          <div v-if="manage" class="advp__acts">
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
          <div><b>{{ orderCount }}</b><span>Đơn</span></div>
          <div><b>{{ formatMinor(revenue) }}</b><span>Doanh số ghi nhận</span></div>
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
                <h3>AM phụ trách</h3>
                <div v-if="p?.am_name || p?.am_phone || p?.am_email" class="advp__am">
                  <span class="advp__avatar">{{ (p?.am_name || "?").trim().split(/\s+/).slice(-1)[0]!.slice(0, 1).toUpperCase() }}</span>
                  <div class="advp__am-id"><b>{{ p?.am_name || "Chưa có tên" }}</b><small>AM phía {{ row.name }}</small></div>
                  <div class="advp__am-acts">
                    <a v-if="p?.am_phone" :href="`tel:${p.am_phone}`" class="advp__round" title="Gọi"><Phone :size="16" /></a>
                    <a v-if="p?.am_email" :href="`mailto:${p.am_email}`" class="advp__round" title="Gửi email"><Mail :size="16" /></a>
                    <a v-if="p?.am_zalo && /^0\d{9}$/.test(p.am_zalo.replace(/\s/g, ''))" :href="`https://zalo.me/${p.am_zalo.replace(/\s/g, '')}`" target="_blank" rel="noopener" class="advp__round" title="Nhắn Zalo"><MessageCircle :size="16" /></a>
                  </div>
                </div>
                <p v-else class="advp__empty">Chưa có thông tin AM. <button v-if="manage" type="button" @click="editOpen = true">Thêm ngay</button></p>
                <ul v-if="p?.am_phone || p?.am_email || p?.am_zalo" class="advp__rows">
                  <li v-if="p?.am_phone"><span class="advp__ic"><Phone :size="15" /></span><div><small>Điện thoại</small><a :href="`tel:${p.am_phone}`">{{ p.am_phone }}</a></div></li>
                  <li v-if="p?.am_email"><span class="advp__ic"><Mail :size="15" /></span><div><small>Email</small><a :href="`mailto:${p.am_email}`">{{ p.am_email }}</a></div></li>
                  <li v-if="p?.am_zalo"><span class="advp__ic"><MessageCircle :size="15" /></span><div><small>Zalo / Telegram</small><span>{{ p.am_zalo }}</span></div></li>
                </ul>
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
          <DataTable :rows="ownProjects" :columns="[{ accessorKey: 'name', header: 'Dự án', cell: (info) => h(NuxtLink, { to: projectPath(info.row.original.id, campaigns.data.value?.data), class: 'text-accent' }, () => String(info.getValue() ?? '')) }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" empty-title="Chưa có dự án" empty-body="Advertiser này chưa có dự án." />
        </TabsContent>
        <TabsContent value="campaigns" class="mt-4">
          <DataTable :rows="ownCampaigns" :columns="[{ accessorKey: 'name', header: 'Chiến dịch', cell: (info) => h(NuxtLink, { to: campaignPath(info.row.original), class: 'text-accent' }, () => String(info.getValue() ?? '')) }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) }]" empty-title="Chưa có chiến dịch" empty-body="Chưa có chiến dịch trên dự án của Advertiser này." />
        </TabsContent>
        <TabsContent value="conversions" class="mt-4">
          <DataTable :rows="ownConversions" :columns="[{ accessorKey: 'external_order_id', header: 'Mã đơn' }, { accessorKey: 'status', header: 'Trạng thái', cell: (info) => orderStatuses.badge(info.row.original) }, { accessorKey: 'sale_amount', header: 'Doanh thu', cell: (info) => formatMinor(Number(info.getValue()) || 0) }]" empty-title="Chưa có chuyển đổi" empty-body="Chưa có chuyển đổi đi qua chiến dịch của Advertiser này." />
        </TabsContent>
        <TabsContent value="payout" class="mt-4">
          <Card class="p-4 text-sm">Hoa hồng đối tác ghi nhận trên toàn bộ đơn trong phạm vi của bạn (gồm cả chờ xử lý, chờ đối soát và từ chối): {{ formatMinor(payout) }}.</Card>
        </TabsContent>
      </Tabs>

      <FormDialog v-if="manage" v-model:open="editOpen" :title="`Sửa ${row.name}`" description="Tên, trạng thái, thông tin công ty, AM và kết nối API." size="lg">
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
.advp { display: grid; gap: 16px; }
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
@media (max-width: 900px) { .advp__info { grid-template-columns: minmax(0, 1fr); } }
@media (max-width: 640px) {
  .advp__stats { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .advp__stats div:nth-child(3) { border-left: 0; }
  .advp__stats div:nth-child(n + 3) { border-top: 1px solid var(--color-border-default); }
  .advp__head { padding: 0 16px; }
  .advp__basics { grid-template-columns: minmax(0, 1fr); }
}
</style>
