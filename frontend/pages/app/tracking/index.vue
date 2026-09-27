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

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const { can } = useAccess()
const names = useNetworkNames()
const formError = ref("")
const link = ref("")
const campaigns = useQuery({
  queryKey: ["/api/v1/campaigns"],
  queryFn: () => api<{ data: { id: string; name: string; destination_url?: string }[] }>("/api/v1/campaigns"),
})
const publishers = useQuery({
  queryKey: ["/api/v1/publishers"],
  queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/publishers"),
})
const clicks = useQuery({
  queryKey: ["/api/v1/clicks"],
  queryFn: () => api<{ data: { campaign_id?: string; publisher_id?: string }[] }>("/api/v1/clicks"),
})
const conversions = useQuery({
  queryKey: ["/api/v1/conversions"],
  queryFn: () => api<{ data: { campaign_id?: string; publisher_id?: string }[] }>("/api/v1/conversions"),
})
const { handleSubmit, errors, defineField, isSubmitting, resetForm } = useForm({ validationSchema: toTypedSchema(trackingSchema) })
const [campaignId] = defineField("campaign_id")
const [publisherId] = defineField("publisher_id")
const [sub1, sub1Attrs] = defineField("sub1")
const [sub2, sub2Attrs] = defineField("sub2")
const [sub3, sub3Attrs] = defineField("sub3")
const [utmSource, utmSourceAttrs] = defineField("utm_source")
const [utmMedium, utmMediumAttrs] = defineField("utm_medium")
const [utmCampaign, utmCampaignAttrs] = defineField("utm_campaign")
const [utmContent, utmContentAttrs] = defineField("utm_content")
const [utmTerm, utmTermAttrs] = defineField("utm_term")
const destination = computed(() => campaigns.data.value?.data.find((row) => row.id === campaignId.value)?.destination_url || "")
const campaignOptions = computed(() => (campaigns.data.value?.data ?? []).map((row) => ({ value: row.id, label: row.name })))
const publisherOptions = computed(() => (publishers.data.value?.data ?? []).map((row) => ({ value: row.id, label: row.name })))

