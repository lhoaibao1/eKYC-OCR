<script setup lang="ts">
import { useQuery, useQueryClient, useQueries } from "@tanstack/vue-query"
import { useForm } from "vee-validate"
import { toTypedSchema } from "@vee-validate/zod"
import { campaignSchema, membershipSchema, side } from "~/schemas/affiliate"
import { api } from "~/lib/api/client"
import { errorMessage } from "~/lib/feedback"
import { commissionModels, eligibilityOptions, membershipStatuses } from "~/lib/options"
import { h } from "vue"
import { NuxtLink } from "#components"
import { payoutBadge, statusBadge } from "~/lib/affiliate/present"
import { toast } from "~/stores/toast"
import { formatMinor } from "~/lib/format/money"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const client = useQueryClient()
const names = useNetworkNames()
const { can } = useAccess()
const createOpen = ref(false)
const memberOpen = ref(false)
const formError = ref("")
const token = ref("")
const memberError = ref("")
const projects = useRecordOptions("/api/v1/projects", createOpen)
const publishers = useRecordOptions("/api/v1/publishers", memberOpen)
const conversions = useQuery({
  queryKey: ["/api/v1/conversions"],
  queryFn: () => api<{ data: { campaign_id?: string; sale_amount?: number; publisher_commission?: number }[] }>("/api/v1/conversions"),
})
const links = useQuery({
  queryKey: ["/api/v1/tracking-links"],
  queryFn: () => api<{ data: { campaign_id?: string; status?: string }[] }>("/api/v1/tracking-links"),
})
const campaignIds = computed(() => (names.campaigns.data.value?.data ?? []).map((row) => row.id))
const membershipQueries = useQueries({
  queries: computed(() =>
    campaignIds.value.map((id) => ({
      queryKey: ["/api/v1/campaigns", id, "memberships"],
      queryFn: () => api<{ data: { status?: string }[] }>(`/api/v1/campaigns/${id}/memberships`),
      staleTime: 30_000,
    })),
  ),
})
const conversionStats = computed(() => {
  const map = new Map<string, { n: number; sale: number; commission: number }>()
  for (const row of conversions.data.value?.data ?? []) {
    const id = String(row.campaign_id || "")
    if (!id) continue
    const current = map.get(id) ?? { n: 0, sale: 0, commission: 0 }
    current.n += 1
    current.sale += Number(row.sale_amount) || 0
    current.commission += Number(row.publisher_commission) || 0
    map.set(id, current)
  }
  return map
})
function approvedPublishers(id: string) {
  const index = campaignIds.value.indexOf(id)
  const query = index >= 0 ? membershipQueries.value[index] : undefined
  if (!query || query.isPending) return "…"
  if (query.isError) return "—"
  return String((query.data?.data ?? []).filter((row) => row.status === "approved").length)
}
function trackingStatus(id: string) {
  if (links.isPending.value) return "…"
  if (links.isError.value) return "—"
  const rows = (links.data.value?.data ?? []).filter((row) => row.campaign_id === id)
  if (!rows.length) return "Không có link"
  const active = rows.filter((row) => row.status === "active").length
  return active ? `${active} đang chạy` : "Ngừng hoạt động"
}
const columns = [
  {
    accessorKey: "name",
    header: "Chiến dịch",
    cell: (info: { getValue: () => unknown; row: { original: Record<string, unknown> } }) =>
      h(NuxtLink, { to: `/app/campaigns/${info.row.original.id}`, class: "font-medium text-accent" }, () => String(info.getValue() ?? "")),
  },
  { id: "advertiser", header: "Nhà quảng cáo", accessorFn: (row: Record<string, unknown>) => names.advertiserForProject(row.project_id) },
  { id: "project", header: "Dự án", accessorFn: (row: Record<string, unknown>) => names.project(row.project_id) },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "commission", header: "Mức trả", cell: (info: { getValue: () => unknown }) => payoutBadge(info.getValue(), "publisher") },
  { id: "conversions", header: "Chuyển đổi", accessorFn: (row: Record<string, unknown>) => conversionStats.value.get(String(row.id))?.n ?? 0 },
  { id: "revenue", header: "Doanh thu", accessorFn: (row: Record<string, unknown>) => formatMinor(conversionStats.value.get(String(row.id))?.sale ?? 0) },
  { id: "commission_booked", header: "Hoa hồng", accessorFn: (row: Record<string, unknown>) => formatMinor(conversionStats.value.get(String(row.id))?.commission ?? 0) },
  { id: "publishers", header: "Publisher đã duyệt", accessorFn: (row: Record<string, unknown>) => approvedPublishers(String(row.id)) },
  { id: "tracking", header: "Theo dõi", accessorFn: (row: Record<string, unknown>) => trackingStatus(String(row.id)) },
]
const created = useForm({
  validationSchema: toTypedSchema(campaignSchema),
  initialValues: {
    eligibility: "approval" as const,
    advertiser_model: "percent" as const,
    advertiser_fixed_minor: 0,
    advertiser_rate_bps: 1000,
    publisher_model: "percent" as const,
    publisher_fixed_minor: 0,
    publisher_rate_bps: 700,
  },
})
const [projectId, projectAttrs] = created.defineField("project_id")
const [name, nameAttrs] = created.defineField("name")
const [slug, slugAttrs] = created.defineField("slug")
const [destination, destinationAttrs] = created.defineField("destination_url")
const [eligibility] = created.defineField("eligibility")
const [advertiserModel] = created.defineField("advertiser_model")
const [advertiserFixed, advertiserFixedAttrs] = created.defineField("advertiser_fixed_minor")
const [advertiserBps, advertiserBpsAttrs] = created.defineField("advertiser_rate_bps")
const [publisherModel] = created.defineField("publisher_model")
const [publisherFixed, publisherFixedAttrs] = created.defineField("publisher_fixed_minor")
const [publisherBps, publisherBpsAttrs] = created.defineField("publisher_rate_bps")
const submit = created.handleSubmit(async (values) => {
  formError.value = ""
  token.value = ""
  try {
    const res = await api<{ data: { postback_token?: string } }>("/api/v1/campaigns", {
      method: "POST",
      body: {
        project_id: values.project_id,
        name: values.name,
        slug: values.slug,
        status: "active",
        destination_url: values.destination_url,
        eligibility: values.eligibility,
        conversion_cap: 0,
        commission: {
          advertiser: side(values.advertiser_model, values.advertiser_fixed_minor, values.advertiser_rate_bps),
          publisher: side(values.publisher_model, values.publisher_fixed_minor, values.publisher_rate_bps),
        },
      },
    })
    token.value = res.data.postback_token || ""
    await client.invalidateQueries({ queryKey: ["/api/v1/campaigns"] })
    toast({ tone: "success", title: "Đã tạo chiến dịch" })
    if (!token.value) {
      created.resetForm()
      createOpen.value = false
    }
  } catch (err) {
    formError.value = errorMessage(err, "Không tạo được chiến dịch")
    toast({ tone: "error", title: formError.value })
  }
})
const members = useForm({ validationSchema: toTypedSchema(membershipSchema), initialValues: { status: "approved" as const } })
const [campaignId, campaignAttrs] = members.defineField("campaign_id")
const [publisherId] = members.defineField("publisher_id")
const [memberStatus] = members.defineField("status")
const campaignOptions = useRecordOptions("/api/v1/campaigns", memberOpen)
const saveMember = members.handleSubmit(async (values) => {
  memberError.value = ""
  try {
    await api(`/api/v1/campaigns/${values.campaign_id}/memberships`, {
      method: "PUT",
      body: { publisher_id: values.publisher_id, status: values.status },
    })
    toast({ tone: "success", title: "Đã lưu tham gia chiến dịch" })
    members.resetForm()
    memberOpen.value = false
  } catch (err) {
    memberError.value = errorMessage(err, "Không lưu được tham gia chiến dịch")
    toast({ tone: "error", title: memberError.value })
  }
})
function finishToken() {
  token.value = ""
  created.resetForm()
  createOpen.value = false
}
</script>
<template>
  <RecordPage title="Chiến dịch" module="campaigns" path="/api/v1/campaigns" :columns="columns" description="Chương trình mà Publisher chạy. Mức trả là quy tắc của Publisher: số cố định giữ đơn vị nhỏ và không hiện thành phần trăm. Chuyển đổi, doanh thu và hoa hồng cộng từ danh sách chuyển đổi. Publisher đã duyệt là các lượt tham gia đã được duyệt." search projects>
    <template #actions>
      <FormDialog v-if="can('campaigns.manage')" v-model:open="createOpen" title="Chiến dịch mới" description="Số cố định tính theo đồng. 700 bps bằng 7%. Số cố định không nhân với giá trị đơn." :dirty="created.meta.value.dirty && !token" size="lg">
        <template #trigger><Button type="button">Tạo</Button></template>
        <form class="grid gap-3 sm:grid-cols-2" @submit="submit">
          <Field class="sm:col-span-2" label="Dự án" :error="created.errors.value.project_id">
            <Combobox v-if="projects.options.value.length" v-model="projectId" :options="projects.options.value" placeholder="Tìm dự án" />
            <Input v-else v-model="projectId" v-bind="projectAttrs" />
          </Field>
          <Field label="Tên" :error="created.errors.value.name"><Input v-model="name" v-bind="nameAttrs" /></Field>
          <Field label="Mã đường dẫn" :error="created.errors.value.slug"><Input v-model="slug" v-bind="slugAttrs" /></Field>
          <Field class="sm:col-span-2" label="URL đích" :error="created.errors.value.destination_url"><Input v-model="destination" v-bind="destinationAttrs" /></Field>
          <Field label="Điều kiện tham gia" :error="created.errors.value.eligibility"><Select v-model="eligibility" :options="eligibilityOptions" /></Field>
          <Field label="Cách tính phía nhà quảng cáo" :error="created.errors.value.advertiser_model"><Select v-model="advertiserModel" :options="commissionModels" /></Field>
          <Field label="Số cố định nhà quảng cáo (đồng)" :error="created.errors.value.advertiser_fixed_minor"><Input v-model="advertiserFixed" v-bind="advertiserFixedAttrs" inputmode="numeric" /></Field>
          <Field label="Tỷ lệ nhà quảng cáo (bps)" :error="created.errors.value.advertiser_rate_bps"><Input v-model="advertiserBps" v-bind="advertiserBpsAttrs" inputmode="numeric" /></Field>
          <Field label="Cách tính phía Publisher" :error="created.errors.value.publisher_model"><Select v-model="publisherModel" :options="commissionModels" /></Field>
          <span class="hidden sm:block" />
          <Field label="Số cố định Publisher (đồng)" :error="created.errors.value.publisher_fixed_minor"><Input v-model="publisherFixed" v-bind="publisherFixedAttrs" inputmode="numeric" /></Field>
          <Field label="Tỷ lệ Publisher (bps)" :error="created.errors.value.publisher_rate_bps"><Input v-model="publisherBps" v-bind="publisherBpsAttrs" inputmode="numeric" /></Field>
          <Alert v-if="token" class="sm:col-span-2" tone="warning" title="Token Postback, chỉ hiện một lần">{{ token }}</Alert>
          <Alert v-if="formError" class="sm:col-span-2" tone="danger" :title="formError" />
          <div class="flex gap-2 sm:col-span-2">
            <Button v-if="!token" type="submit" :disabled="created.isSubmitting.value">Tạo</Button>
            <Button v-else type="button" @click="finishToken">Xong</Button>
          </div>
        </form>
      </FormDialog>
      <FormDialog v-if="can('campaigns.manage')" v-model:open="memberOpen" title="Tham gia chiến dịch" description="Đây không phải vai trò nhân sự. Một Publisher được mời, chờ xử lý, đã duyệt, từ chối hoặc đã tắt trên đúng một chiến dịch." :dirty="members.meta.value.dirty">
        <template #trigger><Button variant="outline" type="button">Lưu tham gia</Button></template>
        <form class="grid gap-3" @submit="saveMember">
          <Field label="Chiến dịch" :error="members.errors.value.campaign_id">
            <Combobox v-if="campaignOptions.options.value.length" v-model="campaignId" :options="campaignOptions.options.value" placeholder="Tìm chiến dịch" />
            <Input v-else v-model="campaignId" v-bind="campaignAttrs" />
          </Field>
          <Field label="Publisher" :error="members.errors.value.publisher_id">
            <Combobox v-if="publishers.options.value.length" v-model="publisherId" :options="publishers.options.value" placeholder="Tìm Publisher" />
            <Input v-else v-model="publisherId" />
          </Field>
          <Field label="Trạng thái" :error="members.errors.value.status"><Select v-model="memberStatus" :options="membershipStatuses" /></Field>
          <Alert v-if="memberError" tone="danger" :title="memberError" />
          <Button type="submit" :disabled="members.isSubmitting.value">Lưu tham gia</Button>
        </form>
      </FormDialog>
    </template>
  </RecordPage>
</template>
