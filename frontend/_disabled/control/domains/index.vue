<script setup lang="ts">
import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { statusBadge } from "~/lib/affiliate/present"
import { domainStatuses } from "~/lib/options"
import { errorMessage } from "~/lib/feedback"
import { toast } from "~/stores/toast"

definePageMeta({ layout: "control", middleware: ["platform"] })
type Domain = { id: string; tenant_id: string; tenant_slug: string; hostname: string; kind: string; status: string }
type Tenant = { id: string; name: string }
const client = useQueryClient()
const domains = useQuery({
  queryKey: ["control-domains"],
  queryFn: () => api<{ data: Domain[] }>("/api/v1/control/domains"),
})
const tenants = useQuery({
  queryKey: ["tenants"],
  queryFn: () => api<{ data: Tenant[] }>("/api/v1/control/tenants"),
})
const rows = computed(() => (domains.data.value?.data ?? []) as unknown as Record<string, unknown>[])
const columns = [
  { accessorKey: "hostname", header: "Tên miền" },
  { accessorKey: "tenant_slug", header: "Doanh nghiệp" },
  { accessorKey: "kind", header: "Loại", cell: (info: { getValue: () => unknown }) => info.getValue() === "custom" ? "Tên miền riêng" : info.getValue() === "subdomain" ? "Subdomain" : String(info.getValue() ?? "") },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
]
const tenantId = ref("")
const hostname = ref("")
const kind = ref("custom")
const selected = ref("")
const status = ref("verified")
const busy = ref(false)

async function createDomain() {
  busy.value = true
  try {
    await api("/api/v1/control/domains", { method: "POST", body: { tenant_id: tenantId.value, hostname: hostname.value, kind: kind.value } })
    hostname.value = ""
    await client.invalidateQueries({ queryKey: ["control-domains"] })
    toast({ tone: "success", title: "Đã lưu tên miền ở trạng thái chờ xử lý" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không lưu được tên miền") })
  } finally {
    busy.value = false
  }
}
async function applyStatus() {
  if (!selected.value) return
  busy.value = true
  try {
    await api(`/api/v1/control/domains/${selected.value}/status`, { method: "POST", body: { status: status.value } })
    await client.invalidateQueries({ queryKey: ["control-domains"] })
    toast({ tone: "success", title: "Đã cập nhật trạng thái tên miền" })
  } catch (err) {
    toast({ tone: "error", title: errorMessage(err, "Không cập nhật được tên miền") })
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Điều hành" title="Tên miền" description="Tên miền được ghi ở đây. Bàn này không đổi DNS." />
    <Alert tone="info" title="DNS vẫn thuộc về khách hàng">
      Bàn này không đổi DNS. Tên miền được lưu ở trạng thái chờ xử lý cho đến khi có người xác nhận bản ghi của khách, rồi đã xác minh, rồi đang hoạt động. Đừng trỏ tên miền khách về đây khi app.3rdvn.io.vn chưa được duyệt. Không công bố địa chỉ đích khi bước kiểm tra đó còn bị chặn.
    </Alert>
    <form class="grid gap-3 rounded-lg border border-border bg-surface p-4 shadow-xs sm:grid-cols-2 lg:grid-cols-4" @submit.prevent="createDomain">
      <Field label="Doanh nghiệp">
        <Select v-model="tenantId" :options="(tenants.data.value?.data ?? []).map((row) => ({ value: row.id, label: row.name }))" placeholder="Doanh nghiệp" />
      </Field>
      <Field label="Tên miền"><Input v-model="hostname" placeholder="track.customer.example" /></Field>
      <Field label="Loại">
        <Select v-model="kind" :options="[{ value: 'custom', label: 'Tên miền riêng' }, { value: 'subdomain', label: 'Subdomain' }]" />
      </Field>
      <div class="flex items-end"><Button type="submit" :disabled="busy">Thêm, chờ xử lý</Button></div>
    </form>
    <form class="grid gap-3 rounded-lg border border-border bg-surface p-4 shadow-xs sm:grid-cols-3" @submit.prevent="applyStatus">
      <Field label="Tên miền">
        <Select v-model="selected" :options="(domains.data.value?.data ?? []).map((row) => ({ value: row.id, label: row.hostname }))" placeholder="Tên miền" />
      </Field>
      <Field label="Trạng thái">
        <Select v-model="status" :options="domainStatuses" />
      </Field>
      <div class="flex items-end"><Button type="submit" variant="secondary" :disabled="busy">Cập nhật trạng thái</Button></div>
    </form>
    <DataTable :rows="rows" :columns="columns" :loading="domains.isPending.value" :error="domains.isError.value ? 'Không tải được tên miền.' : ''" empty-title="Chưa có tên miền" empty-body="Không bịa dữ liệu." />
  </div>
</template>