function trackPath(code: string) {
  return `/api/v1/track/${code}`
}
function countFor(campaign: unknown, publisher: unknown, rows: { campaign_id?: string; publisher_id?: string }[] | undefined) {
  return (rows ?? []).filter((row) => row.campaign_id === campaign && row.publisher_id === publisher).length
}
const columns = [
  { accessorKey: "code", header: "Mã ngắn", cell: (info: { getValue: () => unknown }) => h("span", { class: "font-medium" }, String(info.getValue() ?? "")) },
  { id: "url", header: "Link affiliate", accessorFn: (row: Record<string, unknown>) => trackPath(String(row.code ?? "")) },
  { id: "campaign", header: "Chiến dịch", accessorFn: (row: Record<string, unknown>) => names.campaign(row.campaign_id) },
  { id: "publisher", header: "Publisher", accessorFn: (row: Record<string, unknown>) => names.publisher(row.publisher_id) },
  {
    id: "clicks",
    header: "Lượt click",
    accessorFn: (row: Record<string, unknown>) => (clicks.isPending.value ? "…" : countFor(row.campaign_id, row.publisher_id, clicks.data.value?.data)),
  },
  {
    id: "conversions",
    header: "Chuyển đổi",
    accessorFn: (row: Record<string, unknown>) => (conversions.isPending.value ? "…" : countFor(row.campaign_id, row.publisher_id, conversions.data.value?.data)),
  },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  {
    id: "actions",
    header: "",
    cell: (info: { row: { original: Record<string, unknown> } }) => {
      const code = String(info.row.original.code ?? "")
      const id = String(info.row.original.id ?? "")
      const status = String(info.row.original.status ?? "")
      const path = trackPath(code)
      return h("div", { class: "flex flex-wrap gap-1" }, [
        h("button", { type: "button", class: "text-accent", onClick: () => copy(path) }, "Sao chép"),
        h("a", { href: path, target: "_blank", rel: "noreferrer", class: "text-accent", title: "Mở trình theo dõi và ghi một lượt click" }, "Mở"),
        can("tracking.manage")
          ? h("button", { type: "button", class: "text-accent", onClick: () => toggle(id, status) }, status === "active" ? "Tắt" : "Bật")
          : null,
        h(NuxtLink, { to: `/app/deeplink?code=${encodeURIComponent(code)}`, class: "text-accent" }, () => "Deeplink"),
      ])
    },
  },
]
const submit = handleSubmit(async (values) => {
  formError.value = ""
  link.value = ""
  try {
    const res = await api<{ data: { code: string } }>("/api/v1/tracking-links", { method: "POST", body: values })
    link.value = trackPath(res.data.code)
    await client.invalidateQueries({ queryKey: ["/api/v1/tracking-links"] })
    toast({ tone: "success", title: "Đã tạo link theo dõi" })
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được link")
    toast({ tone: "error", title: formError.value })
  }
})
async function copy(path: string) {
  const absolute = import.meta.client ? `${location.origin}${path}` : path
  try {
    await navigator.clipboard.writeText(absolute)
    toast({ tone: "success", title: "Đã sao chép link affiliate" })
  } catch {
    toast({ tone: "error", title: "Không sao chép được link" })
  }
}
async function toggle(id: string, status: string) {
  try {
    await api(`/api/v1/tracking-links/${id}`, { method: "PUT", body: { status: status === "active" ? "inactive" : "active" } })
    await client.invalidateQueries({ queryKey: ["/api/v1/tracking-links"] })
    toast({ tone: "success", title: status === "active" ? "Đã tắt link" : "Đã bật link" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không cập nhật được link") })
  }
}
function finish() {
  link.value = ""
  resetForm()
}
</script>
<template>
  <RecordPage
    title="Link theo dõi"
    module="tracking"
    path="/api/v1/tracking-links"
    :columns="columns"
    description="Tạo link affiliate để Publisher chạy. Đích là URL của chiến dịch. Lượt click và chuyển đổi được đếm chung cho chiến dịch và Publisher, vì API danh sách không gắn chúng vào từng mã ngắn."
    search
    campaigns
    publishers
  >
    <template #before>
      <Card class="grid gap-3 p-4">
        <div>
          <p class="text-[11px] font-medium text-accent">Tạo link</p>
          <p class="text-sm font-medium">Chiến dịch → Publisher → đích → sub ID → UTM → tạo</p>
        </div>
        <form v-if="can('tracking.manage')" class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4" @submit="submit">
          <Field label="Chiến dịch" :error="errors.campaign_id">
            <Combobox v-if="campaignOptions.length" v-model="campaignId" :options="campaignOptions" placeholder="Chọn chiến dịch" />
            <Input v-else v-model="campaignId" />
          </Field>
          <Field label="Publisher" :error="errors.publisher_id">
            <Combobox v-if="publisherOptions.length" v-model="publisherId" :options="publisherOptions" placeholder="Chọn Publisher" />
            <Input v-else v-model="publisherId" />
          </Field>
          <Field class="sm:col-span-2" label="Đích">
            <Input :model-value="destination || 'Chọn chiến dịch. Trình theo dõi dùng URL đích của chiến dịch.'" disabled />
          </Field>
          <Field label="Sub ID 1" :error="errors.sub1"><Input v-model="sub1" v-bind="sub1Attrs" /></Field>
          <Field label="Sub ID 2" :error="errors.sub2"><Input v-model="sub2" v-bind="sub2Attrs" /></Field>
          <Field label="Sub ID 3" :error="errors.sub3"><Input v-model="sub3" v-bind="sub3Attrs" /></Field>
          <span class="hidden xl:block" />
          <Field label="Nguồn (utm_source)" :error="errors.utm_source"><Input v-model="utmSource" v-bind="utmSourceAttrs" /></Field>
          <Field label="Kênh (utm_medium)" :error="errors.utm_medium"><Input v-model="utmMedium" v-bind="utmMediumAttrs" /></Field>
          <Field label="Chiến dịch UTM" :error="errors.utm_campaign"><Input v-model="utmCampaign" v-bind="utmCampaignAttrs" /></Field>
          <Field label="Nội dung (utm_content)" :error="errors.utm_content"><Input v-model="utmContent" v-bind="utmContentAttrs" /></Field>
          <Field label="Từ khóa (utm_term)" :error="errors.utm_term"><Input v-model="utmTerm" v-bind="utmTermAttrs" /></Field>
          <div class="flex flex-wrap items-center gap-2 sm:col-span-2 xl:col-span-4">
            <Button v-if="!link" type="submit" :disabled="isSubmitting">Tạo link</Button>
            <Button v-else type="button" variant="outline" @click="finish">Tạo link khác</Button>
            <Alert v-if="formError" tone="danger" :title="formError" />
          </div>
        </form>
        <p v-else class="text-sm text-muted">Bạn xem được danh sách link. Tạo link mới cần quyền tracking.manage.</p>
        <div v-if="link" class="flex flex-wrap items-center gap-2 rounded-md border border-border bg-accent-soft px-3 py-2 text-sm">
          <span class="font-medium">Link affiliate</span>
          <code class="min-w-0 break-all">{{ link }}</code>
          <Button size="sm" type="button" variant="outline" @click="copy(link)">Sao chép</Button>
          <a class="text-accent" :href="link" target="_blank" rel="noreferrer">Mở</a>
        </div>
      </Card>
    </template>
  </RecordPage>
</template>
