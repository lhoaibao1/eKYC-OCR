<script setup lang="ts">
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

// Tạo link (owner, 2026-10-03): pick the campaign, name the link, done. The link is the maker's own — only Admin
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
const [name, nameAttrs] = defineField("name")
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
  { accessorKey: "name", header: "Tên link", cell: (info: { getValue: () => unknown }) => h("span", { class: "font-medium" }, String(info.getValue() || "—")) },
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
function again() {
  link.value = ""
  const keep = campaignId.value
  resetForm()
  campaignId.value = keep
}
</script>
<template>
  <RecordPage title="Tạo link" module="tracking" path="/api/v1/tracking-links" :columns="columns" description="Chọn chiến dịch, đặt tên link (vd. Facebook, Zalo nhóm) rồi tạo. Mỗi chiến dịch tối đa 4 link đang chạy." search campaigns>
    <template #before>
      <Card class="tl">
        <form v-if="can('tracking.manage')" class="tl__form" @submit="submit">
          <Field label="Chiến dịch" :error="errors.campaign_id">
            <Combobox v-model="campaignId" :options="campaignOptions" placeholder="Chọn chiến dịch đã tham gia" />
          </Field>
          <Field label="Tên link (không bắt buộc)" :error="errors.name">
            <Input v-model="name" v-bind="nameAttrs" maxlength="60" placeholder="VD: Facebook, Zalo nhóm, TikTok" />
          </Field>
          <Field v-if="forOthers" label="Tạo hộ cho">
            <Combobox v-model="publisherId" :options="publisherOptions" placeholder="Chính tôi" />
          </Field>
          <div class="tl__actions">
            <Button v-if="!link" type="submit" :disabled="isSubmitting || full">{{ isSubmitting ? "Đang tạo…" : "Tạo link" }}</Button>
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
@media (max-width: 900px) { .tl__form { grid-template-columns: minmax(0, 1fr); } .tl__grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
</style>
