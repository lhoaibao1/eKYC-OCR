<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { statusBadge } from "~/lib/affiliate/present"
import { moduleLabel } from "~/lib/copy"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "control", middleware: ["platform"] })
const query = useQuery({
  queryKey: ["control-api-licenses"],
  queryFn: () => api<{ data: { id: string; client_id: string; tenant_id: string; name: string; status: string; scopes: string[]; modules: string[]; rate_limit_per_minute: number; quota_per_day: number }[] }>("/api/v1/control/api-licenses"),
})
const tenants = useQuery({
  queryKey: ["tenants"],
  queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/control/tenants"),
})
const client = useQueryClient()
const tenantId = ref("")
const name = ref("")
const scopes = ref("conversions.read")
const modules = ref("conversions")
const rate = ref(60)
const quota = ref(1000)
const secret = ref("")
const busy = ref(false)
const rotateId = ref("")
function selectLicense(id?: string) {
  if (!id) return
  rotateId.value = id
  const row = (query.data.value?.data ?? []).find((item) => item.id === id)
  if (!row) return
  tenantId.value = row.tenant_id
  name.value = row.name
  scopes.value = row.scopes.join(", ")
  modules.value = row.modules.join(", ")
  rate.value = row.rate_limit_per_minute
  quota.value = row.quota_per_day
  secret.value = ""
}
async function issue() {
  busy.value = true
  secret.value = ""
  try {
    const res = await api<{ data: { id: string; secret: string } }>("/api/v1/control/api-licenses", {
      method: "POST",
      body: {
        tenant_id: tenantId.value,
        name: name.value,
        scopes: scopes.value.split(",").map((item) => item.trim()).filter(Boolean),
        modules: modules.value.split(",").map((item) => item.trim()).filter(Boolean),
        rate_limit_per_minute: Number(rate.value),
        quota_per_day: Number(quota.value),
      },
    })
    secret.value = res.data.secret
    rotateId.value = res.data.id
    await client.invalidateQueries({ queryKey: ["control-api-licenses"] })
    toast({ tone: "success", title: "Đã cấp API License" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không cấp được API License") })
  } finally {
    busy.value = false
  }
}
async function rotate() {
  if (!rotateId.value || !tenantId.value) return
  busy.value = true
  try {
    const res = await api<{ data: { secret: string } }>(`/api/v1/control/api-licenses/${rotateId.value}/rotate`, {
      method: "POST",
      body: { tenant_id: tenantId.value },
    })
    secret.value = res.data.secret
    toast({ tone: "warning", title: "Đã xoay Secret" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không xoay được Secret") })
  } finally {
    busy.value = false
  }
}
async function setStatus(status: "active" | "revoked") {
  if (!rotateId.value || !tenantId.value) return
  busy.value = true
  try {
    await api(`/api/v1/control/api-licenses/${rotateId.value}`, {
      method: "PUT",
      body: {
        tenant_id: tenantId.value,
        name: name.value,
        scopes: scopes.value.split(",").map((item) => item.trim()).filter(Boolean),
        modules: modules.value.split(",").map((item) => item.trim()).filter(Boolean),
        rate_limit_per_minute: Number(rate.value),
        quota_per_day: Number(quota.value),
        status,
      },
    })
    secret.value = ""
    await client.invalidateQueries({ queryKey: ["control-api-licenses"] })
    toast({ tone: "success", title: status === "active" ? "Đã bật API License" : "Đã tắt API License" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không cập nhật được API License") })
  } finally {
    busy.value = false
  }
}
const rows = computed(() =>
  (query.data.value?.data ?? []).map((row) => ({
    name: row.name,
    client_id: row.client_id,
    tenant_id: row.tenant_id,
    status: row.status,
    scopes: row.scopes.join(", "),
    modules: row.modules.map((item) => moduleLabel(item)).join(", "),
  })),
)
const columns = [
  { accessorKey: "name", header: "Tên" },
  { accessorKey: "client_id", header: "Client ID" },
  { accessorKey: "tenant_id", header: "Doanh nghiệp" },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "scopes", header: "Scope" },
  { accessorKey: "modules", header: "Module" },
]
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Điều hành" title="API License" description="Secret chỉ hiện một lần, lúc cấp hoặc lúc xoay. Danh sách không trả lại Secret." />
    <form class="grid gap-3 rounded-lg border border-border bg-surface p-4 shadow-xs sm:grid-cols-2" @submit.prevent="issue">
      <Field label="API License hiện có">
        <Select
          :model-value="rotateId"
          :options="(query.data.value?.data ?? []).map((row) => ({ value: row.id, label: `${row.name} · ${row.status}` }))"
          placeholder="Chọn để xoay Secret hoặc bật"
          @update:model-value="selectLicense"
        />
      </Field>
      <Field label="Doanh nghiệp">
        <Select v-model="tenantId" :options="(tenants.data.value?.data ?? []).map((row) => ({ value: row.id, label: row.name }))" placeholder="Doanh nghiệp" />
      </Field>
      <Field label="Tên"><Input v-model="name" /></Field>
      <Field label="Scope"><Input v-model="scopes" /></Field>
      <Field label="Module"><Input v-model="modules" /></Field>
      <Field label="Giới hạn mỗi phút"><Input v-model="rate" type="number" /></Field>
      <Field label="Hạn mức mỗi ngày"><Input v-model="quota" type="number" /></Field>
      <div class="flex flex-wrap items-end gap-2 sm:col-span-2">
        <Button type="submit" :disabled="busy">Cấp</Button>
        <Button type="button" variant="secondary" :disabled="busy" @click="rotate">Xoay Secret</Button>
        <Button type="button" variant="outline" :disabled="busy" @click="setStatus('active')">Bật</Button>
        <Button type="button" variant="destructive" :disabled="busy" @click="setStatus('revoked')">Tắt</Button>
      </div>
    </form>
    <Alert v-if="secret" tone="warning" title="Hãy sao chép Secret ngay">{{ secret }}</Alert>
    <DataTable :rows="rows as unknown as Record<string, unknown>[]" :columns="columns" :loading="query.isPending.value" :error="query.isError.value ? 'Không tải được danh sách API License.' : ''" />
  </div>
</template>
