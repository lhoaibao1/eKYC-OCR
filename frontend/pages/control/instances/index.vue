<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { h } from "vue"
import { NuxtLink } from "#components"
import { api } from "~/lib/api/client"
import { shortId, statusBadge } from "~/lib/affiliate/present"
import { formatStamp } from "~/lib/format/date"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "control", middleware: ["platform"] })
type Instance = {
  id: string
  tenant_name: string
  domain: string
  current_version: string
  channel: string
  license_id: string
  license_status: string
  status: string
  last_seen_at?: string | null
}
const client = useQueryClient()
const session = useSessionStore()
const canWrite = computed(() => session.platformRole === "owner" || session.platformRole === "operator")
const open = ref(false)
const formError = ref("")
const busy = ref(false)
const licenseID = ref("")
const apiLicenseID = ref("")
const domain = ref("")
const version = ref("")
const channel = ref("PARTNER")
const channels = ["INTERNAL", "UAT", "DEMO", "PARTNER"]
const query = useQuery({
  queryKey: ["control-instances"],
  queryFn: () => api<{ data: Instance[] }>("/api/v1/control/instances"),
})
const rows = computed(() => query.data.value?.data ?? [])
const columns = [
  { accessorKey: "tenant_name", header: "Khách hàng", cell: (info: { getValue: () => unknown; row: { original: Record<string, unknown> } }) => h(NuxtLink, { to: `/control/instances/${info.row.original.id}`, class: "font-medium text-accent" }, () => String(info.getValue() ?? "")) },
  { accessorKey: "domain", header: "Domain" },
  { accessorKey: "current_version", header: "Version" },
  { accessorKey: "channel", header: "Kênh" },
  { accessorKey: "license_id", header: "Bản quyền", cell: (info: { getValue: () => unknown; row: { original: Record<string, unknown> } }) => `${shortId(info.getValue())} · ${String(info.row.original.license_status ?? "")}` },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "last_seen_at", header: "Lần thấy", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) || "—" },
]
async function create() {
  formError.value = ""
  busy.value = true
  try {
    await api("/api/v1/control/instances", {
      method: "POST",
      body: {
        license_id: licenseID.value.trim(),
        api_license_id: apiLicenseID.value.trim(),
        domain: domain.value.trim(),
        current_version: version.value.trim(),
        channel: channel.value,
      },
    })
    await client.invalidateQueries({ queryKey: ["control-instances"] })
    toast({ tone: "success", title: "Đã ghi nhận máy cài" })
    licenseID.value = ""
    apiLicenseID.value = ""
    domain.value = ""
    version.value = ""
    open.value = false
  } catch (err) {
    formError.value = errorMessage(err, "Không ghi nhận được máy cài")
    toast({ tone: "error", title: formError.value })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <div class="flex flex-wrap items-start justify-between gap-3">
      <PageHeader eyebrow="3RDVN CONTROL" title="Máy cài" description="Mỗi dòng là một bản cài 3RDVN HUB trên máy khách. Không chứa dữ liệu affiliate của khách." />
      <FormDialog v-if="canWrite" v-model:open="open" title="Ghi nhận máy cài" :dirty="licenseID.trim() !== '' || domain.trim() !== ''">
        <template #trigger><Button type="button">Ghi nhận</Button></template>
        <form class="grid gap-3" @submit.prevent="create">
          <Field label="Bản quyền"><Input v-model="licenseID" placeholder="license id" /></Field>
          <Field label="API License"><Input v-model="apiLicenseID" placeholder="api license id" /></Field>
          <Field label="Domain"><Input v-model="domain" placeholder="domain-a.com" /></Field>
          <Field label="Version"><Input v-model="version" placeholder="1.2.3" /></Field>
          <Field label="Kênh"><Select v-model="channel" :options="channels.map((item) => ({ value: item, label: item }))" /></Field>
          <Alert v-if="formError" tone="danger" :title="formError" />
          <Button type="submit" :disabled="busy">Ghi nhận</Button>
        </form>
      </FormDialog>
    </div>
    <DataTable :rows="rows as unknown as Record<string, unknown>[]" :columns="columns" :loading="query.isPending.value" :error="query.isError.value ? 'Không tải được danh sách máy cài.' : ''" empty-title="Chưa có máy cài" empty-body="Ghi nhận từ bản quyền và API License. Domain có thể đổi sau; mã máy cài thì không." />
  </div>
</template>
