<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { format, subDays } from "date-fns"
import { api } from "~/lib/api/client"
import { statusBadge } from "~/lib/affiliate/present"
import { planLabel } from "~/lib/copy"

definePageMeta({ layout: "control", middleware: ["platform"] })

type Tenant = { id: string; name: string; slug: string; status: string; license?: { status?: string; effective_status?: string; plan_code?: string; expires_at?: string } }

const tenants = useQuery({
  queryKey: ["tenants"],
  queryFn: () => api<{ data: Tenant[] }>("/api/v1/control/tenants"),
})
const plans = useQuery({ queryKey: ["plans"], queryFn: () => api<{ data: { code: string; name: string }[] }>("/api/v1/control/plans") })
const modules = useQuery({ queryKey: ["modules"], queryFn: () => api<{ data: { key?: string; code?: string; name?: string }[] }>("/api/v1/control/modules") })
const audit = useQuery({
  queryKey: ["audit"],
  queryFn: () => api<{ data: { action: string; target: string; created_at?: string }[] }>("/api/v1/control/audit"),
})
const usage = useQuery({
  queryKey: computed(() => ["control-usage", (tenants.data.value?.data ?? []).map((row) => row.id).join(",")]),
  enabled: computed(() => Boolean(tenants.data.value?.data.length)),
  queryFn: async () => {
    const from = format(subDays(new Date(), 29), "yyyy-MM-dd")
    const to = format(new Date(), "yyyy-MM-dd")
    const rows = tenants.data.value?.data ?? []
    const settled = await Promise.all(rows.map(async (tenant) => {
      try {
        const res = await api<{ data: { metric: string; count: number }[] }>(`/api/v1/control/usage?tenant_id=${tenant.id}&from=${from}&to=${to}`)
        return res.data
      } catch {
        return null
      }
    }))
    return settled
  },
})
const list = computed(() => tenants.data.value?.data ?? [])
const activeLicenses = computed(() => list.value.filter((row) => (row.license?.effective_status || row.license?.status || "").toUpperCase() === "ACTIVE").length)
const expiring = computed(() => list.value.filter((row) => {
  const raw = row.license?.expires_at
  if (!raw) return false
  const when = new Date(raw).getTime()
  return when > Date.now() && when < Date.now() + 30 * 86400000
}).length)
const usageTotals = computed(() => {
  const batches = usage.data.value
  if (!batches || batches.some((batch) => batch == null)) return null
  const totals = new Map<string, number>()
  for (const batch of batches) {
    for (const row of batch || []) totals.set(row.metric, (totals.get(row.metric) ?? 0) + Number(row.count || 0))
  }
  return totals
})
</script>
<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Điều hành SaaS" title="Điều hành" description="Doanh nghiệp, giấy phép, module và mức dùng. Đây không phải bàn chiến dịch affiliate." />
    <div class="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
      <KpiCard label="Doanh nghiệp" :value="tenants.isPending.value ? '…' : String(list.length)" hint="Tài khoản trên nền tảng" />
      <KpiCard label="Giấy phép đang hiệu lực" :value="tenants.isPending.value ? '…' : String(activeLicenses)" hint="Trạng thái hiệu lực: đang hiệu lực" />
      <KpiCard label="Sắp hết hạn" :value="tenants.isPending.value ? '…' : String(expiring)" hint="Giấy phép hết hạn trong 30 ngày" />
      <KpiCard label="Gói dịch vụ" :value="plans.isPending.value ? '…' : String(plans.data.value?.data.length ?? 0)" />
      <KpiCard label="Module" :value="modules.isPending.value ? '…' : String(modules.data.value?.data.length ?? 0)" hint="Danh mục, không phải ghi đè từng doanh nghiệp" />
      <KpiCard label="Mức dùng lượt click" :value="usage.isPending.value ? '…' : usageTotals ? String(usageTotals.get('clicks') ?? 0) : '—'" hint="30 ngày gần nhất, mọi doanh nghiệp" />
      <KpiCard label="Mức dùng chuyển đổi" :value="usage.isPending.value ? '…' : usageTotals ? String(usageTotals.get('conversions') ?? 0) : '—'" hint="Chỉ khi mọi lần gọi mức dùng đều thành công" />
      <KpiCard label="Hoạt động hệ thống" :value="audit.isPending.value ? '…' : String(audit.data.value?.data.length ?? 0)" hint="Các dòng nhật ký gần đây" />
    </div>
    <Alert v-if="usage.isError.value || (usage.data.value && !usageTotals)" tone="warning" title="Mức dùng chưa đủ">Một hoặc nhiều lần gọi mức dùng thất bại. Tổng bị giữ lại thay vì hiện một số thiếu như thể đã đủ.</Alert>
    <h2 class="text-sm font-semibold">Tình trạng doanh nghiệp</h2>
    <DataTable
      :rows="list as unknown as Record<string, unknown>[]"
      :columns="[
        { accessorKey: 'name', header: 'Doanh nghiệp' },
        { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) },
        { id: 'plan', header: 'Gói', accessorFn: (row) => planLabel((row.license as Tenant['license'])?.plan_code || '') || '—' },
        { id: 'license', header: 'Giấy phép', accessorFn: (row) => (row.license as Tenant['license'])?.effective_status || (row.license as Tenant['license'])?.status || '—', cell: (info) => statusBadge(info.getValue()) },
      ]"
      :loading="tenants.isPending.value"
      :error="tenants.isError.value ? 'Không tải được danh sách doanh nghiệp.' : ''"
      empty-title="Chưa có doanh nghiệp"
      empty-body="Không hiển thị dòng thay thế."
    />
  </div>
</template>
